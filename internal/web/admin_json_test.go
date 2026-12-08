package web

import "testing"

func TestDecodeAdminJSON(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"enabled":true}`, true}, {`{"enabled":true,"extra":1}`, false},
		{`{"enabled":true} {}`, false}, {`null`, false}, {`[]`, false}, {``, false},
	} {
		var dst struct {
			Enabled bool `json:"enabled"`
		}
		if err := decodeAdminJSON([]byte(tc.body), &dst); (err == nil) != tc.valid {
			t.Errorf("%q: %v", tc.body, err)
		}
	}
}
