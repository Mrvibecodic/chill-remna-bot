package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func TestAdminWebUserSquadsRejectsStaleAndUnknown(t *testing.T) {
	a, _, st := newTestApp(t)
	a.store = st
	ctx := context.Background()
	const uid int64 = 42
	_ = st.UpsertUser(ctx, uid)
	var writes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/internal-squads":
			_, _ = w.Write([]byte(`{"response":{"total":1,"internalSquads":[{"uuid":"s1","name":"One"}]}}`))
		case r.Method == "GET" && r.URL.Path == "/api/external-squads":
			_, _ = w.Write([]byte(`{"response":{"total":0,"externalSquads":[]}}`))
		case r.Method == "GET":
			_, _ = w.Write([]byte(`{"response":[{"uuid":"u-1","telegramId":42,"activeInternalSquads":[{"uuid":"s1","name":"One"}]}]}`))
		case r.Method == "PATCH":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			attempt := writes.Add(1)
			if _, ok := body["externalSquadUuid"]; ok {
				t.Error("external squad modified")
			}
			if attempt == 1 {
				_, _ = w.Write([]byte(`{"response":{"uuid":"u-1","activeInternalSquads":[{"uuid":"s1"}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"response":{"uuid":"u-1","activeInternalSquads":[]}}`))
		default:
			http.Error(w, "bad request", 400)
		}
	}))
	defer s.Close()
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: s.URL, APIToken: "test"})
	p, err := a.AdminWebUserSquads(ctx, uid)
	if err != nil || len(p.Selected) != 1 || p.Selected[0] != "s1" {
		t.Fatalf("preview: %+v %v", p, err)
	}
	if err = a.AdminWebSetUserSquads(ctx, uid, p.Ref, []string{}, []string{}); err == nil {
		t.Fatal("stale accepted")
	}
	if err = a.AdminWebSetUserSquads(ctx, uid, p.Ref, p.Selected, []string{"unknown"}); err == nil {
		t.Fatal("unknown squad accepted")
	}
	if writes.Load() != 0 {
		t.Fatal("invalid request wrote to panel")
	}
	if err = a.AdminWebSetUserSquads(ctx, uid, p.Ref, p.Selected, []string{}); err == nil {
		t.Fatal("panel returned success without updating the squads")
	}
	if err = a.AdminWebSetUserSquads(ctx, uid, p.Ref, p.Selected, []string{}); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 2 {
		t.Fatalf("writes=%d", writes.Load())
	}
}

func TestAdminWebUserExternalSquadRequiresKnownValue(t *testing.T) {
	a, st, _, panel, _ := emailLinkApp(t, true)
	ctx := context.Background()
	const uid int64 = 1000000002
	if err := st.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	panel.add(5, map[string]any{"username": "ivan", "telegramId": float64(uid)})
	if err := a.AdminWebSetUserExternalSquad(ctx, uid, "5", "ext-1", ""); err == nil {
		t.Fatal("missing external squad treated as known")
	}
	panel.add(5, map[string]any{"username": "ivan", "telegramId": float64(uid), "externalSquadUuid": "ext-1"})
	if err := a.AdminWebSetUserExternalSquad(ctx, uid, "5", "ext-2", ""); err == nil || panel.patchCount() != 0 {
		t.Fatal("stale external squad changed")
	}
	if err := a.AdminWebSetUserExternalSquad(ctx, uid, "5", "ext-1", ""); err != nil {
		t.Fatal(err)
	}
	if panel.field(5, "externalSquadUuid") != nil || panel.patchCount() != 1 {
		t.Fatal("external squad not cleared")
	}
}
