package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
)

// closedRefApp — бот «по приглашениям» с рефералкой и пригласившим 200,
// у которого доступ есть.
func closedRefApp(t *testing.T, refAccess bool) (*App, *fakeMsg, *fakeStore) {
	t.Helper()
	a, fm, fs := newTestApp(t)
	a.store = fs
	a.botCfg = &model.BotConfig{Installed: true, Language: "ru"}
	a.botCfg.NormalizeReferral()
	a.botCfg.Referral.Enabled = true
	a.botCfg.Referral.BonusKind = model.ReferralBonusBalance
	a.botCfg.Referral.BonusValue = 50
	a.botCfg.Referral.OnFirstPay = true
	ctx := context.Background()
	a.setAccessMode(ctx, model.AccessInvite, false)
	a.botCfg.RefAccess = refAccess
	_ = fs.UpsertUser(ctx, 200)
	_ = fs.SetWhitelisted(ctx, 200, true)
	return a, fm, fs
}

// Настройка включена: новичок по рефке человека с доступом входит сам и
// засчитывается пригласившему.
func TestRefAccess_GrantsAndBinds(t *testing.T) {
	a, _, fs := closedRefApp(t, true)
	ctx := context.Background()

	a.handleMessage(ctx, msgText(300, "/start ref_200"))
	if !a.accessGranted(ctx, 300) {
		t.Fatal("новичок по реферальной ссылке должен получить доступ")
	}
	if u, _ := fs.GetUser(ctx, 300); u == nil || u.ReferredBy != 200 {
		t.Fatalf("пригласивший не записан: %+v", u)
	}
	if n, _ := fs.CountReferrals(ctx, 200); n != 1 {
		t.Fatalf("реферал должен засчитаться один раз: %d", n)
	}
}

// Настройка выключена — по-старому: отказ, и пригласивший не записывается.
func TestRefAccess_OffDenies(t *testing.T) {
	a, _, fs := closedRefApp(t, false)
	ctx := context.Background()

	a.handleMessage(ctx, msgText(300, "/start ref_200"))
	if a.accessGranted(ctx, 300) {
		t.Fatal("без настройки реферальная ссылка доступ не открывает")
	}
	if u, _ := fs.GetUser(ctx, 300); u != nil {
		t.Fatalf("отказанный не должен записываться: %+v", u)
	}
}

// Пригласивший без доступа, заблокированный, ссылка на себя, знакомый боту
// человек без доступа и белый список — доступа нет.
func TestRefAccess_Refusals(t *testing.T) {
	ctx := context.Background()

	t.Run("пригласивший без доступа", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.UpsertUser(ctx, 201)
		if _, ok := a.redeemRefAccess(ctx, 300, "ref_201"); ok || a.accessGranted(ctx, 300) {
			t.Fatal("ссылка человека без доступа не должна открывать вход")
		}
	})
	t.Run("пригласивший заблокирован", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.SetBlocked(ctx, 200, true)
		if _, ok := a.redeemRefAccess(ctx, 300, "ref_200"); ok {
			t.Fatal("ссылка заблокированного не должна открывать вход")
		}
	})
	t.Run("неизвестный пригласивший", func(t *testing.T) {
		a, _, _ := closedRefApp(t, true)
		if _, ok := a.redeemRefAccess(ctx, 300, "ref_999"); ok {
			t.Fatal("ссылка неизвестного не должна открывать вход")
		}
	})
	t.Run("знакомый без доступа", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.UpsertUser(ctx, 300)
		if _, ok := a.redeemRefAccess(ctx, 300, "ref_200"); ok || a.accessGranted(ctx, 300) {
			t.Fatal("кому админ доступ не сохранил, чужая ссылка его не возвращает")
		}
	})
	t.Run("белый список", func(t *testing.T) {
		a, _, _ := closedRefApp(t, true)
		a.setAccessMode(ctx, model.AccessWhitelist, false)
		if _, ok := a.redeemRefAccess(ctx, 300, "ref_200"); ok {
			t.Fatal("в белом списке реферальная ссылка доступ не открывает")
		}
	})
	// ID админа обычно известен (он же поддержка): ref_<ID админа> был бы
	// мастер-ключом от закрытого бота.
	t.Run("ссылка админа", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.UpsertUser(ctx, a.cfg.AdminID)
		_ = fs.SetWhitelisted(ctx, a.cfg.AdminID, true)
		a.handleMessage(ctx, msgText(301, "/start ref_"+itoa64(a.cfg.AdminID)))
		if a.accessGranted(ctx, 301) {
			t.Fatal("ссылка админа не должна открывать вход")
		}
	})
	// Без рефералки пригласившего некому засчитать — и ссылка не открывает.
	t.Run("рефералка выключена", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		a.botCfg.Referral.Enabled = false
		a.handleMessage(ctx, msgText(302, "/start ref_200"))
		if a.accessGranted(ctx, 302) {
			t.Fatal("при выключенной рефералке реф-ссылка не должна открывать вход")
		}
		if u, _ := fs.GetUser(ctx, 302); u != nil {
			t.Fatalf("отказанный не должен записываться: %+v", u)
		}
	})
}

