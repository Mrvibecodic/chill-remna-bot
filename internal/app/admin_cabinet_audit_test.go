package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/rsimport"
	"remnabot/internal/storage"
)

type configSaveFailureStore struct{ storage.Storage }

func (s configSaveFailureStore) SaveConfig(context.Context, *model.BotConfig) error {
	return errors.New("test configuration write failed")
}

func TestTelegramSettingsAuditSurvivesRequestCancellation(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.auditTelegramInputResult(ctx, "input:panel_token", telegramAuditOK)
	a.auditTelegramActionResult(ctx, "pauth:force:never-audit-this-value", telegramAuditFailed)
	items, total, err := st.ListAdminAudit(context.Background(), 20, 0)
	if err != nil || total != 2 || !hasTelegramAudit(items, "input:panel_token", telegramAuditOK) ||
		!hasTelegramAudit(items, "pauth:force", telegramAuditFailed) {
		t.Fatalf("audit items=%+v total=%d err=%v", items, total, err)
	}
}

func TestTelegramSystemAuditRecordsWebhookOutcomes(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	adminID := a.cfg.AdminID
	input := func(kind, value string) {
		a.getUI(adminID).adminInput = kind
		a.handleMessage(ctx, privText(adminID, value))
	}
	a.handleCallback(ctx, cb(adminID, "wh:apply"))
	input("wh_domain", "not a domain")
	input("wh_addr", "18081")
	if got := a.AdminWebWebhook().ListenAddr; got != ":18081" {
		t.Fatalf("saved port = %q", got)
	}
	a.store = configSaveFailureStore{st}
	input("wh_addr", "18082")
	if got := a.AdminWebWebhook().ListenAddr; got != ":18081" {
		t.Fatalf("unpersisted port leaked into runtime: %q", got)
	}
	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 5 {
		t.Fatalf("audit items=%+v total=%d err=%v", items, total, err)
	}
	for _, expected := range []struct {
		action string
		status int
	}{
		{"wh:apply", telegramAuditFailed},
		{"input:wh_domain", telegramAuditFailed},
		{"input:wh_addr", telegramAuditAccepted},
		{"wh:port_result", telegramAuditPartial},
		{"input:wh_addr", telegramAuditFailed},
	} {
		if !hasTelegramAudit(items, expected.action, expected.status) {
			t.Fatalf("missing %s status %d in %+v", expected.action, expected.status, items)
		}
	}
}

func TestTelegramSystemAuditPanelRejectsStaleForcedConnection(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	srv, _ := tokenStub(t, "verified-token", 5)
	a.botCfg.Panel = model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "old-token"}
	adminID := a.cfg.AdminID
	a.handleCallback(ctx, cb(adminID, "pauth:token"))
	a.handleMessage(ctx, privText(adminID, "unverified-token"))
	if a.getUI(adminID).panelPending == nil {
		t.Fatal("missing unsuccessful verification draft")
	}
	if _, err := a.AdminWebPanelConnection(ctx, "token", "verified-token", "", "", false); err != nil {
		t.Fatal(err)
	}
	a.handleCallback(ctx, cb(adminID, "pauth:force"))
	saved, _, err := st.LoadConfig(ctx)
	if err != nil || saved.Panel.APIToken != "verified-token" {
		t.Fatalf("stale confirmation replaced the current token, err=%v", err)
	}
	items, _, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || !hasTelegramAudit(items, "input:panel_token", telegramAuditFailed) ||
		!hasTelegramAudit(items, "pauth:force", telegramAuditFailed) {
		t.Fatalf("audit items=%+v err=%v", items, err)
	}
}

func TestTelegramSystemAuditRecordsWizardResult(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	srv, _ := tokenStub(t, "new-token", 5)
	w := &wizard{reconfig: true, cfg: model.BotConfig{DBKind: model.DBSQLite,
		Panel: model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "rejected"}}}
	a.verify(ctx, a.cfg.AdminID, w)
	w.cfg.Panel.APIToken = "new-token"
	a.verify(ctx, a.cfg.AdminID, w)
	items, _, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || !hasTelegramAudit(items, "reconfigure:result", telegramAuditFailed) ||
		!hasTelegramAudit(items, "reconfigure:result", telegramAuditOK) {
		t.Fatalf("audit items=%+v err=%v", items, err)
	}
}

