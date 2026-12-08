package app

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

type inviteWriteFailureStore struct{ storage.Storage }

var errTestInviteWrite = errors.New("invite write failed")

func (inviteWriteFailureStore) CreateInvite(context.Context, *model.Invite) error {
	return errTestInviteWrite
}

func (inviteWriteFailureStore) RevokeInvite(context.Context, string) error {
	return errTestInviteWrite
}

func (inviteWriteFailureStore) DeleteInvite(context.Context, string) error {
	return errTestInviteWrite
}

func TestTelegramInviteAuditRecordsPersistedOutcomes(t *testing.T) {
	a, _, st := bkTestApp(t)
	a.botUser = "testbot"
	ctx := context.Background()
	admin := a.cfg.AdminID

	a.handleCallback(ctx, cb(admin, "acc:new"))
	a.handleMessage(ctx, privText(admin, "-1"))
	a.handleMessage(ctx, privText(admin, "2"))
	a.handleMessage(ctx, privText(admin, "invalid"))
	a.handleMessage(ctx, privText(admin, "3"))
	invites, err := st.ListInvites(ctx)
	if err != nil || len(invites) != 1 || invites[0].MaxUses != 3 || invites[0].ExpiresAt == "" {
		t.Fatalf("created invites = %d, err = %v", len(invites), err)
	}
	code := invites[0].Code

	a.store = inviteWriteFailureStore{st}
	a.handleCallback(ctx, cb(admin, "acc:new"))
	a.handleMessage(ctx, privText(admin, "0"))
	a.handleMessage(ctx, privText(admin, "0"))
	a.handleCallback(ctx, cb(admin, "acc:revoke:"+code))
	a.handleCallback(ctx, cb(admin, "acc:del:"+code))
	invites, err = st.ListInvites(ctx)
	if err != nil || len(invites) != 1 || invites[0].Revoked {
		t.Fatalf("failed writes changed the invites, count = %d, err = %v", len(invites), err)
	}

	a.store = st
	a.handleCallback(ctx, cb(admin, "acc:revoke:"+code))
	inv, err := st.GetInvite(ctx, code)
	if err != nil || inv == nil || !inv.Revoked {
		t.Fatalf("invite was not revoked, err = %v", err)
	}
	a.handleCallback(ctx, cb(admin, "acc:del:"+code))
	inv, err = st.GetInvite(ctx, code)
	if err != nil || inv != nil {
		t.Fatalf("invite was not deleted, err = %v", err)
	}

	want := []struct {
		action string
		status int
	}{
		{"acc:del", telegramAuditOK},
		{"acc:revoke", telegramAuditOK},
		{"acc:del", telegramAuditFailed},
		{"acc:revoke", telegramAuditFailed},
		{"input:inv_uses", telegramAuditFailed},
		{"input:inv_days", telegramAuditAccepted},
		{"input:inv_uses", telegramAuditOK},
		{"input:inv_uses", telegramAuditFailed},
		{"input:inv_days", telegramAuditAccepted},
		{"input:inv_days", telegramAuditFailed},
	}
	items, total, err := st.ListAdminAudit(ctx, len(want), 0)
	if err != nil || total != len(want) || len(items) != len(want) {
		t.Fatalf("audit total = %d, items = %d, err = %v", total, len(items), err)
	}
	for i, expected := range want {
		item := items[i]
		if item.ActorID != strconv.FormatInt(admin, 10) || item.Source != "telegram" || item.Action != expected.action || item.Target != "" || item.Status != expected.status {
			t.Errorf("audit item %d does not match %s / %d", i, expected.action, expected.status)
		}
	}
}