// Админу о входе по реф-ссылке приходит уведомление с карточками новичка и
// пригласившего — ссылка публична, отзывать доступ надо уметь сразу.
func TestRefAccess_AdminNotifiedWithCards(t *testing.T) {
	a, fm, _ := closedRefApp(t, true)
	ctx := context.Background()

	a.handleMessage(ctx, msgText(300, "/start ref_200"))
	cbs := fm.allCallbackData()
	for _, want := range []string{"usr:view:300", "usr:view:200"} {
		if !slices.Contains(cbs, want) {
			t.Fatalf("в уведомлении админу нет кнопки %s: %v", want, cbs)
		}
	}
}

// Мини-апп и кабинет: тот же вход по реф-ссылке; кабинет с одобрением
// новичков админом — мимо (допуск решает модерация).
func TestRefAccess_MiniAppAndCabinet(t *testing.T) {
	ctx := context.Background()

	t.Run("мини-апп", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		a.MiniStart(ctx, 310, "ref_200", false)
		if !a.accessGranted(ctx, 310) {
			t.Fatal("мини-апп: реф-ссылка должна открывать вход")
		}
		if u, _ := fs.GetUser(ctx, 310); u == nil || u.ReferredBy != 200 {
			t.Fatalf("мини-апп: пригласивший не записан: %+v", u)
		}
		if a.MiniAccessDenied(ctx, 310) {
			t.Fatal("мини-апп: после входа доступ должен быть")
		}
	})
	t.Run("мини-апп, ссылка админа", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.UpsertUser(ctx, a.cfg.AdminID)
		a.MiniStart(ctx, 311, "ref_"+itoa64(a.cfg.AdminID), false)
		if a.accessGranted(ctx, 311) {
			t.Fatal("мини-апп: ссылка админа не должна открывать вход")
		}
	})
	t.Run("кабинет без одобрения", func(t *testing.T) {
		a, _, _ := closedRefApp(t, true)
		a.MiniStart(ctx, 312, "ref_200", true)
		if err := a.CabinetGate(ctx, 312, false); err != nil {
			t.Fatalf("кабинет: реф-ссылка должна открывать вход: %v", err)
		}
	})
	t.Run("кабинет с одобрением", func(t *testing.T) {
		a, _, _ := closedRefApp(t, true)
		a.botCfg.Cabinet.Approval = model.CabinetApprovalTG
		a.MiniStart(ctx, 313, "ref_200", true)
		if a.accessGranted(ctx, 313) {
			t.Fatal("кабинет с модерацией: реф-ссылка не должна выдавать доступ")
		}
	})
}

