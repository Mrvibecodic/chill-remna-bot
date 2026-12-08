package app

import (
	"context"
	"slices"
	"testing"

	"remnabot/internal/model"
)

func TestTelegramPlanSquadAuditRejectsInvalidScope(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	const code = "audit-plan-squads"
	admin := a.cfg.AdminID
	if err := st.SavePlan(ctx, &model.Plan{Code: code, Name: "Audit plan"}); err != nil {
		t.Fatal(err)
	}
	a.getUI(admin).planEdit = code
	h := planEditHash(code)
	a.handleCallback(ctx, cb(admin, "plq:i:invalid:"+h+":unintended"))
	a.handleCallback(ctx, cb(admin, "plq:i:0:"+h+":chosen"))

	p, err := st.GetPlan(ctx, code)
	if err != nil || p == nil || !slices.Equal(p.IntSquads, []string{"chosen"}) {
		t.Fatalf("whole-plan squads: %+v, %v", p, err)
	}
	rows, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 2 || len(rows) != 2 || rows[0].Status != telegramAuditOK || rows[1].Status != telegramAuditFailed {
		t.Fatalf("audit: %+v, total=%d, err=%v", rows, total, err)
	}
	for _, row := range rows {
		if row.Action != "plq:i" || row.Target != "" {
			t.Errorf("unexpected raw callback data in audit: %+v", row)
		}
	}
}
