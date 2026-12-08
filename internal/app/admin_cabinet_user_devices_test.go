package app

import (
	"context"
	"testing"
)

func TestParseDeviceLimitDistinguishesDefault(t *testing.T) {
	for _, tc := range []struct {
		raw              string
		valid, isDefault bool
		value            int
	}{
		{"default", true, true, 0}, {"0", true, false, 0}, {"3", true, false, 3},
		{"-1", false, false, 0}, {"01", false, false, 0}, {"1000001", false, false, 0}, {"", false, false, 0},
	} {
		v, err := parseDeviceLimit(tc.raw)
		if (err == nil) != tc.valid {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if tc.valid && ((v == nil) != tc.isDefault || v != nil && *v != tc.value) {
			t.Fatalf("%q: %v", tc.raw, v)
		}
	}
}

func TestAdminWebUserDeviceLimitChecksCurrentValue(t *testing.T) {
	a, fs, _, panel, _ := emailLinkApp(t, true)
	ctx := context.Background()
	const uid int64 = 1000000002
	_ = fs.UpsertUser(ctx, uid)
	panel.add(5, map[string]any{"username": "ivan", "telegramId": float64(uid), "hwidDeviceLimit": float64(3)})
	ref, current, err := a.AdminWebUserDeviceLimitPreview(ctx, uid)
	if err != nil || current != "3" {
		t.Fatalf("preview: %q %v", current, err)
	}
	if err = a.AdminWebSetUserDeviceLimit(ctx, uid, ref, "2", "0"); err == nil {
		t.Fatal("stale limit accepted")
	}
	if panel.patchCount() != 0 {
		t.Fatal("stale request modified panel")
	}
	if err = a.AdminWebSetUserDeviceLimit(ctx, uid, ref, "3", "0"); err != nil {
		t.Fatal(err)
	}
	if got := panel.field(5, "hwidDeviceLimit"); got != float64(0) {
		t.Fatalf("limit: %v", got)
	}
	if err = a.AdminWebSetUserDeviceLimit(ctx, uid, ref, "0", "default"); err != nil {
		t.Fatal(err)
	}
	if got := panel.field(5, "hwidDeviceLimit"); got != nil {
		t.Fatalf("default: %v", got)
	}
}
