package app

import (
	"context"
	"errors"
	"testing"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

type gatewayAuditStore struct {
	storage.Storage
	saveErr     error
	savePlanErr error
}

func (s *gatewayAuditStore) SaveConfig(ctx context.Context, cfg *model.BotConfig) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.Storage.SaveConfig(ctx, cfg)
}

func (s *gatewayAuditStore) SavePlan(ctx context.Context, plan *model.Plan) error {
	if s.savePlanErr != nil {
		return s.savePlanErr
	}
	return s.Storage.SavePlan(ctx, plan)
}

func TestTelegramGatewayAuditRecordsSaveAndRejection(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	wrapped := &gatewayAuditStore{Storage: st}
	a.store = wrapped

	a.handleCallback(ctx, cb(admin, "cb:toggle"))
	wrapped.saveErr = errors.New("test gateway configuration write failed")
	a.handleCallback(ctx, cb(admin, "star:toggle"))
	a.handleCallback(ctx, cb(admin, "ym:toggle"))
	wrapped.saveErr = nil
	a.handleCallback(ctx, cb(admin, "hl:lifetime"))
	for _, input := range []string{"1000000000000", "15"} {
		message := msgText(admin, input)
		message.Chat.Type = models.ChatTypePrivate
		a.handleMessage(ctx, message)
	}

	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	want := []struct {
		action string
		status int
	}{
		{"input:hl_lifetime", telegramAuditOK},
		{"input:hl_lifetime", telegramAuditFailed},
		{"ym:toggle", telegramAuditFailed},
		{"star:toggle", telegramAuditFailed},
		{"cb:toggle", telegramAuditOK},
	}
	if err != nil || total != len(want) || len(items) != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
	for i, entry := range items {
		if entry.Action != want[i].action || entry.Status != want[i].status || entry.Target != "" {
			t.Errorf("entry %d: %+v, want %+v and empty target", i, entry, want[i])
		}
	}
	cfg, ok, err := st.LoadConfig(ctx)
	if err != nil || !ok || !cfg.CryptoBot.Enabled || cfg.Stars.Enabled || cfg.YooMoney.Enabled || cfg.Heleket.Lifetime != 900 {
		t.Fatalf("persistent gateway settings: %+v, %v", cfg, err)
	}
	if !a.cbConfig().Enabled || a.starsConfig().Enabled || a.ymConfig().Enabled || a.hlConfig().Lifetime != 900 {
		t.Fatal("a failed gateway mutation was published or a successful one was lost")
	}
}

func TestTelegramPlanPriceAuditRecordsStoredAndRejectedChanges(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	wrapped := &gatewayAuditStore{Storage: st}
	a.store = wrapped
	for _, step := range []struct {
		field string
		value string
		fail  bool
	}{
		{"baseprice", "110", false},
		{"price", "102", false},
		{"ykprice", "108", true},
		{"starprice", "45", false},
		{"starprice", "invalid", false},
	} {
		wrapped.savePlanErr = nil
		if step.fail {
			wrapped.savePlanErr = errors.New("test plan write failed")
		}
		ui := a.getUI(admin)
		ui.adminInput, ui.priceMonths = step.field, 1
		a.handleMessage(ctx, privText(admin, step.value))
	}
	plan, err := wrapped.GetPlan(ctx, model.PlanCodeBase)
	if err != nil || plan == nil {
		t.Fatalf("plan: %+v, %v", plan, err)
	}
	duration := plan.Duration(1)
	if duration == nil || duration.Base != "110" || duration.P2P != "102" || duration.YooKassa != "" || duration.Stars != 45 {
		t.Fatalf("stored pricing: %+v", duration)
	}
	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	want := []struct {
		action string
		status int
	}{
		{"input:starprice", telegramAuditFailed},
		{"input:starprice", telegramAuditOK},
		{"input:ykprice", telegramAuditFailed},
		{"input:price", telegramAuditOK},
		{"input:baseprice", telegramAuditOK},
	}
	if err != nil || total != len(want) || len(items) != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
	for i, entry := range items {
		if entry.Action != want[i].action || entry.Status != want[i].status || entry.Target != "" {
			t.Errorf("entry %d: %+v, want %+v and empty target", i, entry, want[i])
		}
	}
}
