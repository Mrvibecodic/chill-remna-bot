package model

import "testing"

func TestSecretHint(t *testing.T) {
	for v, want := range map[string]string{
		"":                               "",
		"short-secret":                   "",
		"1234567890123456789":            "",
		"12345678901234567890":           "7890",
		"  abcdefghijklmnopqrstuvwxyz  ": "wxyz",
		"ключ-из-двадцати-букв-ЁЖЗИ": "ЁЖЗИ",
	} {
		if got := SecretHint(v); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}
