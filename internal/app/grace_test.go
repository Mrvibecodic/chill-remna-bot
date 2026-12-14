package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// gracePanel — одна учётка панели со сквадами, лимитами и статусом.
type gracePanel struct {
	mu       sync.Mutex
	expire   string
	status   string
	squads   []string
	ext      string
	limit    int64
	strategy string
	hwid     *int
	resets   int
	patches  []map[string]any
}

func newGracePanel(t *testing.T) (*gracePanel, *httptest.Server) {
	t.Helper()
	three := 3
	p := &gracePanel{status: "EXPIRED", squads: []string{"main-sq"}, limit: 100 * gib, strategy: "MONTH", hwid: &three}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p.mu.Lock()
		defer p.mu.Unlock()
		user := func() map[string]any {
			sq := []map[string]any{}
			for _, s := range p.squads {
				sq = append(sq, map[string]any{"uuid": s})
			}
			var ext any
			if p.ext != "" {
				ext = p.ext
			}
			return map[string]any{
				"uuid": "u1", "tag": "CHILLBOT", "username": "tg_555", "telegramId": 555, "status": p.status,
				"expireAt": p.expire, "trafficLimitBytes": p.limit, "trafficLimitStrategy": p.strategy,
				"hwidDeviceLimit": p.hwid, "activeInternalSquads": sq, "externalSquadUuid": ext,
				"subscriptionUrl": "https://sub.example.com/x",
			}
		}
		switch {
		case strings.Contains(r.URL.Path, "/by-telegram-id/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"response": []any{user()}})
		case strings.Contains(r.URL.Path, "reset-traffic"):
			p.resets++
			_, _ = w.Write([]byte(`{"response":{}}`))
		case r.URL.Path == "/api/internal-squads":
			_, _ = w.Write([]byte(`{"response":{"total":2,"internalSquads":[{"uuid":"main-sq","name":"Main"},{"uuid":"grace-sq","name":"Grace"}]}}`))
		case r.URL.Path == "/api/external-squads":
			_, _ = w.Write([]byte(`{"response":{"total":0,"externalSquads":[]}}`))
		case r.URL.Path == "/api/users" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			p.patches = append(p.patches, body)
			if v, ok := body["expireAt"].(string); ok {
				p.expire = v
				if t, err := time.Parse(time.RFC3339, v); err == nil && t.After(time.Now()) {
					p.status = "ACTIVE"
				}
			}
			if v, ok := body["status"].(string); ok {
				p.status = v
			}
			if v, ok := body["trafficLimitBytes"].(float64); ok {
				p.limit = int64(v)
			}
			if v, ok := body["trafficLimitStrategy"].(string); ok {
				p.strategy = v
			}
			if v, ok := body["activeInternalSquads"].([]any); ok {
				p.squads = nil
				for _, s := range v {
					p.squads = append(p.squads, s.(string))
				}
			}
			if v, ok := body["hwidDeviceLimit"]; ok {
				if f, ok := v.(float64); ok {
					n := int(f)
					p.hwid = &n
				} else {
					p.hwid = nil
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": user()})
		default:
			_, _ = w.Write([]byte(`{"response":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return p, srv
}

// graceView — состояние учётки на момент проверки.
type graceView struct {
	expire, status, strategy string
	squads                   []string
	limit                    int64
	hwid                     *int
	resets                   int
}

func (p *gracePanel) snapshot() graceView {
	p.mu.Lock()
	defer p.mu.Unlock()
	return graceView{expire: p.expire, status: p.status, squads: append([]string(nil), p.squads...), limit: p.limit, strategy: p.strategy, hwid: p.hwid, resets: p.resets}
}

const graceUID = int64(555)

func graceApp(t *testing.T) (*App, *fakeStore, *gracePanel) {
	t.Helper()
	p, srv := newGracePanel(t)
	a, fs := snapApp(t, srv.URL)
	a.botCfg.Grace = model.GraceConfig{Enabled: true, Days: 7, TrafficGB: 5, Strategy: "NO_RESET", DeviceLimit: 1,
		InternalSquad: "grace-sq", ResetTrafficExit: true, Init: true}
	ctx := context.Background()
	paidEnd := time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Format(time.RFC3339)
	p.expire = paidEnd
	_ = fs.UpsertUser(ctx, graceUID)
	_ = fs.SetSubExpiry(ctx, graceUID, paidEnd, "paid")
	return a, fs, p
}

func TestGrace_StartAndReturnByTerm(t *testing.T) {
	a, fs, p := graceApp(t)
	ctx := context.Background()

	started, inGrace := a.graceTryStart(ctx, graceUID)
	if !started || !inGrace {
		t.Fatalf("грейс не начался: %v %v", started, inGrace)
	}
	s := p.snapshot()
	until, _ := time.Parse(time.RFC3339, s.expire)
	if d := time.Until(until); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute {
		t.Fatalf("срок грейса %s", s.expire)
	}
	if s.status != "ACTIVE" || len(s.squads) != 1 || s.squads[0] != "grace-sq" || s.limit != 5*gib || s.strategy != "NO_RESET" || s.hwid == nil || *s.hwid != 1 || s.resets != 1 {
		t.Fatalf("условия грейса: %+v", s)
	}
	// Повторное событие истечения грейс не начинает заново.
	if started, inGrace := a.graceTryStart(ctx, graceUID); started || !inGrace {
		t.Fatalf("повтор: %v %v", started, inGrace)
	}

	// Грейс истёк: параметры возвращаются, строка остаётся завершённой.
	g, _ := fs.GetGrace(ctx, graceUID)
	past := time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Format(time.RFC3339)
	g.GraceUntil = past
	_ = fs.SaveGrace(ctx, g)
	p.mu.Lock()
	p.expire, p.status = past, "EXPIRED"
	p.mu.Unlock()
	a.graceCheck(ctx, graceUID)
	s = p.snapshot()
	if len(s.squads) != 1 || s.squads[0] != "main-sq" || s.limit != 100*gib || s.strategy != "MONTH" || s.hwid == nil || *s.hwid != 3 || s.resets != 2 {
		t.Fatalf("возврат параметров: %+v", s)
	}
	if g, _ := fs.GetGrace(ctx, graceUID); g == nil || g.Active() {
		t.Fatalf("строка грейса после конца: %+v", g)
	}
	// Истечение самого грейса нового грейса не даёт.
	if started, inGrace := a.graceTryStart(ctx, graceUID); started || inGrace {
		t.Fatalf("после конца грейса: %v %v", started, inGrace)
	}
}

func TestGrace_PurchaseCountsFromToday(t *testing.T) {
	a, fs, p := graceApp(t)
	ctx := context.Background()
	if started, _ := a.graceTryStart(ctx, graceUID); !started {
		t.Fatal("грейс не начался")
	}
	snap := &model.PlanSnapshot{Code: "base", Months: 1, TrafficGB: 50, Strategy: "MONTH"}
	if _, _, _, err := a.finalizePurchaseCore(ctx, graceUID, 1, model.PayMethodBalance, "150 ₽", "", snap, true); err != nil {
		t.Fatal(err)
	}
	s := p.snapshot()
	exp, _ := time.Parse(time.RFC3339, s.expire)
	want := time.Now().UTC().AddDate(0, 1, 0)
	if d := exp.Sub(want); d < -time.Minute || d > time.Minute {
		t.Fatalf("срок после покупки в грейсе %s, ждали около %s", s.expire, want.Format(time.RFC3339))
	}
	// Тариф без сквадов и лимита устройств: их возвращает грейс; трафик и
	// сброс — тарифа.
	if len(s.squads) != 1 || s.squads[0] != "main-sq" || s.hwid == nil || *s.hwid != 3 || s.limit != 50*gib || s.strategy != "MONTH" {
		t.Fatalf("параметры после покупки: %+v", s)
	}
	if g, _ := fs.GetGrace(ctx, graceUID); g != nil {
		t.Fatalf("грейс не снят покупкой: %+v", g)
	}
}

func TestGrace_ManualPanelChangeKept(t *testing.T) {
	a, fs, p := graceApp(t)
	ctx := context.Background()
	if started, _ := a.graceTryStart(ctx, graceUID); !started {
		t.Fatal("грейс не начался")
	}
	// Админ руками продлил срок и поднял трафик в панели.
	manual := time.Now().UTC().AddDate(0, 0, 20).Truncate(time.Second).Format(time.RFC3339)
	p.mu.Lock()
	p.expire, p.limit = manual, 30*gib
	p.mu.Unlock()
	a.graceCheck(ctx, graceUID)
	s := p.snapshot()
	if s.expire != manual || s.limit != 30*gib || len(s.squads) != 1 || s.squads[0] != "main-sq" || s.strategy != "MONTH" {
		t.Fatalf("после ручной правки: %+v", s)
	}
	if g, _ := fs.GetGrace(ctx, graceUID); g != nil {
		t.Fatalf("грейс не снят ручной правкой: %+v", g)
	}
}

func TestGrace_OffTrialTrafficNotStarted(t *testing.T) {
	a, fs, _ := graceApp(t)
	ctx := context.Background()
	a.botCfg.Grace.Enabled = false
	if started, inGrace := a.graceTryStart(ctx, graceUID); started || inGrace {
		t.Fatal("грейс начался выключенным")
	}
	a.botCfg.Grace.Enabled = true
	_ = fs.SetSubExpiry(ctx, graceUID, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), "trial")
	if started, _ := a.graceTryStart(ctx, graceUID); started {
		t.Fatal("грейс начался после триала")
	}
	_ = fs.SetSubExpiry(ctx, graceUID, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), "paid")
	_ = fs.SetUserSnapshot(ctx, graceUID, &model.PlanSnapshot{Code: "trf", Kind: model.PlanKindTraffic})
	if started, _ := a.graceTryStart(ctx, graceUID); started {
		t.Fatal("грейс начался у трафик-тарифа")
	}
}

func TestGraceRestorePatch_GrantFieldsSkipped(t *testing.T) {
	three, one := 3, 1
	g := &model.GraceState{
		Orig:    model.GraceParams{Squads: []string{"a"}, SquadsSet: true, Traffic: 10, Strategy: "MONTH", HWID: &three, HWIDSet: true},
		Applied: model.GraceParams{Squads: []string{"g"}, SquadsSet: true, Traffic: 1, Strategy: "NO_RESET", HWID: &one, HWIDSet: true},
	}
	pu := &remnawave.PanelUser{InternalSquads: []string{"g"}, InternalSquadsKnown: true, TrafficLimit: 1, Strategy: "NO_RESET", DeviceLimitRaw: &one}
	patch := graceRestorePatch(g, pu, graceGrantSet{traffic: true, strategy: true})
	if len(patch) != 2 || patch["activeInternalSquads"] == nil || patch["hwidDeviceLimit"] == nil {
		t.Fatalf("правка: %v", patch)
	}
	// К скваду грейса добавили свой — остаётся только свой.
	pu.InternalSquads = []string{"g", "x"}
	patch = graceRestorePatch(g, pu, graceGrantSet{})
	if got, _ := patch["activeInternalSquads"].([]string); len(got) != 1 || got[0] != "x" {
		t.Fatalf("сквады: %v", patch["activeInternalSquads"])
	}
}
