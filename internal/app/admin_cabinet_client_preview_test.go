package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func TestAdminClientPreviewUsesClientMenuAndConsent(t *testing.T) {
	a, messenger, st := newTestApp(t)
	a.store = st
	a.botCfg = &model.BotConfig{Installed: true, Language: "ru", Trial: model.TrialConfig{Enabled: true, Days: 3}}
	ctx := context.Background()
	preview, err := a.AdminWebClientPreview(ctx)
	if err != nil || preview.Consent || preview.UserID != "100" || len(preview.Rows) == 0 || preview.PlansButton == nil ||
		!slices.Contains(preview.Rows[0], i18n.T("ru", "btn.trial_user")) {
		t.Fatalf("client preview: %+v %v", preview, err)
	}
	if button := preview.PlansButton; preview.Rows[button.Row][button.Column] != i18n.T("ru", "btn.buy") {
		t.Fatalf("plan navigation does not point to the storefront button: %+v", button)
	}
	a.botCfg.Legal = model.LegalConfig{GateStart: true, Terms: model.LegalDoc{Text: "Условия теста"}}
	preview, err = a.AdminWebClientPreview(ctx)
	if err != nil || !preview.Consent || !strings.Contains(preview.Caption, "Условия теста") || len(preview.Rows) == 0 || preview.PlansButton != nil {
		t.Fatalf("consent preview: %+v %v", preview, err)
	}
	if a.inPreview(a.cfg.AdminID) || len(messenger.texts) != 0 {
		t.Fatal("web preview changed Telegram state")
	}
	if u, _ := st.GetUser(ctx, a.cfg.AdminID); u != nil {
		t.Fatal("preview created a user")
	}
}

func TestAdminClientPreviewPlansReadOnlyVisibilityAndTerms(t *testing.T) {
	a, messenger, st := newTestApp(t)
	a.store = st
	a.botCfg = &model.BotConfig{Installed: true, Language: "en"}
	ctx := context.Background()
	uid := a.cfg.AdminID
	plans := []model.Plan{
		{Code: model.PlanCodeBase},
		{Code: "visible", Name: "Monthly", Description: "Save < 10%", Enabled: true, TrafficGB: 75, DeviceLimit: 2,
			Durations: []model.PlanDuration{{Months: 1, Base: "123"}, {Months: 3}}},
		{Code: "traffic", Name: "Traffic", Enabled: true, Kind: model.PlanKindTraffic, TrafficGB: 60,
			Traffic: &model.PlanTraffic{Price: "234"}},
		{Code: "list", Name: "Private list", Enabled: true, Availability: model.PlanAvailList,
			Durations: []model.PlanDuration{{Months: 1, Base: "345"}}},
		{Code: "link", Name: "Private link", Enabled: true, Availability: model.PlanAvailLink,
			Durations: []model.PlanDuration{{Months: 1, Base: "456"}}},
	}
	for i := range plans {
		if err := st.SavePlan(ctx, &plans[i]); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := a.AdminWebClientPreviewPlans(ctx)
	if err != nil || len(preview.Items) != 2 || preview.Message != "" {
		t.Fatalf("storefront: %+v, %v", preview, err)
	}
	for _, item := range preview.Items {
		switch item.Title {
		case "Monthly":
			if item.Description != "Save < 10%" || !strings.Contains(item.Terms, "75 GB") || len(item.Prices) != 1 || !strings.Contains(item.Prices[0], "123") {
				t.Fatalf("timed offer: %+v", item)
			}
		case "Traffic":
			if !strings.Contains(item.Terms, "no expiry") || len(item.Prices) != 1 || !strings.Contains(item.Prices[0], "234") {
				t.Fatalf("traffic offer: %+v", item)
			}
		default:
			t.Fatalf("unavailable plan leaked into the storefront: %+v", item)
		}
	}
	if u, _ := st.GetUser(ctx, uid); u != nil || a.inPreview(uid) || len(messenger.texts) != 0 {
		t.Fatal("preview created a user, changed Telegram state, or sent a message")
	}
	if err := st.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSnapshot(ctx, uid, &model.PlanSnapshot{Code: "link"}); err != nil {
		t.Fatal(err)
	}
	preview, err = a.AdminWebClientPreviewPlans(ctx)
	if err != nil || len(preview.Items) != 3 || !slices.ContainsFunc(preview.Items, func(item model.AdminClientPreviewPlan) bool { return item.Title == "Private link" }) {
		t.Fatalf("own linked plan: %+v, %v", preview, err)
	}
	a.botCfg.Legal = model.LegalConfig{GateBuy: true, Terms: model.LegalDoc{Text: "Test terms"}}
	preview, err = a.AdminWebClientPreviewPlans(ctx)
	if err != nil || len(preview.Items) != 0 || !strings.Contains(preview.Message, "Test terms") {
		t.Fatalf("buy consent gate: %+v, %v", preview, err)
	}
	a.botCfg.Legal = model.LegalConfig{}
	if err := st.SetSubExpiry(ctx, uid, time.Now().UTC().Add(72*time.Hour).Format(time.RFC3339), "trial"); err != nil {
		t.Fatal(err)
	}
	preview, err = a.AdminWebClientPreviewPlans(ctx)
	if err != nil || len(preview.Items) != 0 || preview.Message == "" || len(messenger.texts) != 0 {
		t.Fatalf("trial buy gate: %+v, %v", preview, err)
	}
}
