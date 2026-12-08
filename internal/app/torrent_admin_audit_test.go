package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

func requireLatestTorrentAudit(t *testing.T, st storage.Storage, total int, action, target string, status int) {
	t.Helper()
	entries, count, err := st.ListAdminAudit(context.Background(), 1, 0)
	if err != nil || count != total || len(entries) != 1 {
		t.Fatalf("audit entries %+v, count %d, err %v", entries, count, err)
	}
	got := entries[0]
	if got.Source != "telegram" || got.Action != action || got.Target != target || got.Status != status {
		t.Fatalf("want Telegram %s/%s status %d; got %+v", action, target, status, got)
	}
}

func TestTelegramTorrentAuditSettingsAndDelivery(t *testing.T) {
	a, msg, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	a.handleCallback(ctx, cb(admin, "torj:tadm"))
	requireLatestTorrentAudit(t, st, 1, "torj:tadm", "", telegramAuditOK)
	a.handleCallback(ctx, cb(admin, "torj:tusr"))
	requireLatestTorrentAudit(t, st, 2, "torj:tusr", "", telegramAuditOK)
	cfg := a.torrentCfg()
	if cfg.NotifyAdmin || cfg.NotifyUser {
		t.Fatalf("notification toggles did not commit: %+v", cfg)
	}

	a.handleCallback(ctx, cb(admin, "torj:strike"))
	a.handleMessage(ctx, privText(admin, "invalid threshold"))
	requireLatestTorrentAudit(t, st, 3, "input:torrent_strike", "", telegramAuditFailed)
	a.handleMessage(ctx, privText(admin, "6"))
	requireLatestTorrentAudit(t, st, 4, "input:torrent_strike", "", telegramAuditOK)

	a.handleCallback(ctx, cb(admin, "torj:edit"))
	a.handleMessage(ctx, privText(admin, "fixture text kept out of audit"))
	requireLatestTorrentAudit(t, st, 5, "input:torrent_unblock_text", "", telegramAuditOK)
	a.handleCallback(ctx, cb(admin, "torj:test"))
	requireLatestTorrentAudit(t, st, 6, "torj:test", "", telegramAuditOK)
	a.handleCallback(ctx, cb(admin, "torj:reset"))
	requireLatestTorrentAudit(t, st, 7, "torj:reset", "", telegramAuditOK)
	if cfg = a.torrentCfg(); cfg.UnblockText != "" || len(cfg.UnblockEntities) != 0 {
		t.Fatal("reset did not clear the unblock message")
	}
	msg.kbFail = true
	a.handleCallback(ctx, cb(admin, "torj:test"))
	requireLatestTorrentAudit(t, st, 8, "torj:test", "", telegramAuditFailed)
	msg.kbFail = false

	a.store = configSaveFailureStore{st}
	a.handleCallback(ctx, cb(admin, "torj:tusr"))
	requireLatestTorrentAudit(t, st, 9, "torj:tusr", "", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "torj:edit"))
	a.handleMessage(ctx, privText(admin, "replacement should not become active"))
	requireLatestTorrentAudit(t, st, 10, "input:torrent_unblock_text", "", telegramAuditFailed)

	a.store = st
	const activeText = "persisted text before failed reset"
	a.handleCallback(ctx, cb(admin, "torj:edit"))
	a.handleMessage(ctx, privText(admin, activeText))
	requireLatestTorrentAudit(t, st, 11, "input:torrent_unblock_text", "", telegramAuditOK)
	a.store = configSaveFailureStore{st}
	a.handleCallback(ctx, cb(admin, "torj:reset"))
	requireLatestTorrentAudit(t, st, 12, "torj:reset", "", telegramAuditFailed)

	cfg = a.torrentCfg()
	if cfg.NotifyAdmin || cfg.NotifyUser || cfg.StrikeLimit != 6 || cfg.UnblockText != activeText {
		t.Fatalf("failed saves changed active configuration: %+v", cfg)
	}
	persisted, ok, err := st.LoadConfig(ctx)
	if err != nil || !ok || persisted.Torrent.NotifyAdmin || persisted.Torrent.NotifyUser ||
		persisted.Torrent.StrikeLimit != 6 || persisted.Torrent.UnblockText != activeText {
		t.Fatalf("unexpected saved torrent configuration (exists %v, err %v)", ok, err)
	}
}

