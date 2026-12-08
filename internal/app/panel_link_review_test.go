package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// linkPanel — панель со свободной учёткой u-free и доп-подпиской u-add.
// Чтение u-free отвечает с задержкой hold: две привязки успевают прочитать
// её до записи друг друга.
type linkPanel struct {
	mu      sync.Mutex
	tg      int64
	patches int
	hold    chan struct{}
}

func (p *linkPanel) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/users/u-free":
			if p.hold != nil {
				<-p.hold
			}
			p.mu.Lock()
			tg := p.tg
			p.mu.Unlock()
			_, _ = w.Write([]byte(`{"response":{"uuid":"u-free","username":"client","status":"ACTIVE","telegramId":` +
				strconv.FormatInt(tg, 10) + `,"expireAt":"2030-01-01T00:00:00Z"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/users/u-add":
			_, _ = w.Write([]byte(`{"response":{"uuid":"u-add","username":"tg_9_addsub","tag":"CHILLBOT_ADD","status":"ACTIVE",` +
				`"expireAt":"2030-01-01T00:00:00Z"}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/users":
			raw, _ := io.ReadAll(r.Body)
			var b struct {
				UUID       string
				TelegramID int64 `json:"telegramId"`
			}
			_ = json.Unmarshal(raw, &b)
			p.mu.Lock()
			p.patches++
			if b.UUID == "u-free" {
				p.tg = b.TelegramID
			}
			p.mu.Unlock()
			_, _ = w.Write([]byte(`{"response":{"uuid":"` + b.UUID + `"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"User not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Доп-подписку нельзя привязать основной учёткой ни в вебе, ни в боте.
func TestPanelLinkRejectsAddon(t *testing.T) {
	fp := &linkPanel{}
	srv := fp.serve(t)
	a, _, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	ctx := context.Background()
	_ = st.UpsertUser(ctx, 555)
	addon, err := a.panel.FindByRef(ctx, "u-add")
	if err != nil || addon == nil {
		t.Fatalf("учётка: %v", err)
	}
	if err := a.linkPanelCore(ctx, a.panel, 555, addon); !errors.Is(err, errPanelLinkAddon) {
		t.Fatalf("доп-подписка привязана основной: %v", err)
	}
	if fp.patches != 0 {
		t.Fatal("в панель ушла запись")
	}
}

// Две параллельные привязки одной свободной учётки: успех только у одной.
func TestPanelLinkParallelOneWins(t *testing.T) {
	fp := &linkPanel{}
	srv := fp.serve(t)
	a, _, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	ctx := context.Background()
	_ = st.UpsertUser(ctx, 555)
	_ = st.UpsertUser(ctx, 556)
	free, err := a.panel.FindByRef(ctx, "u-free")
	if err != nil || free == nil {
		t.Fatalf("учётка: %v", err)
	}
	fp.hold = make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, uid := range []int64{555, 556} {
		wg.Add(1)
		go func(i int, uid int64) {
			defer wg.Done()
			cp := *free
			errs[i] = a.linkPanelCore(ctx, a.panel, uid, &cp)
		}(i, uid)
	}
	close(fp.hold)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !strings.Contains(err.Error(), "owner differs") {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	}
	if ok != 1 || fp.patches != 1 {
		t.Fatalf("успешных привязок %d, записей в панель %d — ждали по одной", ok, fp.patches)
	}
}
