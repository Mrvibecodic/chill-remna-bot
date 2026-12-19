package app

import (
	"context"
	"os"
	"testing"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func TestAdminBroadcastPreviewUsesPanelAudience(t *testing.T) {
	a, _ := bcastSegApp(t, false)
	preview, err := a.AdminWebBroadcastPreview(i18n.WithLanguage(context.Background(), "en"), model.AdminBroadcastDraft{Text: "test message", Segments: []string{bcastSegNone}}, "session-a")
	if err != nil || preview.Count != 3 || preview.Audience != i18n.T("en", "bcast.seg_none") {
		t.Fatalf("preview: %+v, err=%v", preview, err)
	}
	if a.adminBroadcasts[preview.Nonce].audience != hashBroadcastAudience([]int64{305, 307, 309}) {
		t.Fatal("preview used the stale local audience")
	}
}

func TestAdminBroadcastRejectsAnotherSessionAndChangedAudience(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	const first, replacement = 1000000042, 1000000043
	if err := st.UpsertUser(ctx, first); err != nil {
		t.Fatal(err)
	}
	preview, err := a.AdminWebBroadcastPreview(ctx, model.AdminBroadcastDraft{Text: "msg {id}"}, "session-a")
	if err != nil || preview.Count != 1 {
		t.Fatalf("preview: %+v, err=%v", preview, err)
	}
	if err := a.AdminWebBroadcastStart(ctx, preview.Nonce, "session-b"); err == nil {
		t.Fatal("another session consumed the preview")
	}
	if err := st.SetBlocked(ctx, first, true); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUser(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebBroadcastStart(ctx, preview.Nonce, "session-a"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !a.bcastRunning.Load() })
	result := a.AdminWebBroadcastStatus()
	if !result.Finished || result.Stage != "audience_changed" || len(bcastSent(messenger)) != 0 {
		t.Fatalf("changed audience was sent: %+v", result)
	}
	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 1 || len(items) != 1 || items[0].Action != "bc:result" ||
		items[0].Source != "web" || items[0].Status != telegramAuditFailed || items[0].Target != "" {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
}

func TestTelegramBroadcastAuditsAcceptedAndCheckpointFailure(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	if err := st.UpsertUser(ctx, 1000000042); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(a.bcastPath(bcastPosFile), 0o700); err != nil {
		t.Fatal(err)
	}
	a.getUI(a.cfg.AdminID).broadcastText = "msg {id}"
	a.handleCallback(ctx, cb(a.cfg.AdminID, "bc:send"))
	waitFor(t, func() bool { return !a.bcastRunning.Load() })
	if got := a.AdminWebBroadcastStatus(); got.Stage != "checkpoint_failed" || len(bcastSent(messenger)) != 0 {
		t.Fatalf("checkpoint failure allowed delivery: %+v", got)
	}
	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
	want := map[string]int{"bc:send": telegramAuditAccepted, "bc:result": telegramAuditFailed}
	for _, item := range items {
		if status, found := want[item.Action]; !found || item.Source != "telegram" || item.Status != status || item.Target != "" {
			t.Fatalf("unexpected audit item: %+v", item)
		}
		delete(want, item.Action)
	}
}
