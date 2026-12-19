package app

import (
	"context"
	"testing"

	"remnabot/internal/remnawave"
)

func TestAdminWebShortenExpiryKeepsAddOnAndLocalStateInSync(t *testing.T) {
	a, st, _, panel, _ := emailLinkApp(t, true)
	ctx := context.Background()
	const uid int64 = 1000000002
	const current = "2031-01-01T00:00:00Z"
	const next = "2030-01-01T00:00:00Z"
	if err := st.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSubExpiry(ctx, uid, current, "trial"); err != nil {
		t.Fatal(err)
	}
	panel.add(2, map[string]any{"username": "primary", "telegramId": float64(uid), "expireAt": current})
	panel.add(3, map[string]any{"username": "primary_addsub", "tag": remnawave.BotTagAdd, "expireAt": current, "status": "DISABLED"})
	preview, err := a.AdminWebUserExpiry(ctx, uid)
	if err != nil || preview.Expiry != current {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := a.AdminWebShortenUserExpiry(ctx, uid, preview.Ref, "2032-01-01T00:00:00Z", next); err == nil || panel.patchCount() != 0 {
		t.Fatal("stale request changed the panel")
	}
	if _, err := a.AdminWebShortenUserExpiry(ctx, uid, preview.Ref, current, "2000-01-01T00:00:00Z"); err == nil || panel.patchCount() != 0 {
		t.Fatal("a past deadline was sent to the panel")
	}
	a.store = unlinkExpiryFailStore{st}
	result, err := a.AdminWebShortenUserExpiry(ctx, uid, preview.Ref, current, next)
	if err != nil || result.LocalSynced || !result.AddSubSynced {
		t.Fatalf("partial result = %+v, %v", result, err)
	}
	if panel.field(2, "expireAt") != next || panel.field(3, "expireAt") != next || panel.field(3, "status") != "DISABLED" {
		t.Fatal("panel subscriptions did not keep their status and new deadline")
	}
	a.store = st
	result, err = a.AdminWebShortenUserExpiry(ctx, uid, preview.Ref, current, next)
	if err != nil || !result.LocalSynced || !result.AddSubSynced || panel.patchCount() != 2 {
		t.Fatalf("retry result = %+v, %v, patches=%d", result, err, panel.patchCount())
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil || u.SubExpireAt != next || u.NotifyKind != "trial" {
		t.Fatalf("local user = %+v, %v", u, err)
	}
}
