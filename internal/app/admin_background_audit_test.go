package app

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestTelegramBackupAuditsRejectionAcceptanceAndDelivery(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	if err := a.editBackupState(ctx, func(cfg *model.BackupConfig) { cfg.Password = "" }); err != nil {
		t.Fatal(err)
	}
	a.handleCallback(ctx, cb(admin, "bk:now"))
	if err := a.editBackupState(ctx, func(cfg *model.BackupConfig) { cfg.Password = "fixture-backup-password" }); err != nil {
		t.Fatal(err)
	}
	a.handleCallback(ctx, cb(admin, "bk:now"))
	if len(messenger.docs) != 1 {
		t.Fatalf("expected one backup delivered to the test messenger, got %d", len(messenger.docs))
	}
	items, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 3 || len(items) != 3 ||
		items[0].Action != "bk:now" || items[0].Status != telegramAuditAccepted ||
		items[1].Action != "bk:send_result" || items[1].Status != telegramAuditOK ||
		items[2].Action != "bk:now" || items[2].Status != telegramAuditFailed {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, total, err)
	}
	for _, item := range items {
		if item.Source != "telegram" || item.Target != "" {
			t.Fatalf("unexpected audit details: %+v", item)
		}
	}
}
