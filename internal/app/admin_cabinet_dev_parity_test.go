package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"remnabot/internal/model"
)

// failConfigStore роняет запись конфига: общие операции не должны менять
// настройки в памяти, если в базу они не легли.
type failConfigStore struct{ *fakeStore }

func (s failConfigStore) SaveConfig(context.Context, *model.BotConfig) error { return errTestStore }

// Приглашение заводит строку новичка в транзакции хранилища — имя из
// Telegram всё равно записывается, как в newUserRow.
func TestRedeemInviteRemembersTelegramName(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	a.setAccessMode(ctx, model.AccessInvite, false)
	_ = fs.CreateInvite(ctx, &model.Invite{Code: "named", MaxUses: 1})
	if _, ok := a.redeemInvite(withTGName(ctx, "newbie", "Аня"), 700, "named"); !ok {
		t.Fatal("приглашение не сработало")
	}
	u, _ := fs.GetUser(ctx, 700)
	if u == nil || u.Username != "newbie" || u.FirstName != "Аня" {
		t.Fatalf("имя новичка не записано: %+v", u)
	}
}

func TestPromoFromTextLimits(t *testing.T) {
	if _, err := promoFromText(strings.Repeat("Ж", 21) + " balance 10"); !errors.Is(err, errPromoCodeTooLong) {
		t.Fatalf("длинный код: %v", err)
	}
	for _, bad := range []string{"A balance 10 -1", "A balance 10 1 -1", "A balance 10 1 99999999", "A balance x", "A balance 10 1 1 extra"} {
		if _, err := promoFromText(bad); !errors.Is(err, errInvalidPromo) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	p, err := promoFromText("sale days 7 100 30")
	if err != nil || p.Code != "SALE" || p.MaxUses != 100 || p.ExpiresAt == "" {
		t.Fatalf("разбор: %+v %v", p, err)
	}
}

// Отключение кода и история активаций в вебе — те же данные, что в карточке
// кода бота.
func TestAdminWebPromoDisableAndUses(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	if err := a.AdminWebCreatePromo(ctx, "gift balance 50"); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPromoDisabled(ctx, "gift", true); err != nil {
		t.Fatal(err)
	}
	if p, _ := fs.GetPromo(ctx, "GIFT"); p == nil || !p.Disabled {
		t.Fatalf("код не отключён: %+v", p)
	}
	_ = fs.UpsertUser(ctx, 801)
	if _, ok := a.redeemPromo(ctx, 801, "GIFT", model.PromoSourceWeb); ok {
		t.Fatal("отключённый код активирован")
	}
	if err := a.AdminWebSetPromoDisabled(ctx, "GIFT", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.redeemPromo(ctx, 801, "GIFT", model.PromoSourceWeb); !ok {
		t.Fatal("включённый код не активирован")
	}
	uses, err := a.AdminWebPromoUses(ctx, "gift", 0)
	if err != nil || uses.Total != 1 || len(uses.Items) != 1 || uses.Items[0].TelegramID != 801 || uses.Items[0].Source != model.PromoSourceWeb {
		t.Fatalf("история: %+v %v", uses, err)
	}
	if err := a.AdminWebSetPromoDisabled(ctx, "NOPE", true); !errors.Is(err, model.ErrPromoNotFound) {
		t.Fatalf("несуществующий код: %v", err)
	}
}

// Кнопки карточки кода в боте идут через те же операции и пишут аудит.
func TestPromoCardButtonsUseSharedOperations(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	_ = a.AdminWebCreatePromo(ctx, "card balance 5")
	a.handleCallback(ctx, cb(100, "pr:off:CARD"))
	if p, _ := fs.GetPromo(ctx, "CARD"); p == nil || !p.Disabled {
		t.Fatalf("pr:off: %+v", p)
	}
	a.handleCallback(ctx, cb(100, "pr:del:CARD"))
	if p, _ := fs.GetPromo(ctx, "CARD"); p != nil {
		t.Fatalf("pr:del: %+v", p)
	}
}

func TestRefAccessSaveFailureKeepsSetting(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	if err := a.AdminWebSetRefAccess(ctx, true); err != nil || !a.refAccessOn() || fs.cfg == nil || !fs.cfg.RefAccess {
		t.Fatalf("включение: %v", err)
	}
	a.store = failConfigStore{fs}
	if err := a.AdminWebSetRefAccess(ctx, false); err == nil {
		t.Fatal("сбой записи не возвращён")
	}
	if !a.refAccessOn() {
		t.Fatal("настройка выключена в памяти, хотя в базу не легла")
	}
}

func TestAdminWebPlanTrafficMatchesBot(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	code, err := a.AdminWebCreatePlan(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPlanPricing(ctx, code, "base", "100", 1); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPlanPricing(ctx, code, "plan_traffic", "50", 0); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPlanPricing(ctx, code, "traffic", "0", 1); err != nil {
		t.Fatal(err)
	}
	p, _ := fs.GetPlan(ctx, code)
	d := p.Duration(1)
	if p.TrafficGB != 50 || d == nil || d.TrafficGB == nil || *d.TrafficGB != 0 || p.TrafficGBFor(d) != 0 {
		t.Fatalf("0 у срока — явный безлимит: %+v %+v", p, d)
	}
	if err := a.AdminWebSetPlanPricing(ctx, code, "traffic", "-", 1); err != nil {
		t.Fatal(err)
	}
	p, _ = fs.GetPlan(ctx, code)
	if d := p.Duration(1); d == nil || d.TrafficGB != nil || p.TrafficGBFor(d) != 50 {
		t.Fatalf("«-» — трафик тарифа: %+v", d)
	}
	if err := a.AdminWebSetPlanPricing(ctx, code, "plan_traffic", "-5", 0); err == nil {
		t.Fatal("отрицательный трафик принят")
	}
}

func TestAdminWebRegenPlanLink(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	code, err := a.AdminWebCreatePlan(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := fs.GetPlan(ctx, code)
	if err := a.AdminWebRegenPlanLink(ctx, code); err != nil {
		t.Fatal(err)
	}
	after, _ := fs.GetPlan(ctx, code)
	if after.LinkKey == "" || after.LinkKey == before.LinkKey || after.PlanLinkKey() == code {
		t.Fatalf("ключ не перевыпущен: %q → %q", before.LinkKey, after.LinkKey)
	}
	if err := a.AdminWebRegenPlanLink(ctx, "missing"); err == nil {
		t.Fatal("несуществующий тариф")
	}
}

func TestAdminWebMenuButtons(t *testing.T) {
	a, _, fs := newTextsApp(t)
	ctx := context.Background()
	id, err := a.AdminWebAddMenuButton(ctx, model.MenuButtonURL, "  Канал  ", "@mychannel")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.AdminWebAddMenuButton(ctx, model.MenuButtonWebApp, "Сайт", "example.com/app")
	if err != nil {
		t.Fatal(err)
	}
	d := a.AdminWebMenuButtons()
	if len(d.Items) != 2 || d.Items[0].Text != "Канал" || d.Items[1].URL != "https://example.com/app" || fs.cfg == nil || len(fs.cfg.MenuButtons.Items) != 2 {
		t.Fatalf("добавление: %+v", d.Items)
	}
	var refusal model.AdminMenuButtonError
	kind := model.MenuButtonWebApp
	if err := a.AdminWebEditMenuButton(ctx, id, model.AdminMenuButtonChange{Kind: &kind}); !errors.As(err, &refusal) || refusal.Code != "kind_need_https" {
		t.Fatalf("t.me мини-аппом: %v", err)
	}
	same, style := true, model.MenuStyleSuccess
	if err := a.AdminWebEditMenuButton(ctx, id, model.AdminMenuButtonChange{SameRow: &same, Style: &style}); err != nil {
		t.Fatal(err)
	}
	if b := a.AdminWebMenuButtons().Items[0]; b.SameRow || b.Style != model.MenuStyleSuccess {
		t.Fatalf("первая кнопка не цепляется к предыдущей: %+v", b)
	}
	if err := a.AdminWebEditMenuButton(ctx, second, model.AdminMenuButtonChange{SameRow: &same}); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebMoveMenuButton(ctx, second, -1); err != nil {
		t.Fatal(err)
	}
	if items := a.AdminWebMenuButtons().Items; items[0].ID != second || items[0].SameRow {
		t.Fatalf("перестановка: %+v", items)
	}
	if err := a.AdminWebSetMenuButtonIcon(ctx, second, "abc"); !errors.As(err, &refusal) || refusal.Code != "bad_icon" {
		t.Fatalf("иконка: %v", err)
	}
	if err := a.AdminWebSetMenuButtonIcon(ctx, second, "5368324170671202286"); err != nil {
		t.Fatal(err)
	}
	if a.AdminWebMenuButtons().Items[0].Icon != "5368324170671202286" {
		t.Fatal("иконка не сохранена")
	}

	a.store = failConfigStore{fs}
	if err := a.AdminWebSetMenuButtonsTop(ctx, true); err == nil || a.menuButtonsCfg().Top {
		t.Fatalf("сбой записи: %v, top=%v", err, a.menuButtonsCfg().Top)
	}
	a.store = fs
	if err := a.AdminWebDeleteMenuButton(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebDeleteMenuButton(ctx, id); !errors.Is(err, model.ErrMenuButtonGone) {
		t.Fatalf("повторное удаление: %v", err)
	}
	for i := 0; i < model.MenuButtonsMax; i++ {
		_, err = a.AdminWebAddMenuButton(ctx, model.MenuButtonURL, "Кнопка", "https://example.com")
	}
	if !errors.Is(err, model.ErrMenuButtonsFull) || len(a.AdminWebMenuButtons().Items) != model.MenuButtonsMax {
		t.Fatalf("предел кнопок: %v", err)
	}
}

// Сбой записи конфига в боте больше не выглядит успехом: кнопка остаётся
// прежней, админ видит ошибку.
func TestMenuButtonsBotSaveFailure(t *testing.T) {
	a, fm, fs := newTextsApp(t)
	ctx := context.Background()
	id, err := a.AdminWebAddMenuButton(ctx, model.MenuButtonURL, "Канал", "@mychannel")
	if err != nil {
		t.Fatal(err)
	}
	a.store = failConfigStore{fs}
	a.handleCallback(ctx, cb(100, "mbt:h:"+id))
	if a.menuButtonsCfg().Items[0].Hidden {
		t.Fatal("кнопка скрыта в памяти, хотя конфиг не записан")
	}
	if !strings.Contains(strings.Join(fm.texts, "\n"), "❌") {
		t.Fatalf("админ не увидел ошибку: %v", fm.texts)
	}
}
