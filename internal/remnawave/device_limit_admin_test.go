package remnawave

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"remnabot/internal/model"
)

func TestSetDeviceLimitKeepsDefaultAndUnlimitedDistinct(t *testing.T) {
	var patch map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/users" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":{"uuid":"u-1"}}`))
	}))
	defer s.Close()
	c := New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: s.URL, APIToken: "test"})
	ref := UserRef{uuid: "u-1"}
	zero := 0
	for _, tc := range []struct {
		limit *int
		want  any
	}{{nil, nil}, {&zero, float64(0)}} {
		patch = nil
		if err := c.SetDeviceLimit(context.Background(), ref, tc.limit); err != nil {
			t.Fatal(err)
		}
		v, ok := patch["hwidDeviceLimit"]
		if !ok || v != tc.want || len(patch) != 2 {
			t.Fatalf("patch: %#v", patch)
		}
	}
}
