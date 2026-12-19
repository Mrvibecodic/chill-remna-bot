package app

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"remnabot/internal/model"
)

func TestTelegramTributeAuditTracksMutationOutcomes(t *testing.T) {
	trbAPI(t)
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	wrapped := &gatewayAuditStore{Storage: st}
	a.store = wrapped

	type action struct {
		callback string
		input    string
		key      string
		failSave bool
		status   int
	}
	const ok, failed = telegramAuditOK, telegramAuditFailed
	steps := []action{
		{callback: "trb:toggle", key: "trb:toggle", status: ok},
		{callback: "trb:toggle", key: "trb:toggle", failSave: true, status: failed},
		{callback: "trb:key", input: "key", key: "input:trb_key", status: ok},
		{callback: "trb:url", input: "invalid", key: "input:trb_url", status: failed},
		{callback: "trb:url", input: trbBaseURL, key: "input:trb_url", status: ok},
		{callback: "trb:ps:base:invalid", key: "trb:ps", status: failed},
		{callback: "trb:ps:base:999", key: "trb:ps", status: failed},
		{callback: "trb:ps:base:7", key: "trb:ps", failSave: true, status: failed},
		{callback: "trb:ps:base:7", key: "trb:ps", status: ok},
		{callback: "trb:id:base", input: "invalid", key: "input:trb_plid", status: failed},
		{callback: "trb:id:base", input: "#99", key: "input:trb_plid", status: ok},
		{callback: "trb:u:base", input: trbVipURL, key: "input:trb_plurl", failSave: true, status: failed},
		{callback: "trb:u:base", input: trbVipURL, key: "input:trb_plurl", status: ok},
		{callback: "trb:rm:base", key: "trb:rm", failSave: true, status: failed},
		{callback: "trb:rm:base", key: "trb:rm", status: ok},
		{callback: "trb:rm:base", key: "trb:rm", status: failed},
		{callback: "trb:fgy:invalid", key: "trb:fgy", status: failed},
		{callback: "trb:fgy:99", key: "trb:fgy", failSave: true, status: failed},
		{callback: "trb:fgy:99", key: "trb:fgy", status: ok},
		{callback: "trb:fgy:99", key: "trb:fgy", status: failed},
	}
	for _, step := range steps {
		before := a.tributeCfg()
		wrapped.saveErr = nil
		if step.failSave {
			wrapped.saveErr = errors.New("test Tribute configuration write failed")
		}
		a.handleCallback(ctx, cb(admin, step.callback))
		if step.input != "" {
			a.handleMessage(ctx, privText(admin, step.input))
		}
		if after := a.tributeCfg(); step.status == failed && !reflect.DeepEqual(before, after) {
			t.Fatalf("%s changed runtime configuration on failure", step.key)
		}
	}

	got, n, err := st.ListAdminAudit(ctx, len(steps), 0)
	if err != nil || n != len(steps) || len(got) != len(steps) {
		t.Fatalf("audit: %+v, total=%d, err=%v", got, n, err)
	}
	for i, entry := range got {
		want := steps[len(steps)-1-i]
		if entry.ActorID != strconv.FormatInt(admin, 10) || entry.Source != "telegram" ||
			entry.Action != want.key || entry.Status != want.status || entry.Target != "" {
			t.Errorf("audit %d: %+v, want %s/%d with empty target", i, entry, want.key, want.status)
		}
	}
	saved, exists, err := st.LoadConfig(ctx)
	if err != nil || !exists {
		t.Fatalf("load configuration: exists=%t, err=%v", exists, err)
	}
	c := saved.Tribute
	old := c.LinkBySub(7)
	if !reflect.DeepEqual(c, a.tributeCfg()) || !c.Enabled || c.PayURL != trbVipURL ||
		c.LinkFor(model.PlanCodeBase) != nil || old == nil || !old.Old || c.LinkBySub(99) != nil {
		t.Fatal("unexpected stored Tribute settings or links")
	}
}
