package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func TestAdminWebP2PCurrency(t *testing.T) {
	a, _, st := newTestApp(t)
	a.store = st
	a.botCfg = &model.BotConfig{P2P: model.P2PConfig{Currency: "RUB"}}
	ctx := context.Background()
	if err := a.AdminWebSetP2PSettings(ctx, model.AdminWebP2PSettings{}); err != nil {
		t.Fatal(err)
	}
	if got := *a.AdminWebP2PSettings().Currency; got != "RUB" {
		t.Fatalf("omitted currency changed: %q", got)
	}
	currency := " EUR "
	if err := a.AdminWebSetP2PSettings(ctx, model.AdminWebP2PSettings{Currency: &currency}); err != nil {
		t.Fatal(err)
	}
	if got := *a.AdminWebP2PSettings().Currency; got != "EUR" || st.cfg.P2P.Currency != "EUR" {
		t.Fatalf("currency not saved: %q", got)
	}
	currency = "invalid currency with spaces"
	if err := a.AdminWebSetP2PSettings(ctx, model.AdminWebP2PSettings{Currency: &currency}); err == nil {
		t.Fatal("invalid currency accepted")
	}
	if got := *a.AdminWebP2PSettings().Currency; got != "EUR" {
		t.Fatalf("invalid request changed currency: %q", got)
	}
}

func TestAdminWebPanelLogRedactsAndClears(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{})
	a.panel.ImportLogs([]remnawave.APIEvent{
		{Method: "GET", Path: "/api/users?token=secret", Err: "secret", ErrorKind: remnawave.APIErrorDNS, DurationMs: 12},
		{Method: "POST", Path: "/api/users", Status: 200},
	})
	items, available := a.AdminWebAPILog()
	if !available || len(items) != 2 || items[0]["method"] != "POST" || items[0]["error_kind"] != nil ||
		items[1]["path"] != "/api/users" || items[1]["failed"] != true || items[1]["error_kind"] != "dns" || items[1]["error"] != nil || items[1]["err"] != nil {
		t.Fatalf("unexpected log: %#v", items)
	}
	if !a.AdminWebClearAPILog() || len(a.panel.Logs()) != 0 {
		t.Fatal("log was not cleared")
	}
}

func TestAdminWebLegalNormalizationAndClear(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	ctx := context.Background()
	if err := a.AdminWebSetLegal(ctx, model.LegalConfig{Terms: model.LegalDoc{Text: "Terms", URL: "example.com"}}); err != nil {
		t.Fatal(err)
	}
	c := a.AdminWebLegal()
	if c.Terms.URL != "https://example.com" || !c.InMenu || !c.GateBuy || store.cfg.Contact.TermsText != "Terms" {
		t.Fatalf("unexpected config: %+v", c)
	}
	if err := a.AdminWebSetLegal(ctx, model.LegalConfig{Privacy: model.LegalDoc{URL: "javascript:bad"}}); err == nil {
		t.Fatal("invalid URL accepted")
	}
	if err := a.AdminWebSetLegal(ctx, model.LegalConfig{}); err != nil {
		t.Fatal(err)
	}
	if a.AdminWebLegal().Any() || store.cfg.Contact.TermsText != "" {
		t.Fatal("document was not cleared")
	}
}

