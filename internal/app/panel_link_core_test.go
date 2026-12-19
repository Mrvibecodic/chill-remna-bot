package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func TestResolvePanelNumericAccount(t *testing.T) {
	const uuid = "c63f572b-4511-4f01-82d5-850e1e5f03b2"
	const legacyUser = `{"response":{"uuid":"` + uuid + `","id":456,"username":"123"}}`
	const namedUser = `{"response":{"id":456,"username":"123"}}`
	const addressedUser = `{"response":{"id":123,"username":"client"}}`
	const sameUser = `{"response":{"id":123,"username":"123"}}`
	const notFound = `{"message":"User not found","errorCode":"A063"}`
	tests := []struct {
		name, byName, byID, wantRef string
		idStatus                    int
		ambiguous                   bool
	}{
		{name: "legacy numeric username", byName: legacyUser, idStatus: http.StatusBadRequest, wantRef: uuid},
		{name: "v3 numeric ID", byID: addressedUser, wantRef: "123"},
		{name: "v3 numeric username", byName: namedUser, wantRef: "456"},
		{name: "v3 different matches", byName: namedUser, byID: addressedUser, ambiguous: true},
		{name: "v3 same match", byName: sameUser, byID: sameUser, wantRef: "123"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/users/by-username/123":
					if tc.byName != "" {
						_, _ = fmt.Fprint(w, tc.byName)
						return
					}
				case "/api/users/123":
					if tc.idStatus != 0 {
						http.Error(w, "expected UUID", tc.idStatus)
						return
					}
					if tc.byID != "" {
						_, _ = fmt.Fprint(w, tc.byID)
						return
					}
				default:
					t.Errorf("unexpected panel request: %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = fmt.Fprint(w, notFound)
			}))
			t.Cleanup(server.Close)
			client := remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: server.URL, APIToken: "test"})
			user, err := resolvePanelAccount(context.Background(), client, "123")
			if tc.ambiguous {
				var ambiguity *panelInputAmbiguous
				if user != nil || !errors.As(err, &ambiguity) || ambiguity.byID != "client" || ambiguity.byName != "123" {
					t.Fatalf("resolvePanelAccount = %+v, %v, want ambiguity", user, err)
				}
				return
			}
			if err != nil || user == nil || user.Ref.Key() != tc.wantRef {
				t.Fatalf("resolvePanelAccount = %+v, %v, want %s", user, err, tc.wantRef)
			}
		})
	}
}
