package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func promoAdminApp(t *testing.T) (*App, *fakeMsg, *fakeStore) {
	t.Helper()
	a, fm, fs := newTestApp(t)
	a.store = fs
	a.botCfg = &model.BotConfig{Installed: true, Language: "ru"}
	return a, fm, fs
}

// Отключённый код не активируется ни в боте, ни в мини-аппе: человек видит
// «Промокод недоступен», бонус не начисляется, код не тратится.
func TestPromo_DisabledRejected(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 300)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "LETO", Kind: model.PromoKindBalance, Value: 100})
	_ = fs.SetPromoDisabled(ctx, "LETO", true)

	for _, src := range []string{model.PromoSourceBot, model.PromoSourceMiniApp, model.PromoSourceWeb} {
		msg, ok := a.redeemPromo(ctx, 300, "leto", src)
		if ok || msg != i18n.T("ru", "promo.disabled") {
			t.Fatalf("%s: ok=%v msg=%q", src, ok, msg)
		}
	}
	if u, _ := fs.GetUser(ctx, 300); u.Balance != 0 {
		t.Fatalf("отключённый код начислил: %d", u.Balance)
	}
	if p, _ := fs.GetPromo(ctx, "LETO"); p.Used != 0 {
		t.Fatalf("отключённый код потрачен: used=%d", p.Used)
	}

	// Включили обратно — работает как прежде.
	_ = fs.SetPromoDisabled(ctx, "LETO", false)
	if _, ok := a.redeemPromo(ctx, 300, "LETO", model.PromoSourceWeb); !ok {
		t.Fatal("включённый код не активировался")
	}
	list, total, _ := fs.PromoRedemptions(ctx, "LETO", 10, 0)
	if total != 1 || len(list) != 1 || list[0].Source != model.PromoSourceWeb {
		t.Fatalf("место активации не записано: %+v", list)
	}
}

// Мини-апп и кабинет записываются как разные места активации.
func TestMiniPromo_Source(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 301)
	_ = fs.UpsertUser(ctx, 302)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "X", Kind: model.PromoKindBalance, Value: 10})
	if r := a.MiniPromo(ctx, 301, "x", false); !r.OK {
		t.Fatalf("мини-апп: %+v", r)
	}
	if r := a.MiniPromo(ctx, 302, "x", true); !r.OK {
		t.Fatalf("кабинет: %+v", r)
	}
	if fs.promoSrc["X|301"] != model.PromoSourceMiniApp || fs.promoSrc["X|302"] != model.PromoSourceWeb {
		t.Fatalf("места: %v", fs.promoSrc)
	}
}

// Нажатие на код в списке открывает карточку, а не удаляет код; в карточке —
// кто активировал, когда и где, и кнопки отключения и удаления.
func TestPromoAdmin_CardFlow(t *testing.T) {
	a, fm, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 300)
	_ = fs.SetUserInfo(ctx, 300, "vasya", "Вася")
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "LETO", Kind: model.PromoKindBalance, Value: 100, MaxUses: 5})
	if _, ok := a.redeemPromo(ctx, 300, "LETO", model.PromoSourceBot); !ok {
		t.Fatal("активация")
	}

	a.handleCallback(ctx, cb(100, "menu:promoadmin"))
	if slices.Contains(fm.lastKBCallbacks(), "pr:del:LETO") {
		t.Fatal("в списке осталась кнопка удаления одним нажатием")
	}
	open := fm.lastKBButton("pr:v:LETO:0")
	if open == "" {
		t.Fatalf("нет кнопки карточки: %v", fm.lastKBCallbacks())
	}

	a.handleCallback(ctx, cb(100, "pr:v:LETO:0"))
	card := fm.last()
	for _, want := range []string{"LETO", "@vasya", i18n.T("ru", "promoadm.src_bot"), "1 / 5"} {
		if !strings.Contains(card, want) {
			t.Fatalf("в карточке нет %q:\n%s", want, card)
		}
	}
	cbs := fm.lastKBCallbacks()
	if !slices.Contains(cbs, "pr:off:LETO") || !slices.Contains(cbs, "pr:del:LETO") {
		t.Fatalf("нет кнопок отключения/удаления: %v", cbs)
	}

	a.handleCallback(ctx, cb(100, "pr:off:LETO"))
	if p, _ := fs.GetPromo(ctx, "LETO"); !p.Disabled {
		t.Fatal("код не отключился")
	}
	if !slices.Contains(fm.lastKBCallbacks(), "pr:on:LETO") {
		t.Fatalf("после отключения нет кнопки включения: %v", fm.lastKBCallbacks())
	}
	a.handleCallback(ctx, cb(100, "menu:promoadmin"))
	if !strings.Contains(fm.last(), i18n.T("ru", "promoadm.mark_off")+" <code>LETO</code>") {
		t.Fatalf("в списке не видно, что код отключён:\n%s", fm.last())
	}

	a.handleCallback(ctx, cb(100, "pr:on:LETO"))
	if p, _ := fs.GetPromo(ctx, "LETO"); p.Disabled {
		t.Fatal("код не включился")
	}

	a.handleCallback(ctx, cb(100, "pr:del:LETO"))
	if p, _ := fs.GetPromo(ctx, "LETO"); p != nil {
		t.Fatal("код не удалён")
	}
}

