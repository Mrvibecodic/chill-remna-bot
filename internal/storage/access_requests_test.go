package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestAccessRequestsStoreLifecycle(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const uid int64 = -9876543210123456
		if err := st.UpsertUser(ctx, uid); err != nil {
			t.Fatal(err)
		}
		check := func(kind string, count int) {
			t.Helper()
			items, total, err := st.ListAccessRequests(ctx, kind, 20, 0)
			if err != nil || total != count || len(items) != count ||
				(count > 0 && (items[0].UserID != "-9876543210123456" || items[0].RequestedAt == "")) {
				t.Fatalf("%s: %+v total=%d err=%v", kind, items, total, err)
			}
		}
		for _, kind := range []string{model.AdminAccessRequestCabinet, model.AdminAccessRequestP2P} {
			check(kind, 0)
			for i := 0; i < 2; i++ {
				if err := st.RecordAccessRequest(ctx, kind, uid); err != nil {
					t.Fatal(err)
				}
			}
			check(kind, 1)
		}
		if err := st.SetWebDecision(ctx, uid, false); err != nil {
			t.Fatal(err)
		}
		if err := st.RecordAccessRequest(ctx, model.AdminAccessRequestCabinet, uid); err != nil {
			t.Fatal(err)
		}
		check(model.AdminAccessRequestCabinet, 0)
		check(model.AdminAccessRequestP2P, 1)
		if err := st.SetP2PApproved(ctx, uid, false); err != nil {
			t.Fatal(err)
		}
		check(model.AdminAccessRequestP2P, 0)
		if err := st.RecordAccessRequest(ctx, model.AdminAccessRequestP2P, uid); err != nil {
			t.Fatal(err)
		}
		check(model.AdminAccessRequestP2P, 1)
	})
}

func TestDecideAccessRequestOnlyPending(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const uid int64 = 4242
		if err := st.UpsertUser(ctx, uid); err != nil {
			t.Fatal(err)
		}
		requestedAt := func(kind string) string {
			t.Helper()
			items, _, err := st.ListAccessRequests(ctx, kind, 20, 0)
			if err != nil || len(items) != 1 {
				t.Fatalf("%s queue: %+v %v", kind, items, err)
			}
			return items[0].RequestedAt
		}
		for _, kind := range []string{model.AdminAccessRequestCabinet, model.AdminAccessRequestP2P} {
			if err := st.RecordAccessRequest(ctx, kind, uid); err != nil {
				t.Fatal(err)
			}
			at := requestedAt(kind)
			if ok, err := st.DecideAccessRequest(ctx, kind, uid, at+"x", true); err != nil || ok {
				t.Fatalf("%s: decision for another request applied: %v %v", kind, ok, err)
			}
			if ok, err := st.DecideAccessRequest(ctx, kind, uid, at, true); err != nil || !ok {
				t.Fatalf("%s: decision not applied: %v %v", kind, ok, err)
			}
			// Старая карточка с отказом не перезаписывает принятое решение.
			if ok, err := st.DecideAccessRequest(ctx, kind, uid, at, false); err != nil || ok {
				t.Fatalf("%s: stale decision applied: %v %v", kind, ok, err)
			}
		}
		u, err := st.GetUser(ctx, uid)
		if err != nil || u == nil || !u.WebApproved || u.WebDenied || !u.P2PApproved {
			t.Fatalf("user after decisions: %+v %v", u, err)
		}
	})
}