func TestTelegramSystemAuditLegalSaveAndConsentReset(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	adminID := a.cfg.AdminID
	a.handleCallback(ctx, cb(adminID, "leg:tt"))
	a.handleMessage(ctx, privText(adminID, "Initial terms"))
	a.store = configSaveFailureStore{st}
	a.handleCallback(ctx, cb(adminID, "leg:tt"))
	a.handleMessage(ctx, privText(adminID, "Failed replacement"))
	if got := a.legalCfg().Terms.Text; got != "Initial terms" {
		t.Fatalf("legal text after failed save = %q", got)
	}
	if err := st.UpsertUser(ctx, 555); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTermsAccepted(ctx, 555, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	a.handleCallback(ctx, cb(adminID, "leg:reset"))
	a.handleCallback(ctx, cb(adminID, "leg:resetok"))
	u, err := st.GetUser(ctx, 555)
	if err != nil || u.TermsAcceptedAt != "" {
		t.Fatalf("consent was not reset: user=%+v err=%v", u, err)
	}
	items, _, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || !hasTelegramAudit(items, "leg:resetok", telegramAuditOK) ||
		!hasTelegramAudit(items, "input:leg_terms_text", telegramAuditOK) ||
		!hasTelegramAudit(items, "input:leg_terms_text", telegramAuditFailed) {
		t.Fatalf("audit items=%+v err=%v", items, err)
	}
}

type rsAuditStore struct{ storage.Storage }

func (s rsAuditStore) SetTrialUsed(context.Context, int64, string) error {
	return errors.New("trial write failed")
}

func TestTelegramSystemAuditRemnashopPartialAndReplay(t *testing.T) {
	a, msg, st := bkTestApp(t)
	a.store = rsAuditStore{st}
	ctx := context.Background()
	parsed, err := rsimport.Load(strings.NewReader(rsTestDump))
	if err != nil {
		t.Fatal(err)
	}
	adminID := a.cfg.AdminID
	a.rsDumpSet(adminID, parsed)
	a.handleCallback(ctx, cb(adminID, "rsimp:apply"))
	a.handleCallback(ctx, cb(adminID, "rsimp:apply"))
	if !strings.Contains(msg.joined(), "Ошибок при записи: 1") {
		t.Fatal("import report did not include trial write failure")
	}
	items, _, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || !hasTelegramAudit(items, "rsimp:apply", telegramAuditAccepted) ||
		!hasTelegramAudit(items, "rsimp:apply", telegramAuditFailed) ||
		!hasTelegramAudit(items, "rsimp:result", telegramAuditPartial) {
		t.Fatalf("audit items=%+v err=%v", items, err)
	}
}

func hasTelegramAudit(items []model.AdminAuditEntry, action string, status int) bool {
	for _, item := range items {
		if item.Source == "telegram" && item.Action == action && item.Status == status && item.Target == "" {
			return true
		}
	}
	return false
}

func TestTelegramSettingsAuditRecordsPersistenceWithoutValues(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	const secret = "test-secret-should-never-appear-in-the-audit"
	a.getUI(a.cfg.AdminID).adminInput = "yk_secret"
	a.handleMessage(ctx, privText(a.cfg.AdminID, secret))
	config, ok, err := st.LoadConfig(ctx)
	if err != nil || !ok || config.YooKassa.SecretKey != secret {
		t.Fatal("configuration update did not persist")
	}

	a.getUI(a.cfg.AdminID).adminInput = "yk_return"
	a.handleMessage(ctx, privText(a.cfg.AdminID, "invalid URL"))

	a.store = configSaveFailureStore{st}
	a.getUI(a.cfg.AdminID).adminInput = "yk_shop"
	a.handleMessage(ctx, privText(a.cfg.AdminID, "test-shop"))

	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("audit events: %+v, total=%d, err=%v", items, total, err)
	}
	for i, want := range []struct {
		action string
		status int
	}{{"input:yk_shop", telegramAuditFailed}, {"input:yk_return", telegramAuditFailed}, {"input:yk_secret", telegramAuditOK}} {
		item := items[i]
		if item.Action != want.action || item.Status != want.status || item.Target != "" {
			t.Fatalf("unexpected audit event: %+v", item)
		}
	}
}
