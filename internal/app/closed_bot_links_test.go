package app

import (
	"context"
	"slices"
	"strings"
	"testing"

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
	t.Run("ссылка админа", func(t *testing.T) {
		a, _, fs := closedRefApp(t, true)
		_ = fs.UpsertUser(ctx, a.cfg.AdminID)
		if _, ok := a.redeemRefAccess(ctx, 301, "ref_"+itoa64(a.cfg.AdminID)); !ok {
			t.Fatal("ссылка админа должна открывать вход")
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
}