// Переключатель на экране «Доступ» меняет настройку.
func TestRefAccess_AdminToggle(t *testing.T) {
	a, fm, _ := closedRefApp(t, false)
	ctx := context.Background()
	admin := a.cfg.AdminID

	a.showAccess(ctx, admin)
	if !slices.Contains(fm.allCallbackData(), "acc:ref") {
		t.Fatalf("на экране «Доступ» нет переключателя: %v", fm.allCallbackData())
	}
	a.handleCallback(ctx, cb(admin, "acc:ref"))
	if !a.refAccessOn() {
		t.Fatal("переключатель не включил настройку")
	}
	a.handleCallback(ctx, cb(admin, "acc:ref"))
	if a.refAccessOn() {
		t.Fatal("переключатель не выключил настройку")
	}

	// Включено, а рефералка выключена — экран об этом предупреждает.
	a.handleCallback(ctx, cb(admin, "acc:ref"))
	a.botCfg.Referral.Enabled = false
	a.showAccess(ctx, admin)
	if !strings.Contains(fm.last(), "Реферальная программа выключена") {
		t.Fatalf("нет предупреждения о выключенной рефералке: %q", fm.last())
	}
	a.botCfg.Referral.Enabled = true
	a.showAccess(ctx, admin)
	if strings.Contains(fm.last(), "Реферальная программа выключена") {
		t.Fatalf("лишнее предупреждение при включённой рефералке: %q", fm.last())
	}
}

// Отказ во входе несёт кнопку поддержки, если она задана.
func TestDenied_SupportButton(t *testing.T) {
	a, fm, _ := closedRefApp(t, false)
	ctx := context.Background()
	a.botCfg.Contact.SupportURL = "https://t.me/help_desk"

	a.handleMessage(ctx, msgText(400, "/start"))
	if !slices.Contains(fm.allURLs(), "https://t.me/help_desk") {
		t.Fatalf("в отказе нет кнопки поддержки: %v", fm.allURLs())
	}

	b, fm2, _ := closedRefApp(t, false)
	b.handleMessage(ctx, msgText(401, "/start"))
	if len(fm2.allURLs()) != 0 {
		t.Fatalf("без адреса поддержки кнопки быть не должно: %v", fm2.allURLs())
	}
}

// Перевыпуск ссылки: старая (с кодом) больше не открывает тариф, новая
// открывает; покупка по коду без ссылки закрыта, продление своего — нет.
func TestPlanLink_Regen(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)

	// Продлевающий свой тариф.
	const owner int64 = 801
	_ = fs.UpsertUser(ctx, owner)
	_ = fs.SetUserSnapshot(ctx, owner, &model.PlanSnapshot{Code: p.Code, Months: 1, Price: "990"})

	planTap(t, a, "pln:avrk:"+p.Code)
	if !slices.Contains(fm.allCallbackData(), "pln:avrkc:"+p.Code) {
		t.Fatalf("нет подтверждения перевыпуска: %v", fm.allCallbackData())
	}
	// Открывший старую ссылку до перевыпуска.
	const early int64 = 802
	a.handleMessage(ctx, msgText(early, "/start plan_"+p.Code))
	planTap(t, a, "pln:avrkc:"+p.Code)

	got, _ := fs.GetPlan(ctx, p.Code)
	if got == nil || got.LinkKey == "" || got.LinkKey == p.Code {
		t.Fatalf("ключ ссылки не перевыпущен: %+v", got)
	}

	// Старая ссылка — «недоступен».
	const stranger int64 = 803
	a.handleMessage(ctx, msgText(stranger, "/start plan_"+p.Code))
	if !strings.Contains(fm.last(), "недоступен") {
		t.Fatalf("старая ссылка не должна открывать тариф: %q", fm.last())
	}
	// Подделанная кнопка с кодом — тоже.
	a.handleCallback(ctx, cb(stranger, "plb:"+p.Code+":1"))
	if in, _ := fs.PurchaseIntent(ctx, stranger); in != nil {
		t.Fatalf("покупка по коду без ссылки должна быть закрыта: %+v", in)
	}
	// Открывший старую ссылку до перевыпуска — тоже.
	a.handleCallback(ctx, cb(early, "plb:"+p.Code+":1"))
	if in, _ := fs.PurchaseIntent(ctx, early); in != nil {
		t.Fatalf("перевыпуск должен снять отметки старой ссылки: %+v", in)
	}

	// Новая ссылка открывает и продаёт.
	const fresh int64 = 804
	a.handleMessage(ctx, msgText(fresh, "/start plan_"+got.LinkKey))
	if !strings.Contains(fm.last(), "VIP") {
		t.Fatalf("новая ссылка должна открывать тариф: %q", fm.last())
	}
	a.handleCallback(ctx, cb(fresh, "plb:"+p.Code+":1"))
	if in, _ := fs.PurchaseIntent(ctx, fresh); in == nil || in.PlanCode != p.Code {
		t.Fatalf("по новой ссылке тариф должен продаваться: %+v", in)
	}

	// Продление своего не задето.
	a.handleCallback(ctx, cb(owner, "plb:"+p.Code+":1"))
	if in, _ := fs.PurchaseIntent(ctx, owner); in == nil || in.PlanCode != p.Code {
		t.Fatalf("продление своего тарифа должно работать: %+v", in)
	}
}

