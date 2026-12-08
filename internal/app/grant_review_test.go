package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Подтверждение выдачи, открытое до удаления пользователя, не заводит ему
// учётку в панели заново.
func TestGrantCommitRefusesDeletedUser(t *testing.T) {
	gp, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, fs := grantApp(t, srv.URL)
	ctx := context.Background()
	pre, err := a.AdminWebGrantPreview(ctx, grantUser, "vip", "", 1, 0, "admin-session")
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	if err := fs.DeleteUser(ctx, grantUser); err != nil {
		t.Fatal(err)
	}
	before := gp.patchCount()
	if _, err := a.AdminWebGrantCommit(ctx, grantUser, pre.Nonce, "admin-session"); !errors.Is(err, errGrantUserGone) {
		t.Fatalf("выдача удалённому: %v", err)
	}
	if gp.patchCount() != before {
		t.Fatal("удалённому пользователю записана подписка в панели")
	}
	if u, _ := fs.GetUser(ctx, grantUser); u != nil {
		t.Fatal("удалённый пользователь заведён заново")
	}
}
