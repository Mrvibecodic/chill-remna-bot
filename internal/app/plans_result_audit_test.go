package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

type planAccessCleanupFailure struct {
	storage.Storage
}

func (s planAccessCleanupFailure) ClearPlanAccess(context.Context, string) error {
	return errors.New("test list cleanup unavailable")
}

func confirmPlanImport(t *testing.T, a *App) {
	t.Helper()
	draft := a.getUI(a.cfg.AdminID).planImport
	if draft == nil {
		t.Fatal("expected a plan import preview")
	}
	a.handleCallback(context.Background(), cb(a.cfg.AdminID, "pln:impok:"+draft.nonce))
}

type expectedPlanAudit struct {
	action string
	status int
}

func checkPlanAudit(t *testing.T, st storage.Storage, want []expectedPlanAudit) {
	t.Helper()
	rows, total, err := st.ListAdminAudit(context.Background(), 20, 0)
	if err != nil || total != len(want) || len(rows) != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", rows, total, err)
	}
	for i, row := range rows {
		if row.Action != want[i].action || row.Status != want[i].status || row.Target != "" {
			t.Errorf("entry %d: %+v, want %+v and empty audit target", i, row, want[i])
		}
	}
}

func TestTelegramPlanAvailabilityAuditDistinguishesPartialCleanup(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	const code = "test-audit-plan"
	admin := a.cfg.AdminID
	if err := st.SavePlan(ctx, &model.Plan{Code: code, Name: "Audit plan", Availability: model.PlanAvailList}); err != nil {
		t.Fatal(err)
	}
	ui := a.getUI(admin)
	ui.adminInput, ui.planCode = "plan_access", code
	a.handleMessage(ctx, privText(admin, "991 invalid"))
	a.handleCallback(ctx, cb(admin, "pln:avm:all:"+code))

	// Список не очищен — режим не меняется: исход неудачный, не частичный.
	a.store = planAccessCleanupFailure{st}
	a.handleCallback(ctx, cb(admin, "pln:avmc:all:"+code))
	got, err := st.GetPlan(ctx, code)
	if err != nil || got == nil || got.Availability != model.PlanAvailList {
		t.Fatalf("availability changed without cleanup: %+v, %v", got, err)
	}
	if exists, err := st.HasPlanAccess(ctx, code, 991, ""); err != nil || !exists {
		t.Fatalf("test cleanup should have left the old list: %v, %v", exists, err)
	}
	// Список очищен, а режим не записался — частичный исход.
	a.store = planSaveFailure{st}
	a.handleCallback(ctx, cb(admin, "pln:avmc:all:"+code))
	if exists, err := st.HasPlanAccess(ctx, code, 991, ""); err != nil || exists {
		t.Fatalf("list should have been cleared: %v, %v", exists, err)
	}
	checkPlanAudit(t, st, []expectedPlanAudit{
		{"pln:avmc", telegramAuditPartial},
		{"pln:avmc", telegramAuditFailed},
		{"pln:avm", telegramAuditFailed},
		{"input:plan_access", telegramAuditPartial},
	})
}

// planSaveFailure — запись тарифа падает.
type planSaveFailure struct {
	storage.Storage
}

func (s planSaveFailure) SavePlan(context.Context, *model.Plan) error {
	return errors.New("test plan save unavailable")
}

func TestTelegramPlanImportAuditRejectsStaleAndReportsPartial(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	const code = "test-import-plan"
	admin := a.cfg.AdminID
	if err := st.SavePlan(ctx, &model.Plan{Code: code, Name: "Original"}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(planFile{
		Format: planFileFormat, Version: 1,
		Plan: planFilePlan{Code: code, Name: "Imported"},
	})
	if err != nil {
		t.Fatal(err)
	}
	messenger.downloads = map[string][]byte{"plan-file": data}
	preview := func() string {
		t.Helper()
		a.handleCallback(ctx, cb(admin, "pln:imp"))
		a.handleDocument(ctx, &models.Message{
			Chat: models.Chat{ID: admin}, From: &models.User{ID: admin},
			Document: &models.Document{FileID: "plan-file", FileSize: int64(len(data))},
		})
		if draft := a.getUI(admin).planImport; draft != nil {
			return draft.nonce
		}
		t.Fatal("preview was not saved")
		return ""
	}
	old := preview()
	current := preview()
	a.handleCallback(ctx, cb(admin, "pln:impok:"+old))
	if d := a.getUI(admin).planImport; d == nil || d.nonce != current {
		t.Fatal("a stale button consumed a newer preview")
	}
	if err := st.SavePlan(ctx, &model.Plan{Code: code, Name: "Edited after preview"}); err != nil {
		t.Fatal(err)
	}
	confirmPlanImport(t, a)
	if got, err := st.GetPlan(ctx, code); err != nil || got == nil || got.Name != "Edited after preview" {
		t.Fatalf("stale preview overwrote newer settings: %+v, %v", got, err)
	}

	preview()
	a.store = planAccessCleanupFailure{st}
	confirmPlanImport(t, a)
	if got, err := st.GetPlan(ctx, code); err != nil || got == nil || got.Name != "Imported" {
		t.Fatalf("plan was not saved before the injected cleanup error: %+v, %v", got, err)
	}

	a.store = st
	preview()
	confirmPlanImport(t, a)
	checkPlanAudit(t, st, []expectedPlanAudit{
		{"pln:impok", telegramAuditOK},
		{"pln:impok", telegramAuditPartial},
		{"pln:impok", telegramAuditFailed},
		{"pln:impok", telegramAuditFailed},
	})
}