// Кнопки сроков карточки, открытой по перевыпущенной ссылке, несут ключ и
// работают после перезапуска бота (отметки «открывал» живут в памяти);
// следующий перевыпуск их гасит, подделанный ключ не проходит.
func TestPlanLink_KeyButtonsSurviveRestart(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)
	planTap(t, a, "pln:avrkc:"+p.Code)
	got, _ := fs.GetPlan(ctx, p.Code)
	key := got.LinkKey

	const uid int64 = 820
	a.handleMessage(ctx, msgText(uid, "/start plan_"+key))
	btn := "plb:" + p.Code + ":1:" + key
	if !slices.Contains(fm.allCallbackData(), btn) {
		t.Fatalf("кнопка срока без ключа ссылки: %v", fm.allCallbackData())
	}
	restart := func() {
		a.webMu.Lock()
		a.linkPlans = nil
		a.webMu.Unlock()
	}
	restart()
	a.handleCallback(ctx, cb(uid, btn))
	if in, _ := fs.PurchaseIntent(ctx, uid); in == nil || in.PlanCode != p.Code {
		t.Fatalf("после перезапуска кнопка с ключом должна продавать: %+v", in)
	}

	// Подделанный ключ — отказ.
	const forger int64 = 821
	a.handleCallback(ctx, cb(forger, "plb:"+p.Code+":1:"+"zzzzzzzzzzzz"))
	if in, _ := fs.PurchaseIntent(ctx, forger); in != nil {
		t.Fatalf("подделанный ключ не должен продавать: %+v", in)
	}
	// Кривой ключ — тоже отказ, как кривой код.
	a.handleCallback(ctx, cb(forger, "plb:"+p.Code+":1:"+"bad key!"))
	if in, _ := fs.PurchaseIntent(ctx, forger); in != nil {
		t.Fatalf("кривой ключ не должен продавать: %+v", in)
	}

	// Новый перевыпуск гасит кнопки со старым ключом.
	planTap(t, a, "pln:avrkc:"+p.Code)
	const late int64 = 822
	a.handleMessage(ctx, msgText(late, "/start plan_"+key))
	restart()
	a.handleCallback(ctx, cb(late, btn))
	if in, _ := fs.PurchaseIntent(ctx, late); in != nil {
		t.Fatalf("кнопка со старым ключом после перевыпуска не должна продавать: %+v", in)
	}
}

