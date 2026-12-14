package model

import (
	"strings"
	"testing"
)

func TestNormalizeAdminCabinetPath(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		ok        bool
	}{
		{"panel", "/panel/", true},
		{" /a/b-c_d.e~f/ ", "/a/b-c_d.e~f/", true},
		{"/admin/", "", true},
		{"admin", "", true},
		{"", "", false},
		{"/", "", false},
		{"a//b", "", false},
		{"a/../b", "", false},
		{"панель", "", false},
		{"a b", "", false},
		{"api/x", "", false},
		{"Webhook", "", false},
		{"miniapp", "", false},
		{"brand", "", false},
		{"flags", "", false},
		{"cabinet", "", false},
		{"cabinet/admin", "/cabinet/admin/", true},
		{strings.Repeat("a", 101), "", false},
	} {
		got, ok := NormalizeAdminCabinetPath(tc.raw, "/cabinet/")
		if got != tc.want || ok != tc.ok {
			t.Errorf("%q: got %q %v, want %q %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := NormalizeAdminCabinetPath("x", "/x/y/"); ok {
		t.Error("path containing the cabinet path accepted")
	}
	if got, ok := NormalizeAdminCabinetPath("panel", "/"); !ok || got != "/panel/" {
		t.Errorf("web cabinet at the root: %q %v", got, ok)
	}
	if (AdminCabinetConfig{}).PagePath() != "/admin/" || (AdminCabinetConfig{Path: "/p/"}).PagePath() != "/p/" {
		t.Error("PagePath")
	}
}
