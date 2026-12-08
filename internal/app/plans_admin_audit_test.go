package app

import (
	"context"
	"errors"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

type failedPlanReorderStore struct {
	storage.Storage
	remaining int
}

func (s *failedPlanReorderStore) SavePlan(ctx context.Context, plan *model.Plan) error {
	if s.remaining == 0 {
		return errors.New("plan storage unavailable")
	}
	s.remaining--
	return s.Storage.SavePlan(ctx, plan)
}

func TestTelegramAuditRecordsActualPlanOutcomes(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	const first, second, missing = "private-first", "private-second", "private-missing"
	for order, code := range []string{first, second} {
		if err := st.SavePlan(ctx, &model.Plan{Code: code, Name: code, Order: order,
			Durations: []model.PlanDuration{{Months: 1, Base: "100"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	a.handleCallback(ctx, cb(a.cfg.AdminID, "pln:toggle:"+first))
	a.handleCallback(ctx, cb(a.cfg.AdminID, "pln:sts:WEEK:"+missing))
	a.store = &failedPlanReorderStore{Storage: st, remaining: 1}
	a.handleCallback(ctx, cb(a.cfg.AdminID, "pln:up:"+second))

	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
	for i, want := range []struct {
		action string
		status int
	}{{"pln:up", telegramAuditPartial}, {"pln:sts", telegramAuditFailed}, {"pln:toggle", telegramAuditOK}} {
		if got := items[i]; got.Action != want.action || got.Status != want.status || got.Target != "" {
			t.Errorf("audit entry %d: %+v, want %+v and empty target", i, got, want)
		}
	}
	if plan, err := st.GetPlan(ctx, first); err != nil || plan == nil || !plan.Enabled {
		t.Fatalf("successful toggle did not persist: %+v, %v", plan, err)
	}
}
