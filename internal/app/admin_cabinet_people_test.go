package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"

	"remnabot/internal/model"
)

// Числа «Обзора» и отборы списка считаются одинаково — на настоящей базе:
// раньше признак доступа из неё не читался, и в закрытом боте «ждущими»
// выходили все.
func TestAdminUsersFiltersMatchDashboard(t *testing.T) {
	a, _, st := bkTestApp(t)
	a.botCfg.AccessMode = model.AccessInvite
	a.botCfg.Grace.Enabled = true
	ctx := context.Background()
	at := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }
	const day = 24 * time.Hour
	for _, u := range []struct {
		id      int64
		access  bool
		blocked bool
		expire  string
		kind    string
	}{
		{id: 1, access: true, expire: at(30 * day), kind: "paid"},
		{id: 2, access: true, expire: at(2 * day), kind: "paid"},
		{id: 3, access: true, expire: at(day), kind: "trial"},
		{id: 4, access: true, expire: at(-5 * day), kind: "paid"},
		{id: 5, access: true, expire: at(-day), kind: "paid"},
		{id: 6, access: true, expire: at(-2 * day), kind: "paid"}, // в грейсе
		{id: 7}, // без доступа
		{id: 8, access: true, blocked: true, expire: at(day), kind: "paid"},
		{id: 9, access: true}, // подписки не было
	} {
		if err := st.UpsertUser(ctx, u.id); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(st.SetWhitelisted(ctx, u.id, u.access), st.SetSubExpiry(ctx, u.id, u.expire, u.kind)); err != nil {
			t.Fatal(err)
		}
		if u.blocked {
			if err := st.SetBlocked(ctx, u.id, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := st.SaveGrace(ctx, &model.GraceState{TelegramID: 6, PaidExpire: at(-2 * day), GraceUntil: at(day), StartedAt: at(-2 * day)}); err != nil {
		t.Fatal(err)
	}
	d, err := a.AdminWebDashboard(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for filter, want := range map[string]struct {
		ids   []string
		count int
	}{
		"":                       {nil, d.Users},
		model.AdminUsersActive:   {[]string{"1", "2", "3", "8"}, d.ActiveCached},
		model.AdminUsersTrial:    {[]string{"3"}, d.TrialCached},
		model.AdminUsersExpiring: {[]string{"3", "2"}, d.Expiring}, // раньше кончается — выше
		model.AdminUsersExpired:  {[]string{"5", "4"}, 2},          // недавние выше
		model.AdminUsersNoSub:    {[]string{"4", "5", "9"}, d.NoSub},
		model.AdminUsersGrace:    {[]string{"6"}, d.Grace},
		model.AdminUsersBlocked:  {[]string{"8"}, d.Blocked},
		model.AdminUsersPending:  {[]string{"7"}, d.Pending},
	} {
		items, total, err := a.AdminWebUsers(ctx, "", filter, 0)
		if err != nil || total != want.count {
			t.Fatalf("%q: total=%d, на обзоре %d, err=%v", filter, total, want.count, err)
		}
		var ids []string
		for _, u := range items {
			ids = append(ids, u.ID)
			if u.ID == "6" && u.GraceUntil == "" {
				t.Fatal("грейс не виден в списке")
			}
		}
		if filter == "" {
			continue
		}
		if filter != model.AdminUsersExpiring && filter != model.AdminUsersExpired {
			slices.Sort(ids)
		}
		if !slices.Equal(ids, want.ids) {
			t.Fatalf("%q: %v, ждали %v", filter, ids, want.ids)
		}
	}
	if items, total, err := a.AdminWebUsers(ctx, "8", model.AdminUsersBlocked, 0); err != nil || total != 1 || items[0].ID != "8" {
		t.Fatalf("поиск с отбором: %v %d %v", items, total, err)
	}
	if _, _, err := a.AdminWebUsers(ctx, "", "nope", 0); err == nil {
		t.Fatal("неизвестный отбор принят")
	}
	if items, total, err := a.AdminWebUsers(ctx, "", model.AdminUsersActive, 5); err != nil || total != 4 || len(items) != 0 {
		t.Fatalf("страница за концом: %v %d %v", items, total, err)
	}
}

func TestAdminUserDetailShowsDealAndPeople(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, id := range []int64{-5, 7, 8} {
		if err := store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	store.webUsers = map[string]*model.WebUser{"anna@example.com": {TgID: -5, Email: "anna@example.com"}}
	if err := store.SavePlan(ctx, &model.Plan{Code: "vip", Name: "Премиум"}); err != nil {
		t.Fatal(err)
	}
	u := store.users[-5]
	u.Snapshot, u.ReferredBy, u.Balance = &model.PlanSnapshot{Code: "vip", Name: "Старое имя", Months: 1}, 7, 15050
	store.users[7].FirstName, store.users[8].ReferredBy = "Пётр", -5
	store.autopays = map[int64]*model.AutoPay{-5: {TelegramID: -5, Enabled: true, Method: "yookassa", Title: "МИР *1234", Months: 1, Amount: "300", Currency: "RUB"}}
	if err := store.SaveGrace(ctx, &model.GraceState{TelegramID: -5, PaidExpire: "2026-01-01T00:00:00Z", GraceUntil: "2026-01-08T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	d, err := a.AdminWebUserDetail(ctx, -5)
	if err != nil {
		t.Fatal(err)
	}
	if d.User.Email != "anna@example.com" || d.Plan != "Премиум" || d.Referrals != 1 || d.Balance != "150.50" || d.BalanceKopecks != "15050" ||
		d.Referrer == nil || d.Referrer.ID != "7" || d.Referrer.Name != "Пётр" || d.User.GraceUntil == "" || d.PaidUntil == "" ||
		d.AutoPay == nil || !d.AutoPay.Enabled || d.AutoPay.Amount != "300 RUB" {
		t.Fatalf("карточка: %+v", d)
	}
	if d, err = a.AdminWebUserDetail(ctx, 7); err != nil || d.Referrer != nil || d.AutoPay != nil || d.Plan != "" || d.User.GraceUntil != "" {
		t.Fatalf("пустая карточка: %+v, %v", d, err)
	}
}

func TestAdminSetUserBalance(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	if err := store.AddBalance(ctx, 7, 500); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetUserBalance(ctx, 7, 500, 900); err != nil || store.users[7].Balance != 900 {
		t.Fatalf("баланс %d, %v", store.users[7].Balance, err)
	}
	if err := a.AdminWebSetUserBalance(ctx, 7, 500, 900); !errors.Is(err, model.ErrBalanceChanged) {
		t.Fatalf("повтор: %v", err)
	}
	for _, next := range []int64{-1, 900, adminMaxBalance + 1} {
		if err := a.AdminWebSetUserBalance(ctx, 7, 900, next); err == nil || errors.Is(err, model.ErrBalanceChanged) {
			t.Fatalf("%d: %v", next, err)
		}
	}
	logs, err := a.AdminWebPaymentLog(ctx, "7")
	if err != nil || len(logs) != 1 || logs[0].Stage != "balance_admin" || logs[0].Detail != "5 → 9 ₽" {
		t.Fatalf("журнал: %+v, %v", logs, err)
	}
}

func TestAdminExtendUser(t *testing.T) {
	current := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	panel, srv := newGrantPanel(t, current)
	a, _, store := grantApp(t, srv.URL)
	ctx := context.Background()
	if err := store.SetSubExpiry(ctx, grantUser, current, "paid"); err != nil {
		t.Fatal(err)
	}
	preview, err := a.AdminWebUserExpiry(ctx, grantUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AdminWebExtendUser(ctx, grantUser, preview.Ref, "2032-01-01T00:00:00Z", 10); err == nil || panel.patchCount() != 0 {
		t.Fatalf("устаревший срок принят: %v", err)
	}
	for _, days := range []int{0, -1, grantMaxDays + 1} {
		if _, err := a.AdminWebExtendUser(ctx, grantUser, preview.Ref, preview.Expiry, days); err == nil {
			t.Fatalf("%d дней приняты", days)
		}
	}
	got, err := a.AdminWebExtendUser(ctx, grantUser, preview.Ref, preview.Expiry, 10)
	if err != nil {
		t.Fatal(err)
	}
	was, _ := time.Parse(time.RFC3339, current)
	now, perr := time.Parse(time.RFC3339, got)
	if perr != nil || now.Sub(was).Round(time.Hour) != 240*time.Hour || store.users[grantUser].NotifyKind != "paid" {
		t.Fatalf("срок %s → %s (%v)", current, got, perr)
	}
	if body := panel.patches[0]; body["trafficLimitBytes"] != nil || body["activeInternalSquads"] != nil {
		t.Fatalf("дни сменили условия: %v", body)
	}
	store.users[grantUser].Snapshot = &model.PlanSnapshot{Kind: model.PlanKindTraffic, Code: "gb"}
	if _, err := a.AdminWebExtendUser(ctx, grantUser, preview.Ref, preview.Expiry, 10); err == nil {
		t.Fatal("трафик-тариф продлён днями")
	}
}

func TestAdminResetUserTraffic(t *testing.T) {
	panel, srv := newGrantPanel(t, "2030-01-01T00:00:00Z")
	a, _, _ := grantApp(t, srv.URL)
	if err := a.AdminWebResetUserTraffic(context.Background(), grantUser); err != nil || panel.resets != 1 || panel.patchCount() != 0 {
		t.Fatalf("сбросов %d, правок %d, %v", panel.resets, panel.patchCount(), err)
	}
	if err := a.AdminWebResetUserTraffic(context.Background(), 12345); err == nil {
		t.Fatal("сброс у неизвестного пользователя")
	}
}

func TestAdminMessageUser(t *testing.T) {
	a, msg, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, id := range []int64{7, 8, -5} {
		if err := store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	store.users[7].FirstName = "Анна"
	if _, err := a.AdminWebMessageUser(ctx, 7, " Здравствуйте, {name}! "); err != nil || len(msg.posts) != 1 || msg.posts[0].Text != "Здравствуйте, Анна!" {
		t.Fatalf("сообщение: %+v, %v", msg.posts, err)
	}
	msg.sendErrs = map[int64]error{8: fmt.Errorf("%w, blocked", bot.ErrorForbidden)}
	for _, id := range []int64{8, -5} {
		if _, err := a.AdminWebMessageUser(ctx, id, "привет"); !errors.Is(err, model.ErrUserUnreachable) {
			t.Fatalf("%d: %v", id, err)
		}
	}
	for text, code := range map[string]string{" ": model.MessageEmpty, "<b></b>": model.MessageEmpty, strings.Repeat("я", 4097): model.MessageTooLong} {
		var refusal model.MessageRefusal
		if _, err := a.AdminWebMessageUser(ctx, 7, text); !errors.As(err, &refusal) || refusal.Code != code {
			t.Fatalf("%.10q: %v", text, err)
		}
	}
}

// Отчёт за период: прошлый период той же длины, новые клиенты и повторные
// покупки по всей истории, суммы тарифов вместе с оплатой с баланса.
func TestAdminAnalyticsReport(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	vip := &model.PlanSnapshot{Code: "vip", Name: "VIP", Months: 1}
	for _, p := range []model.Payment{
		{TelegramID: 1, Method: model.PayMethodP2P, Months: 1, Amount: "100 RUB", CreatedAt: "2026-01-01T09:00:00Z", Snapshot: vip}, // до прошлого периода
		{TelegramID: 2, Method: model.PayMethodP2P, Months: 1, Amount: "200 RUB", CreatedAt: "2026-01-05T09:00:00Z", Snapshot: vip}, // прошлый период
		{TelegramID: 1, Method: model.PayMethodYooKassa, Months: 1, Amount: "100 RUB", CreatedAt: "2026-01-06T09:00:00Z", Snapshot: vip},
		{TelegramID: 3, Method: model.PayMethodYooKassa, Amount: "500 RUB", CreatedAt: "2026-01-06T10:00:00Z"}, // пополнение
		{TelegramID: 3, Method: model.PayMethodBalance, Months: 1, Amount: "300 RUB", CreatedAt: "2026-01-07T09:00:00Z"},
		{TelegramID: 4, Method: model.PayMethodStars, Months: 1, Amount: "50 ⭐", CreatedAt: "2026-01-07T10:00:00Z", Snapshot: vip},
	} {
		p.Status = model.PaymentPaid
		if err := store.AddPayment(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	out, err := a.AdminWebAnalyticsPeriod(ctx, "2026-01-06", "2026-01-07")
	if err != nil {
		t.Fatal(err)
	}
	if out.Revenue != 600 || out.Payments != 4 || out.Payers != 3 || out.NewClients != 2 || out.Repeat != 1 {
		t.Fatalf("итоги: %+v", out.AdminAnalyticsTotals)
	}
	if p := out.Previous; p.Revenue != 200 || p.Payments != 1 || p.NewClients != 1 || p.Repeat != 0 {
		t.Fatalf("прошлый период: %+v", p)
	}
	if len(out.Days) != 2 || out.Days[0].Revenue != 600 || out.Days[0].Payments != 2 || out.Days[1].Revenue != 0 || out.Days[1].Payments != 2 {
		t.Fatalf("дни: %+v", out.Days)
	}
	if len(out.Plans) != 2 || out.Plans[0] != (model.AdminAnalyticsPlan{Sales: 1, Amount: 300}) || out.Plans[1] != (model.AdminAnalyticsPlan{Name: "VIP", Sales: 2, Amount: 100}) {
		t.Fatalf("тарифы: %+v", out.Plans)
	}
	if _, err := a.AdminWebAnalyticsPeriod(ctx, "1900-01-01", "2026-01-01"); err == nil {
		t.Fatal("слишком длинный период принят")
	}
}

var testPNG = []byte("\x89PNG\r\n\x1a\n0000000000000000")

func TestBroadcastDraftLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		draft model.AdminBroadcastDraft
		code  string
	}{
		"кириллица на весь предел": {model.AdminBroadcastDraft{Text: strings.Repeat("я", 4096)}, ""},
		"разметка не считается":    {model.AdminBroadcastDraft{Text: "<b>" + strings.Repeat("я", 4096) + "</b>"}, ""},
		"эмодзи — две единицы":     {model.AdminBroadcastDraft{Text: strings.Repeat("🎁", 2049)}, model.MessageTooLong},
		"подпись к картинке":       {model.AdminBroadcastDraft{Text: strings.Repeat("я", 1025), Image: testPNG}, model.MessageTooLong},
		"картинка":                 {model.AdminBroadcastDraft{Text: "привет", Image: testPNG}, ""},
		"не картинка":              {model.AdminBroadcastDraft{Text: "привет", Image: []byte("<svg/>")}, model.MessageBadImage},
		"пусто":                    {model.AdminBroadcastDraft{}, model.MessageEmpty},
		"кнопка без адреса":        {model.AdminBroadcastDraft{Text: "привет", ButtonText: "Открыть"}, model.MessageBadURL},
		"кнопка без подписи":       {model.AdminBroadcastDraft{Text: "привет", ButtonURL: "https://example.com"}, model.MessageBadButton},
		"кнопка":                   {model.AdminBroadcastDraft{Text: "привет", ButtonText: "Открыть", ButtonURL: "https://example.com"}, ""},
	} {
		err := checkBroadcastDraft(&tc.draft)
		var refusal model.MessageRefusal
		errors.As(err, &refusal)
		if refusal.Code != tc.code || (err != nil) != (tc.code != "") {
			t.Errorf("%s: %v, ждали %q", name, err, tc.code)
		}
	}
}

// Картинка загружается один раз, дальше уходит по id; кнопка — у каждого.
func TestAdminBroadcastImageAndButton(t *testing.T) {
	a, msg, store := newTestApp(t)
	a.store, a.botCfg = store, &model.BotConfig{}
	a.cfg.DataDir = t.TempDir()
	ctx := context.Background()
	for _, id := range []int64{1000000001, 1000000002, 1000000003} {
		if err := store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	draft := model.AdminBroadcastDraft{Text: "акция", Image: testPNG, ButtonText: "Канал", ButtonURL: "@demo_channel"}
	if plain, err := a.AdminWebBroadcastTest(ctx, draft); err != nil || plain || len(msg.posts) != 1 {
		t.Fatalf("тест: %v, %d", err, len(msg.posts))
	}
	msg.posts = nil
	preview, err := a.AdminWebBroadcastPreview(ctx, draft, "s")
	if err != nil || preview.Count != 3 {
		t.Fatalf("предпросмотр: %+v, %v", preview, err)
	}
	if err := a.AdminWebBroadcastStart(ctx, preview.Nonce, "s"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !a.bcastRunning.Load() })
	if len(msg.posts) != 3 || len(msg.posts[0].Image) == 0 {
		t.Fatalf("отправки: %d", len(msg.posts))
	}
	for i, p := range msg.posts {
		if i > 0 && (p.FileID != "file-1" || p.Image != nil) {
			t.Fatalf("%d: картинка загружается заново", i)
		}
		if len(p.Rows) != 1 || p.Rows[0][0].URL != "https://t.me/demo_channel" || p.Rows[0][0].Text != "Канал" {
			t.Fatalf("%d: кнопка %+v", i, p.Rows)
		}
	}
	if _, err := os.Stat(a.bcastPath(bcastImageFile)); !errors.Is(err, os.ErrNotExist) || bcastFilesExist(a) {
		t.Fatalf("файлы рассылки остались: %v", err)
	}
}

func TestBroadcastResumeKeepsImage(t *testing.T) {
	ctx := context.Background()
	for _, lost := range []bool{false, true} {
		a, msg, store := planAdminApp(t)
		_ = store.UpsertUser(ctx, 1000000001)
		if !lost {
			if err := a.writeBcastBytes(bcastImageFile, testPNG); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.saveBcastJob(&bcastJob{Admin: planAdmin, Text: "акция", IDs: []int64{1000000001}, HasImage: true, Started: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
		a.resumeBroadcast(ctx)
		waitFor(t, func() bool { return !a.bcastRunning.Load() && !bcastFilesExist(a) })
		// Без картинки рассылка не уходит «как получится».
		if want := map[bool]int{false: 1, true: 0}[lost]; len(msg.posts) != want {
			t.Fatalf("картинка потеряна=%v: отправок %d", lost, len(msg.posts))
		}
	}
}

func TestBroadcastSegmentsSoonAndGrace(t *testing.T) {
	a, _ := bcastSegApp(t, false)
	ctx := context.Background()
	soon, err := a.bcastRecipients(ctx, bcastSegs{bcastSegSoon: true}, nil)
	if err != nil || !slices.Contains(soon, 302) || slices.Contains(soon, 304) || slices.Contains(soon, 305) {
		t.Fatalf("истекает скоро: %v, %v", soon, err)
	}
	if err := a.store.SaveGrace(ctx, &model.GraceState{TelegramID: 302, GraceUntil: "2099-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	grace, err := a.bcastRecipients(ctx, bcastSegs{bcastSegGrace: true}, nil)
	if err != nil || !slices.Equal(grace, []int64{302}) {
		t.Fatalf("грейс: %v, %v", grace, err)
	}
	if soon, err = a.bcastRecipients(ctx, bcastSegs{bcastSegSoon: true}, nil); err != nil || slices.Contains(soon, 302) {
		t.Fatalf("человек в грейсе назван истекающим: %v, %v", soon, err)
	}
	if label := bcastSegsLabel("ru", bcastSegs{bcastSegSoon: true, bcastSegGrace: true}, nil); !strings.Contains(label, "Истекает") || !strings.Contains(label, "грейсе") {
		t.Fatalf("подпись: %q", label)
	}
}
