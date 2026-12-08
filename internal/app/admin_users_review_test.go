package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// addonPanel — панель с основной учёткой tg_555 и её доп-подпиской.
// failAddon включает отказ панели на запись доп-подписки; mainGone — основная
// учётка уже удалена; mainStatus — статус основной учётки.
type addonPanel struct {
	mu         sync.Mutex
	calls      []string
	failAddon  bool
	mainGone   bool
	mainStatus string
	addonGone  bool
}

func (p *addonPanel) log() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := strings.Join(p.calls, " ")
	p.calls = nil
	return out
}

func (p *addonPanel) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		switch {
		case strings.Contains(r.URL.Path, "/by-telegram-id/"):
			if p.mainGone {
				_, _ = w.Write([]byte(`{"response":[]}`))
				return
			}
			status := p.mainStatus
			if status == "" {
				status = "ACTIVE"
			}
			_, _ = w.Write([]byte(`{"response":[{"uuid":"u-a","tag":"CHILLBOT","username":"tg_555","telegramId":555,"status":"` + status + `",` +
				`"subscriptionUrl":"https://sub.example.com/x","expireAt":"2030-01-01T00:00:00.000Z"}]}`))
		case strings.HasSuffix(r.URL.Path, "/by-username/tg_555_addsub"):
			if p.addonGone {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"response":{"uuid":"u-b","username":"tg_555_addsub","tag":"CHILLBOT_ADD","status":"DISABLED",` +
				`"subscriptionUrl":"https://sub.example.com/b","expireAt":"2030-01-01T00:00:00.000Z"}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/users/"):
			ref := strings.TrimPrefix(r.URL.Path, "/api/users/")
			if ref == "u-b" && p.failAddon {
				p.calls = append(p.calls, "DELETE "+ref+"=fail")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			p.calls = append(p.calls, "DELETE "+ref)
			if ref == "u-b" {
				p.addonGone = true
			} else {
				p.mainGone = true
			}
			_, _ = w.Write([]byte(`{"response":{"isDeleted":true}}`))
		case r.URL.Path == "/api/users" && r.Method == http.MethodPatch:
			raw, _ := io.ReadAll(r.Body)
			var b struct{ UUID, Status string }
			_ = json.Unmarshal(raw, &b)
			if b.UUID == "u-b" && p.failAddon {
				p.calls = append(p.calls, "PATCH "+b.UUID+"=fail")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			p.calls = append(p.calls, "PATCH "+b.UUID+"="+b.Status)
			_, _ = w.Write([]byte(`{"response":{"uuid":"` + b.UUID + `"}}`))
		case r.URL.Path == "/api/users" && r.Method == http.MethodPost:
			p.calls = append(p.calls, "POST")
			_, _ = w.Write([]byte(`{"response":{"uuid":"u-new"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Сбой удаления доп-подписки: основная учётка и данные бота не трогаются,
// ответ говорит, что доп-подписка жива, и повтор доводит удаление.
func TestDeleteUserKeepsEverythingWhenAddonDeleteFails(t *testing.T) {
	const uid int64 = 555
	fp := &addonPanel{failAddon: true}
	srv := fp.serve(t)
	a, _, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	a.botCfg.AddSub = model.AddSubConfig{Enabled: true}
	ctx := context.Background()
	_ = st.UpsertUser(ctx, uid)

	res, err := a.AdminWebDeleteUser(ctx, uid, true)
	if err == nil {
		t.Fatal("сбой удаления доп-подписки не дошёл до ответа")
	}
	if res.AddonDeleted || res.SubscriptionDeleted || res.UserDeleted {
		t.Fatalf("результат приписывает несделанное: %+v", res)
	}
	if got := fp.log(); got != "DELETE u-b=fail" {
		t.Fatalf("после сбоя доп-подписки основная учётка тронута: %q", got)
	}
	if u, _ := st.GetUser(ctx, uid); u == nil {
		t.Fatal("пользователь удалён из бота при живой доп-подписке — повторить больше неоткуда")
	}

	fp.mu.Lock()
	fp.failAddon = false
	fp.mu.Unlock()
	res, err = a.AdminWebDeleteUser(ctx, uid, true)
	if err != nil || !res.AddonDeleted || !res.SubscriptionDeleted || !res.UserDeleted {
		t.Fatalf("повтор не довёл удаление: %+v, %v", res, err)
	}
	if got := fp.log(); got != "DELETE u-b DELETE u-a" {
		t.Fatalf("повтор в панели: %q", got)
	}
}

// Сбой блокировки доп-подписки делает исход частичным, а не успешным.
func TestBlockReportsAddonFailure(t *testing.T) {
	const uid int64 = 555
	fp := &addonPanel{failAddon: true}
	srv := fp.serve(t)
	a, _, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	a.botCfg.AddSub = model.AddSubConfig{Enabled: true}
	ctx := context.Background()
	_ = st.UpsertUser(ctx, uid)

	res, err := a.AdminWebSetUserAccess(ctx, uid, "sub", true)
	if err == nil || !res.AddonError || !res.SubscriptionApplied {
		t.Fatalf("сбой доп-подписки не виден в ответе: %+v, %v", res, err)
	}
	fp.mu.Lock()
	fp.failAddon = false
	fp.mu.Unlock()
	fp.log()
	res, err = a.AdminWebSetUserAccess(ctx, uid, "sub", true)
	if err != nil || res.AddonError {
		t.Fatalf("повтор блокировки: %+v, %v", res, err)
	}
	if got := fp.log(); got != "PATCH u-a=DISABLED PATCH u-b=DISABLED" {
		t.Fatalf("повтор в панели: %q", got)
	}
}

// Обход «Синхронизации» читает основную учётку заново: удалённой он
// доп-подписку не создаёт, заблокированной — не включает.
func TestAddSubBackfillUsesFreshMainAccount(t *testing.T) {
	const uid int64 = 555
	for _, tc := range []struct {
		name   string
		change func(p *addonPanel)
		want   string
	}{
		{"удалена", func(p *addonPanel) { p.mainGone, p.addonGone = true, true }, ""},
		{"заблокирована", func(p *addonPanel) { p.mainStatus = "DISABLED" }, "PATCH u-b=DISABLED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fp := &addonPanel{}
			srv := fp.serve(t)
			a, _, st := bkTestApp(t)
			a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
			a.botCfg.AddSub = model.AddSubConfig{Enabled: true}
			ctx := context.Background()
			_ = st.UpsertUser(ctx, uid)
			// Учётка из списка, прочитанного до удаления или блокировки.
			listed, err := a.panel.FindByTelegramID(ctx, uid)
			if err != nil || listed == nil {
				t.Fatalf("учётка: %v", err)
			}
			fp.mu.Lock()
			tc.change(fp)
			fp.mu.Unlock()
			fp.log()
			_, _, opt := a.addSubOptions(false)
			var stats addSubStats
			a.addSubBackfillUser(ctx, a.panel, opt, *listed, &stats)
			if got := fp.log(); got != tc.want {
				t.Fatalf("обход по старому снимку: %q, ждали %q", got, tc.want)
			}
		})
	}
}