// Не-админ кнопки управления кодами нажать не может.
func TestPromoAdmin_UserCannotDisable(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 300)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "LETO", Kind: model.PromoKindBalance, Value: 100})
	a.handleCallback(ctx, cb(300, "pr:off:LETO"))
	a.handleCallback(ctx, cb(300, "pr:del:LETO"))
	if p, _ := fs.GetPromo(ctx, "LETO"); p == nil || p.Disabled {
		t.Fatalf("пользователь изменил код: %+v", p)
	}
}

// Код длиннее предела не создаётся: кнопки его карточки не влезли бы в
// 64 байта данных кнопки.
func TestPromoAdmin_CodeTooLong(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	long := strings.Repeat("A", maxPromoCodeBytes+1)
	a.createPromoFromText(ctx, 100, long+" balance 100")
	if p, _ := fs.GetPromo(ctx, long); p != nil {
		t.Fatal("слишком длинный код создан")
	}
	ok := strings.Repeat("Б", maxPromoCodeBytes/2)
	a.createPromoFromText(ctx, 100, ok+" balance 100")
	if p, _ := fs.GetPromo(ctx, ok); p == nil {
		t.Fatal("код в пределах лимита не создан")
	}
	for _, d := range []string{"pr:v:" + ok + ":99", "pr:off:" + ok, "pr:del:" + ok} {
		if len(d) > 64 {
			t.Fatalf("данные кнопки длиннее 64 байт: %d", len(d))
		}
	}
}

// Длина проверяется у кода в том виде, в каком он ляжет в базу: у части
// букв заглавная длиннее строчной.
func TestPromoAdmin_CodeTooLongAfterUpper(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	raw := strings.Repeat("ɐ", maxPromoCodeBytes/2) // 40 байт, заглавными — 60
	a.createPromoFromText(ctx, 100, raw+" balance 100")
	if list, _ := fs.ListPromos(ctx); len(list) != 0 {
		t.Fatalf("код длиннее предела после заглавных создан: %+v", list)
	}
}

// ЛИМИТ и ДНЕЙ — неотрицательные числа; опечатка не превращается молча в
// «без лимита» или «бессрочно».
func TestPromoAdmin_BadLimitAndDays(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	for _, line := range []string{
		"A1 balance 100 -1",
		"A2 balance 100 abc",
		"A3 balance 100 5 -3",
		"A4 balance 100 5 abc",
		"A5 balance 100 5 999999",
	} {
		a.createPromoFromText(ctx, 100, line)
		code := strings.Fields(line)[0]
		if p, _ := fs.GetPromo(ctx, code); p != nil {
			t.Fatalf("%q создан: %+v", line, p)
		}
	}
	a.createPromoFromText(ctx, 100, "OK0 balance 100 0 0")
	if p, _ := fs.GetPromo(ctx, "OK0"); p == nil || p.MaxUses != 0 || p.ExpiresAt != "" {
		t.Fatalf("0 0 — без лимита и бессрочно: %+v", p)
	}
	a.createPromoFromText(ctx, 100, "OK1 balance 100 3 7")
	if p, _ := fs.GetPromo(ctx, "OK1"); p == nil || p.MaxUses != 3 || p.ExpiresAt == "" {
		t.Fatalf("3 7: %+v", p)
	}
}

