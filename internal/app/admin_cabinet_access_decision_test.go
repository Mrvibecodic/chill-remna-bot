package app

import (
	"context"
	"errors"
	"testing"

	"remnabot/internal/model"
)

// Решение из кабинета применяется только к заявке, которую видел
// администратор; решённую в боте заявку старая карточка не перезаписывает.
func TestAdminWebDecideAccessRequestStaleCard(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	const uid int64 = 5150
	if err := st.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if err := a.recordAccessRequest(ctx, model.AdminAccessRequestCabinet, uid); err != nil {
		t.Fatal(err)
	}
	items, _, err := a.AdminWebAccessRequests(ctx, model.AdminAccessRequestCabinet, 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("queue: %+v %v", items, err)
	}
	shown := items[0].RequestedAt
	// Решение в боте после показа карточки.
	if err := a.AdminWebSetCabinetApproval(ctx, uid, true); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebDecideAccessRequest(ctx, model.AdminAccessRequestCabinet, uid, shown, false); !errors.Is(err, model.ErrAccessRequestDecided) {
		t.Fatalf("stale rejection: %v", err)
	}
	if u, err := st.GetUser(ctx, uid); err != nil || !u.WebApproved || u.WebDenied {
		t.Fatalf("approval overwritten: %+v %v", u, err)
	}
	if err := a.recordAccessRequest(ctx, model.AdminAccessRequestP2P, uid); err != nil {
		t.Fatal(err)
	}
	items, _, _ = a.AdminWebAccessRequests(ctx, model.AdminAccessRequestP2P, 0)
	if len(items) != 1 {
		t.Fatalf("p2p queue: %+v", items)
	}
	if err := a.AdminWebDecideAccessRequest(ctx, model.AdminAccessRequestP2P, uid, items[0].RequestedAt, true); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.GetUser(ctx, uid); !u.P2PApproved {
		t.Fatal("p2p approval not saved")
	}
}
