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