// Код с отрицательным лимитом, созданный раньше, в базе не активирует никто —
// и в карточке лимит виден нулём, а не «∞».
func TestPromoAdmin_LegacyNegativeLimit(t *testing.T) {
	a, fm, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 300)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "NEG", Kind: model.PromoKindBalance, Value: 10, MaxUses: -1})
	if msg, ok := a.redeemPromo(ctx, 300, "NEG", model.PromoSourceBot); ok || msg != i18n.T("ru", "promo.exhausted") {
		t.Fatalf("отрицательный лимит активировался: ok=%v msg=%q", ok, msg)
	}
	a.handleCallback(ctx, cb(100, "pr:v:NEG:0"))
	if card := fm.last(); !strings.Contains(card, "0 / 0") || strings.Contains(card, "∞") {
		t.Fatalf("лимит в карточке:\n%s", card)
	}
}

// Код длиннее предела (заведён до него или импортом) не ломает список:
// его кнопки идут хэшем, карточка открывается, код отключается и удаляется.
func TestPromoAdmin_LongLegacyCode(t *testing.T) {
	a, fm, fs := promoAdminApp(t)
	ctx := context.Background()
	long := strings.Repeat("Ж", 40) // 80 байт
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: long, Kind: model.PromoKindBalance, Value: 10})
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "SHORT", Kind: model.PromoKindBalance, Value: 10})

	tooLong := func(screen string) {
		t.Helper()
		for _, d := range fm.lastKBCallbacks() {
			if len(d) > 64 {
				t.Fatalf("%s: данные кнопки %d байт: %q", screen, len(d), d)
			}
		}
	}
	a.handleCallback(ctx, cb(100, "menu:promoadmin"))
	tooLong("список")
	ref := promoRef(long)
	if !strings.HasPrefix(ref, promoRefHash) || fm.lastKBButton("pr:v:"+ref+":0") == "" {
		t.Fatalf("нет кнопки длинного кода: %v", fm.lastKBCallbacks())
	}
	if fm.lastKBButton("pr:v:SHORT:0") == "" {
		t.Fatalf("короткий код должен идти как есть: %v", fm.lastKBCallbacks())
	}

	a.handleCallback(ctx, cb(100, "pr:v:"+ref+":0"))
	if !strings.Contains(fm.last(), long) {
		t.Fatalf("карточка длинного кода не открылась:\n%s", fm.last())
	}
	tooLong("карточка")
	a.handleCallback(ctx, cb(100, "pr:off:"+ref))
	if p, _ := fs.GetPromo(ctx, long); p == nil || !p.Disabled {
		t.Fatalf("длинный код не отключился: %+v", p)
	}
	a.handleCallback(ctx, cb(100, "pr:del:"+ref))
	if p, _ := fs.GetPromo(ctx, long); p != nil {
		t.Fatal("длинный код не удалён")
	}
	if p, _ := fs.GetPromo(ctx, "SHORT"); p == nil {
		t.Fatal("удаление по хэшу задело другой код")
	}
	// Хэш, которому ничего не соответствует, просто возвращает к списку.
	a.handleCallback(ctx, cb(100, "pr:off:"+promoRefHash+"0000000000000000"))
}

// Удаление из карточки стирает историю: код с тем же именем — новый.
func TestPromoAdmin_DeleteErasesHistory(t *testing.T) {
	a, _, fs := promoAdminApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 300)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "LETO", Kind: model.PromoKindBalance, Value: 100})
	if _, ok := a.redeemPromo(ctx, 300, "LETO", model.PromoSourceBot); !ok {
		t.Fatal("активация")
	}
	a.handleCallback(ctx, cb(100, "pr:del:LETO"))
	a.createPromoFromText(ctx, 100, "LETO balance 50")
	if _, n, _ := fs.PromoRedemptions(ctx, "LETO", 0, 0); n != 0 {
		t.Fatalf("история удалённого кода осталась: %d", n)
	}
	if _, ok := a.redeemPromo(ctx, 300, "LETO", model.PromoSourceBot); !ok {
		t.Fatal("пересозданный код не активировался")
	}
}