// Ссылку не перевыпускали — ключом служит код, кнопки прежние, и покупка
// работает без отметки «открывал» (например, после перезапуска).
func TestPlanLink_NoRegenButtonsUnchanged(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)

	const uid int64 = 830
	a.handleMessage(ctx, msgText(uid, "/start plan_"+p.Code))
	if !slices.Contains(fm.allCallbackData(), "plb:"+p.Code+":1") {
		t.Fatalf("кнопка срока изменилась без перевыпуска: %v", fm.allCallbackData())
	}
	a.webMu.Lock()
	a.linkPlans = nil
	a.webMu.Unlock()
	a.handleCallback(ctx, cb(uid, "plb:"+p.Code+":1"))
	if in, _ := fs.PurchaseIntent(ctx, uid); in == nil || in.PlanCode != p.Code {
		t.Fatalf("без перевыпуска кнопка должна продавать и после перезапуска: %+v", in)
	}
}

// Трафик-тариф «по ссылке» с перевыпущенной ссылкой: кнопка покупки несёт
// ключ; код без ключа — не допуск.
func TestPlanLink_TrafficKeyGate(t *testing.T) {
	a, fs, _, plan := trafficDealApp(t)
	ctx := context.Background()
	fm := a.msg.(*fakeMsg)
	plan.Availability = model.PlanAvailLink
	plan.LinkKey = "trfkeytrfkey"
	if err := fs.SavePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}

	// Код без ключа (старая ссылка / подделка) — отказ.
	tap(a, "tfk:buy:"+plan.Code)
	if hasCallback(fm, "method:bal") {
		t.Fatal("трафик-тариф по коду без ключа не должен продаваться")
	}

	a.handleMessage(ctx, msgText(trafficUID, "/start plan_"+plan.LinkKey))
	btn := "tfk:buy:" + plan.Code + ":" + plan.LinkKey
	if !hasCallback(fm, btn) {
		t.Fatalf("кнопка покупки без ключа ссылки: %v", fm.lastKB)
	}
	a.webMu.Lock()
	a.linkPlans = nil
	a.webMu.Unlock()
	tap(a, btn)
	if !hasCallback(fm, "method:bal") {
		t.Fatalf("кнопка с ключом должна вести к оплате: %s %v", fm.last(), fm.lastKB)
	}
}

// Мини-апп открывает тариф по новому ключу и не открывает по старому коду.
func TestPlanLink_MiniAppByKey(t *testing.T) {
	ctx := context.Background()
	a, _, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)
	planTap(t, a, "pln:avrkc:"+p.Code)
	got, _ := fs.GetPlan(ctx, p.Code)

	if dto := a.MiniPlanLink(ctx, 840, p.Code); len(dto.Plans) != 0 {
		t.Fatalf("мини-апп: старый код не должен открывать тариф: %+v", dto)
	}
	if dto := a.MiniPlanLink(ctx, 841, got.LinkKey); len(dto.Plans) != 1 || !a.linkSaleAllowed(ctx, 841, p.Code) {
		t.Fatalf("мини-апп: новый ключ должен открывать тариф: %+v", dto)
	}
}

// Ключ ссылки не наследуется копией и сохраняется при пересборке «Базового».
func TestPlanLink_KeyCopyAndSync(t *testing.T) {
	src := &model.Plan{Code: "srcsrcsrcsrc", LinkKey: "keykeykeykey"}
	if !src.MatchesLinkKey("keykeykeykey") || src.MatchesLinkKey("srcsrcsrcsrc") {
		t.Fatal("после перевыпуска открывает только ключ")
	}
	if !(&model.Plan{Code: "abc"}).MatchesLinkKey("abc") {
		t.Fatal("без перевыпуска ключом служит код")
	}

	cfg := &model.BotConfig{Installed: true, Language: "ru"}
	existing := &model.Plan{Code: model.PlanCodeBase, LinkKey: "basekeybasek", Availability: model.PlanAvailLink}
	if p := basePlanFrom(cfg, existing); p.LinkKey != "basekeybasek" {
		t.Fatalf("пересборка «Базового» потеряла ключ ссылки: %q", p.LinkKey)
	}
	if samePlan(existing, &model.Plan{Code: model.PlanCodeBase, Availability: model.PlanAvailLink}) {
		t.Fatal("смена ключа ссылки должна считаться изменением тарифа")
	}
}

