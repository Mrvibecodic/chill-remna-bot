package app

import (
	"context"
	"errors"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func TestTelegramAuditReferralTrialValidationAndQuickSave(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	a.botCfg.Referral.BonusValue = 15
	a.botCfg.Trial = model.TrialConfig{Days: 2, ResetUnusedPct: 45}
	for _, step := range []struct {
		action string
		field  string
	}{
		{"ref:value", "ref_value"},
		{"trial:resetpct", "trial_reset_pct"},
	} {
		a.handleCallback(ctx, cb(admin, step.action))
		a.handleMessage(ctx, privText(admin, "not-a-number"))
		items, _, err := st.ListAdminAudit(ctx, 1, 0)
		if err != nil || len(items) != 1 || items[0].Action != "input:"+step.field || items[0].Status != telegramAuditFailed || items[0].Target != "" {
			t.Fatalf("invalid %s audit: %+v, %v", step.field, items, err)
		}
		if a.getUI(admin).adminInput != step.field {
			t.Fatalf("invalid %s input should be retryable", step.field)
		}
	}
	if a.botCfg.Referral.BonusValue != 15 || a.botCfg.Trial.ResetUnusedPct != 45 {
		t.Fatal("invalid input changed the configured values")
	}
	quickTrial := func() {
		a.handleCallback(ctx, cb(admin, "trial:quick"))
		for _, value := range []string{"7", "15", "2"} {
			a.handleMessage(ctx, privText(admin, value))
		}
	}
	a.store = configSaveFailureStore{st}
	quickTrial()
	items, _, err := st.ListAdminAudit(ctx, 1, 0)
	if err != nil || len(items) != 1 || items[0].Action != "input:trial_q_hwid" || items[0].Status != telegramAuditFailed || a.botCfg.Trial.Days != 2 {
		t.Fatalf("failed quick-trial audit: %+v, %v", items, err)
	}
	a.store = st
	quickTrial()
	items, _, err = st.ListAdminAudit(ctx, 1, 0)
	if err != nil || len(items) != 1 || items[0].Action != "input:trial_q_hwid" || items[0].Status != telegramAuditOK || a.botCfg.Trial.Days != 7 || !a.botCfg.Trial.Enabled {
		t.Fatalf("successful quick-trial audit: %+v, %v", items, err)
	}
}

func TestAdminAddSubSyncAuditSeparatesStartAndTerminalResults(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	a.botCfg.AddSub = model.AddSubConfig{Init: true}
	a.handleCallback(ctx, cb(a.cfg.AdminID, "addsub:sync:upd"))
	a.botCfg.AddSub.Enabled = true
	// Invalid transport URL fails on request construction, before a socket is opened.
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: "http://[invalid"})
	a.handleCallback(ctx, cb(a.cfg.AdminID, "addsub:sync:upd"))
	if err := a.AdminWebStartAddSubSync(ctx, true); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		source, action string
		status         int
	}{
		{"web", "addsub:sync_result", telegramAuditFailed},
		{"telegram", "addsub:sync", telegramAuditAccepted},
		{"telegram", "addsub:sync_result", telegramAuditFailed},
		{"telegram", "addsub:sync", telegramAuditFailed},
	}
	items, total, err := st.ListAdminAudit(ctx, 10, 0)
	if err != nil || len(items) != len(want) || total != len(want) {
		t.Fatalf("sync audit: %+v, total=%d, err=%v", items, total, err)
	}
	for i, item := range items {
		if item.Source != want[i].source || item.Action != want[i].action || item.Status != want[i].status || item.Target != "" {
			t.Errorf("entry %d: %+v, want %+v and no target", i, item, want[i])
		}
	}
}

func TestAddSubSyncAuditClassifiesPartialCompletion(t *testing.T) {
	for _, tc := range []struct {
		stats addSubStats
		want  int
	}{
		{addSubStats{ok: 2}, telegramAuditOK},
		{addSubStats{ok: 1, failed: 1}, telegramAuditPartial},
		{addSubStats{migrated: 1, err: errors.New("stopped after migration")}, telegramAuditPartial},
		{addSubStats{failed: 2}, telegramAuditFailed},
	} {
		if got := tc.stats.auditStatus(); got != tc.want {
			t.Errorf("audit status for %+v: got %d want %d", tc.stats, got, tc.want)
		}
	}
}