type failedTorrentUnblockQueryStore struct{ storage.Storage }

func (failedTorrentUnblockQueryStore) PendingTorrentUnblocksByIP(context.Context, string) ([]model.TorrentReport, error) {
	return nil, errors.New("fixture query unavailable")
}

func TestTelegramTorrentAuditPanelOutcomes(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	const (
		normal int32 = iota
		reject
		partialIgnore
		alreadyIgnored
		missingPlugin
	)
	var mode atomic.Int32
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if mode.Load() == reject {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case request.Method == http.MethodPost && request.URL.Path == "/api/node-plugins/executor":
			_, _ = io.WriteString(w, "{}")
		case request.Method == http.MethodGet && request.URL.Path == "/api/node-plugins":
			switch mode.Load() {
			case alreadyIgnored:
				_, _ = io.WriteString(w, "{\"response\":{\"nodePlugins\":[{\"uuid\":\"first\",\"pluginConfig\":{\"torrentBlocker\":{\"ignoreLists\":{\"userId\":[73]}}}}]}}")
			case missingPlugin:
				_, _ = io.WriteString(w, "{\"response\":{\"nodePlugins\":[]}}")
			default:
				_, _ = io.WriteString(w, "{\"response\":{\"nodePlugins\":[{\"uuid\":\"first\",\"pluginConfig\":{\"torrentBlocker\":{}}},{\"uuid\":\"second\",\"pluginConfig\":{\"torrentBlocker\":{}}}]}}")
			}
		case request.Method == http.MethodPatch && request.URL.Path == "/api/node-plugins":
			var update struct {
				UUID string `json:"uuid"`
			}
			if err := json.NewDecoder(request.Body).Decode(&update); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if mode.Load() == partialIgnore && update.UUID == "second" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = io.WriteString(w, "{}")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(panel.Close)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: panel.URL, APIToken: "fixture"})

	a.handleCallback(ctx, cb(admin, "torj:unb:203.0.113.7"))
	requireLatestTorrentAudit(t, st, 1, "torj:unb", "", telegramAuditOK)
	a.store = failedTorrentUnblockQueryStore{st}
	a.handleCallback(ctx, cb(admin, "torj:unb:203.0.113.7"))
	requireLatestTorrentAudit(t, st, 2, "torj:unb", "", telegramAuditPartial)
	a.store = st

	mode.Store(reject)
	a.handleCallback(ctx, cb(admin, "torj:unb:203.0.113.7"))
	requireLatestTorrentAudit(t, st, 3, "torj:unb", "", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "torj:unb:123"))
	requireLatestTorrentAudit(t, st, 4, "torj:unb", "", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "torj:ign:73"))
	requireLatestTorrentAudit(t, st, 5, "torj:ign", "73", telegramAuditFailed)

	mode.Store(partialIgnore)
	a.handleCallback(ctx, cb(admin, "torj:ign:73"))
	requireLatestTorrentAudit(t, st, 6, "torj:ign", "73", telegramAuditPartial)
	mode.Store(normal)
	a.handleCallback(ctx, cb(admin, "torj:ign:73"))
	requireLatestTorrentAudit(t, st, 7, "torj:ign", "73", telegramAuditOK)
	mode.Store(alreadyIgnored)
	a.handleCallback(ctx, cb(admin, "torj:ign:73"))
	requireLatestTorrentAudit(t, st, 8, "torj:ign", "73", telegramAuditOK)
	mode.Store(missingPlugin)
	a.handleCallback(ctx, cb(admin, "torj:ign:73"))
	requireLatestTorrentAudit(t, st, 9, "torj:ign", "73", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "torj:ign:-73"))
	requireLatestTorrentAudit(t, st, 10, "torj:ign", "", telegramAuditFailed)
}