// Копия тарифа получает свою ссылку; экспорт ключ не пишет, импорт поверх
// тарифа ключ сохраняет.
func TestPlanLink_KeyDupExportImport(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)
	planTap(t, a, "pln:avrkc:"+p.Code)
	src, _ := fs.GetPlan(ctx, p.Code)

	planTap(t, a, "pln:dup:"+p.Code)
	list, _ := fs.ListPlans(ctx)
	if len(list) != 2 {
		t.Fatalf("копия не создана: %d", len(list))
	}
	for _, c := range list {
		if c.Code != p.Code && c.LinkKey != "" {
			t.Fatalf("копия унаследовала ключ ссылки: %+v", c)
		}
	}

	planTap(t, a, "pln:exp:"+p.Code)
	data := fm.docs["plan_"+p.Code+".json"]
	if len(data) == 0 {
		t.Fatal("экспорт не записан")
	}
	if strings.Contains(string(data), src.LinkKey) {
		t.Fatalf("ключ ссылки попал в файл экспорта: %s", data)
	}
	planTap(t, a, "pln:imp")
	fm.downloads = map[string][]byte{"file-1": data}
	a.handleDocument(ctx, &models.Message{
		Chat: models.Chat{ID: planAdmin}, From: &models.User{ID: planAdmin},
		Document: &models.Document{FileID: "file-1", FileSize: int64(len(data))},
	})
	planTap(t, a, "pln:impok")
	if got, _ := fs.GetPlan(ctx, p.Code); got == nil || got.LinkKey != src.LinkKey {
		t.Fatalf("импорт поверх тарифа сменил ключ ссылки: %+v", got)
	}
}

// Документы перед покупкой: после «Принимаю» возвращается та же карточка, в
// том числе для перевыпущенной ссылки (код ею уже не открывается) и для
// продления своего тарифа.
func TestPlanLink_RegenLegalResume(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)
	planTap(t, a, "pln:avrkc:"+p.Code)
	got, _ := fs.GetPlan(ctx, p.Code)
	key := got.LinkKey
	a.botCfg.Legal = model.LegalConfig{Terms: model.LegalDoc{Text: "правила"}, GateBuy: true}

	// Новичок по новой ссылке.
	const uid int64 = 850
	a.handleMessage(ctx, msgText(uid, "/start plan_"+key))
	if !slices.Contains(fm.allCallbackData(), "terms:accept") {
		t.Fatalf("документы не показаны: %v", fm.allCallbackData())
	}
	a.handleCallback(ctx, cb(uid, "terms:accept"))
	if !strings.Contains(fm.last(), "VIP") || !hasCallback(fm, "plb:"+p.Code+":1:"+key) {
		t.Fatalf("после «Принимаю» должна вернуться карточка с кнопками ключа: %q %v", fm.last(), fm.lastKB)
	}

	// Документы включили, когда карточка уже была открыта, а бот успел
	// перезапуститься: кнопка с ключом → документы → та же карточка.
	a.botCfg.Legal = model.LegalConfig{}
	const late int64 = 852
	a.handleMessage(ctx, msgText(late, "/start plan_"+key))
	a.webMu.Lock()
	a.linkPlans = nil
	a.webMu.Unlock()
	a.botCfg.Legal = model.LegalConfig{Terms: model.LegalDoc{Text: "правила"}, GateBuy: true}
	a.handleCallback(ctx, cb(late, "plb:"+p.Code+":1:"+key))
	a.handleCallback(ctx, cb(late, "terms:accept"))
	if !hasCallback(fm, "plb:"+p.Code+":1:"+key) {
		t.Fatalf("после «Принимаю» с кнопки ключа должна вернуться карточка: %q %v", fm.last(), fm.lastKB)
	}

	// Продление своего: документы при нажатии срока.
	const owner int64 = 851
	markPaid(t, fs, owner, p.Code)
	a.handleCallback(ctx, cb(owner, "plb:"+p.Code+":1"))
	a.handleCallback(ctx, cb(owner, "terms:accept"))
	if !strings.Contains(fm.last(), "VIP") || strings.Contains(fm.last(), "недоступен") {
		t.Fatalf("продление после «Принимаю» должно вернуть карточку: %q", fm.last())
	}
}