func TestAdminWebAnalyticsExcludesNonRubAndBalance(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, p := range []model.Payment{
		{TelegramID: 1, Method: model.PayMethodYooKassa, Amount: "100 ₽", Status: model.PaymentPaid, CreatedAt: time.Now().UTC().Format(time.RFC3339)},
		{TelegramID: 1, Method: model.PayMethodBalance, Amount: "100 ₽", Status: model.PaymentPaid},
		{TelegramID: 2, Method: model.PayMethodStars, Amount: "50 ⭐", Status: model.PaymentPaid},
	} {
		p := p
		if err := store.AddPayment(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	d, err := a.AdminWebAnalytics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 100 || d.Today != 100 || d.Payments != 3 || d.Payers != 2 || d.Payments7 != 1 || d.Payments30 != 1 {
		t.Fatalf("analytics: %+v", d)
	}
}

func TestAdminWebTrialPreservesSquads(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{Trial: model.TrialConfig{InternalSquads: []string{"original"}, ExternalSquadUUID: "external"}}
	ctx := context.Background()
	if err := a.AdminWebSetTrial(ctx, model.TrialConfig{Days: 7, InternalSquads: []string{"injected"}}); err != nil {
		t.Fatal(err)
	}
	tc := a.AdminWebTrial()
	if tc.Days != 7 || len(tc.InternalSquads) != 1 || tc.InternalSquads[0] != "original" || tc.ExternalSquadUUID != "external" {
		t.Fatalf("trial: %+v", tc)
	}
	if err := a.AdminWebSetTrial(ctx, model.TrialConfig{ResetUnused: true}); err == nil {
		t.Fatal("zero reset limit accepted")
	}
	if a.AdminWebTrial().Days != 7 {
		t.Fatal("invalid request changed config")
	}
}

func TestAdminWebTrialQuickPreservesOtherSettings(t *testing.T) {
	a, _, store := planAdminApp(t)
	ctx := context.Background()
	trial := model.TrialConfig{
		InternalSquads: []string{"internal"}, ExternalSquadUUID: "external", Strategy: "WEEK",
		AllowBuy: true, Email: true, AddSub: true, ResetUnused: true, ResetUnusedPct: 20, ResetUnusedMax: 3,
	}
	a.botCfg.Trial = trial
	for _, args := range [][3]int{{0, 0, 0}, {31, 0, 0}, {1, -1, 0}, {1, 0, -1}} {
		if err := a.AdminWebSetTrialQuick(ctx, args[0], args[1], args[2]); err == nil {
			t.Fatalf("invalid quick trial was saved: %v", args)
		}
	}
	if !reflect.DeepEqual(a.AdminWebTrial(), trial) || store.cfg != nil {
		t.Fatal("invalid quick trial changed settings")
	}
	if err := a.AdminWebSetTrialQuick(ctx, 30, 0, 4); err != nil {
		t.Fatal(err)
	}
	trial.Enabled = true
	trial.Days = 30
	trial.DeviceLimit = 4
	if got := a.AdminWebTrial(); !reflect.DeepEqual(got, trial) || store.cfg == nil || !reflect.DeepEqual(store.cfg.Trial, trial) {
		t.Fatalf("quick trial settings in use: %+v; persisted: %+v", got, store.cfg)
	}
}

func TestTelegramTrialQuickCommitsOnlyAfterLastStep(t *testing.T) {
	a, messenger, store := planAdminApp(t)
	ctx := context.Background()
	a.botCfg.Trial = model.TrialConfig{Days: 3, TrafficGB: 5, DeviceLimit: 2}
	planTap(t, a, "trial:quick")
	a.handleAdminText(ctx, planAdmin, "7")
	a.handleAdminText(ctx, planAdmin, "-4")
	if got := a.AdminWebTrial(); got.Days != 3 || got.TrafficGB != 5 || got.Enabled || store.cfg != nil {
		t.Fatalf("draft changed live trial: %+v", got)
	}
	// A rule edited while the wizard is open survives the final quick save.
	rule := a.AdminWebTrial()
	rule.AllowBuy = true
	if err := a.AdminWebSetTrial(ctx, rule); err != nil {
		t.Fatal(err)
	}
	a.handleAdminText(ctx, planAdmin, "4")
	got := a.AdminWebTrial()
	if !got.Enabled || got.Days != 7 || got.TrafficGB != 0 || got.DeviceLimit != 4 || !got.AllowBuy || !reflect.DeepEqual(store.cfg.Trial, got) {
		t.Fatalf("saved trial: %+v, persisted: %+v", got, store.cfg)
	}

	a.store = &adminConfigStore{Storage: store, err: errors.New("database unavailable")}
	planTap(t, a, "trial:quick")
	for _, input := range []string{"6", "1", "3"} {
		a.handleAdminText(ctx, planAdmin, input)
	}
	if !reflect.DeepEqual(a.AdminWebTrial(), got) || !strings.Contains(messenger.joined(), i18n.T(a.lang(planAdmin), "err.storage")) {
		t.Fatal("save failure changed live trial or was hidden from the administrator")
	}
}

func TestAdminWebPlanAccessConfirmation(t *testing.T) {
	a, _, _ := planAdminApp(t)
	ctx := context.Background()
	if err := a.syncBasePlan(ctx); err != nil {
		t.Fatal(err)
	}
	code := model.PlanCodeBase
	if err := a.AdminWebSetPlanAccessMode(ctx, code, model.PlanAvailList, false); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"-123", "User@Example.com"} {
		if err := a.AdminWebSetPlanAccessEntry(ctx, code, v, true); err != nil {
			t.Fatal(err)
		}
	}
	state, err := a.AdminWebPlanAccess(ctx, code)
	if err != nil || len(state.Items) != 2 {
		t.Fatalf("state: %+v, %v", state, err)
	}
	if err := a.AdminWebSetPlanAccessMode(ctx, code, model.PlanAvailAll, false); err == nil {
		t.Fatal("cleared without confirmation")
	}
	if err := a.AdminWebSetPlanAccessMode(ctx, code, model.PlanAvailAll, true); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPlanAccessMode(ctx, code, model.PlanAvailList, false); err != nil {
		t.Fatal(err)
	}
	state, err = a.AdminWebPlanAccess(ctx, code)
	if err != nil || len(state.Items) != 0 {
		t.Fatalf("list not cleared: %+v, %v", state, err)
	}
	if err := a.AdminWebSetPlanAccessEntry(ctx, code, "bad@", true); err == nil {
		t.Fatal("invalid email accepted")
	}
}

func TestAdminWebPlanAddSubPreservesSquadsWhenPanelUnavailable(t *testing.T) {
	a, _, _ := planAdminApp(t)
	ctx := context.Background()
	if err := a.syncBasePlan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.editPlan(ctx, model.PlanCodeBase, func(p *model.Plan) error { p.AddSubSquads = []string{"saved"}; return nil }); err != nil {
		t.Fatal(err)
	}
	gb := 0
	if err := a.AdminWebSetPlanAddSub(ctx, model.PlanCodeBase, model.PlanAddSubOn, &gb, nil); err != nil {
		t.Fatal(err)
	}
	p, err := a.planByCode(ctx, model.PlanCodeBase)
	if err != nil || p == nil || len(p.AddSubSquads) != 1 || p.AddSubSquads[0] != "saved" || p.AddSubTrafficGB == nil || *p.AddSubTrafficGB != 0 {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	if err := a.AdminWebSetPlanAddSub(ctx, model.PlanCodeBase, "invalid", nil, nil); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestAdminWebAddSubPreservesInternalFields(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{AddSub: model.AddSubConfig{UsernameSuffix: "_custom", InternalSquads: []string{"saved"}}}
	if err := a.AdminWebSetAddSub(context.Background(), true, 15, "Name", "Description", nil); err != nil {
		t.Fatal(err)
	}
	c := a.AdminWebAddSub()
	if !c.Enabled || c.TrafficGB != 15 || c.UsernameSuffix != "_custom" || len(c.InternalSquads) != 1 || c.InternalSquads[0] != "saved" {
		t.Fatalf("config: %+v", c)
	}
	if err := a.AdminWebSetAddSub(context.Background(), true, -1, "", "", nil); err == nil {
		t.Fatal("negative traffic accepted")
	}
}

func TestAdminWebTrafficAndPackages(t *testing.T) {
	a, _, _ := planAdminApp(t)
	ctx := context.Background()
	code, err := a.AdminWebCreatePlan(ctx, model.PlanKindTraffic, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ action, value string }{{"gb", "10"}, {"price", "150"}, {"pack_add", "5 / 90 / 0"}} {
		if err := a.AdminWebTrafficEdit(ctx, code, v.action, "", v.value); err != nil {
			t.Fatal(err)
		}
	}
	p, err := a.planByCode(ctx, code)
	if err != nil || p.TrafficGB != 10 || p.Traffic == nil || len(p.Traffic.Packs) != 1 {
		t.Fatalf("plan: %+v %v", p, err)
	}
	id := p.Traffic.Packs[0].ID
	if err := a.AdminWebTrafficEdit(ctx, code, "pack_price", id, "-"); err == nil {
		t.Fatal("package without payment method accepted")
	}
	if err := a.AdminWebTrafficEdit(ctx, code, "pack_delete", id, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAdminWebPlanImportSessionAndStaleState(t *testing.T) {
	a, _, _ := planAdminApp(t)
	ctx := context.Background()
	if err := a.syncBasePlan(ctx); err != nil {
		t.Fatal(err)
	}
	data, err := a.AdminWebPlanExport(ctx, model.PlanCodeBase)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := a.AdminWebPlanImportPreview(ctx, data, "session-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebPlanImportCommit(ctx, preview.Nonce, "session-b"); err == nil {
		t.Fatal("other session accepted")
	}
	if err := a.AdminWebPlanImportCommit(ctx, preview.Nonce, "session-a"); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebPlanImportCommit(ctx, preview.Nonce, "session-a"); err == nil {
		t.Fatal("replay accepted")
	}
	preview, err = a.AdminWebPlanImportPreview(ctx, data, "session-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.editPlan(ctx, model.PlanCodeBase, func(p *model.Plan) error { p.Name = "changed"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebPlanImportCommit(ctx, preview.Nonce, "session-a"); err == nil {
		t.Fatal("stale target accepted")
	}
}

func TestAdminWebWalletDefaultsAndSave(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	d, err := a.AdminWebWallet(context.Background())
	if err != nil || !d.TopUp {
		t.Fatalf("default wallet: %+v, %v", d, err)
	}
	if err := a.AdminWebSetWallet(context.Background(), false, true); err != nil {
		t.Fatal(err)
	}
	d, err = a.AdminWebWallet(context.Background())
	if err != nil || d.TopUp || !d.HideForecast || !store.cfg.Wallet.Init {
		t.Fatalf("saved wallet: %+v, %v", d, err)
	}
}

func TestAdminWebUserPaymentsScopedAndPaged(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	if err := store.UpsertUser(ctx, -123); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := store.AddPayment(ctx, &model.Payment{TelegramID: -123, Method: model.PayMethodYooKassa, Status: model.PaymentPaid, Amount: "100 ₽"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.AddPayment(ctx, &model.Payment{TelegramID: 456, Method: model.PayMethodYooKassa, Status: model.PaymentPaid, Amount: "999 ₽"}); err != nil {
		t.Fatal(err)
	}
	first, err := a.AdminWebUserPayments(ctx, -123, 0)
	if err != nil || first.Total != 12 || len(first.Items) != 10 {
		t.Fatalf("first: %+v %v", first, err)
	}
	second, err := a.AdminWebUserPayments(ctx, -123, 1)
	if err != nil || len(second.Items) != 2 || second.Items[0].User.ID != "-123" {
		t.Fatalf("second: %+v %v", second, err)
	}
	if _, err := a.AdminWebUserPayments(ctx, 456, 0); err == nil {
		t.Fatal("missing user accepted")
	}
}

func TestAdminWebPaymentsFilterAndPagination(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for i := 0; i < 23; i++ {
		if err := store.AddPayment(ctx, &model.Payment{TelegramID: -123, Method: model.PayMethodYooKassa, Status: model.PaymentPaid}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.AddPayment(ctx, &model.Payment{TelegramID: 456, Method: model.PayMethodYooKassa, Status: model.PaymentPaid}); err != nil {
		t.Fatal(err)
	}
	items, total, err := a.AdminWebPayments(ctx, 1, -123)
	if err != nil || total != 23 || len(items) != 3 {
		t.Fatalf("filtered page: total=%d items=%d err=%v", total, len(items), err)
	}
	for _, item := range items {
		if item.User.ID != "-123" {
			t.Fatalf("unexpected user: %s", item.User.ID)
		}
	}
	_, total, err = a.AdminWebPayments(ctx, 0, 0)
	if err != nil || total != 24 {
		t.Fatalf("unfiltered total=%d err=%v", total, err)
	}
}

func TestAdminWebPaymentLogSearch(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, entry := range []*model.PayLogEntry{
		{TelegramID: 123, ExtID: "invoice-1", Stage: "paid"},
		{TelegramID: 456, ExtID: "invoice-2", Stage: "paid"},
	} {
		if err := store.AddPayLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"123", "invoice-1"} {
		items, err := a.AdminWebPaymentLog(ctx, query)
		if err != nil || len(items) != 1 || items[0].ExtID != "invoice-1" {
			t.Fatalf("query %q: %#v, %v", query, items, err)
		}
	}
	if _, err := a.AdminWebPaymentLog(ctx, " "); err == nil {
		t.Fatal("empty query accepted")
	}
}

func TestAdminWebDashboardUsesCachedExpiry(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, id := range []int64{1, 2, 3} {
		if err := store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	store.users[1].SubExpireAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	store.users[1].NotifyKind = "trial"
	store.users[2].SubExpireAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	store.users[3].SubExpireAt = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	d, err := a.AdminWebDashboard(ctx)
	if err != nil || d.Users != 3 || d.ActiveCached != 2 || d.TrialCached != 1 || d.Panel != "not_configured" ||
		d.NoSub != 1 || d.Blocked != 0 || d.Pending != 0 || d.AccessClosed {
		t.Fatalf("dashboard: %+v, %v", d, err)
	}
}

func TestAdminWebDashboardUserBreakdown(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{AccessMode: model.AccessWhitelist}
	ctx := context.Background()
	// 100 — админ, 1 — со своим доступом и подпиской, 2 — заблокирован,
	// 3 и 4 — без доступа, -5 — e-mail ждёт одобрения, -6 — e-mail одобрен,
	// 7 — с доступом, без подписки.
	for _, id := range []int64{100, 1, 2, 3, 4, -5, -6, 7} {
		if err := store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	active := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	store.users[1].Whitelisted, store.users[1].SubExpireAt = true, active
	store.users[2].Blocked, store.users[2].SubExpireAt = true, active
	store.users[3].SubExpireAt = active
	store.users[-6].WebApproved = true
	store.users[7].Whitelisted = true
	d, err := a.AdminWebDashboard(ctx)
	if err != nil || d.Users != 8 || d.ActiveCached != 3 || !d.AccessClosed || d.Blocked != 1 || d.Pending != 3 || d.NoSub != 3 {
		t.Fatalf("dashboard: %+v, %v", d, err)
	}
	a.botCfg.AccessMode = model.AccessPublic
	if d, err = a.AdminWebDashboard(ctx); err != nil || d.AccessClosed || d.Pending != 0 || d.Blocked != 1 || d.NoSub != 5 {
		t.Fatalf("public dashboard: %+v, %v", d, err)
	}
}