// «Назад» с экрана оплаты после перевыпуска не выдаёт новый ключ тому, кто
// открыл старую ссылку.
func TestPlanLink_BackAfterRegenNoNewKey(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailLink)
	planTap(t, a, "pln:avrkc:"+p.Code)
	k1 := func() string { g, _ := fs.GetPlan(ctx, p.Code); return g.LinkKey }()

	const uid int64 = 860
	a.handleMessage(ctx, msgText(uid, "/start plan_"+k1))
	a.handleCallback(ctx, cb(uid, "plb:"+p.Code+":1:"+k1))
	planTap(t, a, "pln:avrkc:"+p.Code)
	k2 := func() string { g, _ := fs.GetPlan(ctx, p.Code); return g.LinkKey }()
	a.webMu.Lock()
	a.linkPlans = nil
	a.webMu.Unlock()

	a.handleCallback(ctx, cb(uid, "plbk"))
	for _, d := range fm.allCallbackData() {
		if strings.Contains(d, k2) {
			t.Fatalf("«Назад» выдал новый ключ ссылки: %v", fm.allCallbackData())
		}
	}
}

// Уведомление админу о входе называет новичка по имени, а не голым ID.
func TestRefAccess_AdminSeesNewcomerName(t *testing.T) {
	a, fm, _ := closedRefApp(t, true)
	ctx := context.Background()
	m := msgText(300, "/start ref_200")
	m.From.Username = "newbie_user"
	a.handleMessage(ctx, m)
	note := ""
	for _, msg := range strings.Split(fm.joined(), "\n---\n") {
		if strings.Contains(msg, "По реферальной ссылке") {
			note = msg
		}
	}
	if !strings.Contains(note, "newbie_user") {
		t.Fatalf("в уведомлении админу нет имени новичка: %q", note)
	}
}

// Ссылку с коротким или общеизвестным кодом бот предлагает перевыпустить.
func TestPlanLink_GuessableHint(t *testing.T) {
	for _, tc := range []struct {
		p    model.Plan
		weak bool
	}{
		{model.Plan{Code: model.PlanCodeBase}, true},
		{model.Plan{Code: "vip"}, true},
		{model.Plan{Code: "vipvipvipvip"}, false},
		{model.Plan{Code: "vip", LinkKey: "keykeykeykey"}, false},
	} {
		if got := planLinkGuessable(&tc.p); got != tc.weak {
			t.Errorf("%+v: угадываемость %v, ждали %v", tc.p, got, tc.weak)
		}
	}

	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	_ = fs.SavePlan(ctx, &model.Plan{Code: "vip", Name: "VIP", Enabled: true, Availability: model.PlanAvailLink,
		Durations: []model.PlanDuration{{Months: 1, Base: "100"}}})
	planTap(t, a, "pln:av:vip")
	if !strings.Contains(fm.last(), "легко угадать") {
		t.Fatalf("нет подсказки перевыпустить угадываемую ссылку: %q", fm.last())
	}
	planTap(t, a, "pln:avrkc:vip")
	if strings.Contains(fm.last(), "легко угадать") {
		t.Fatalf("после перевыпуска подсказка лишняя: %q", fm.last())
	}
}
