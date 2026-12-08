package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"remnabot/internal/crypto"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
	_ "remnabot/internal/storage/drivers"
)

func TestAdminReconfigureChecksPanelBeforeOpeningDatabase(t *testing.T) {
	a, _, old := bkTestApp(t)
	before := model.PanelConfig{Mode: model.ModeRemote, InstallType: model.InstallDocs, BaseURL: "https://original.example", APIToken: "old-token"}
	a.botCfg = &model.BotConfig{Installed: true, DBKind: model.DBSQLite, Panel: before}
	a.panel = remnawave.New(before)
	active := a.panel
	a.newStore = func(_, _ string) (storage.Storage, error) {
		t.Fatal("database opened before panel verification succeeded")
		return nil, nil
	}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "wrong token", http.StatusUnauthorized)
	}))
	defer panel.Close()
	q := model.AdminReconfigure{
		Expected: model.DBSQLite, Kind: model.DBPostgres, DSN: "postgresql://db/test", Confirm: true,
		Panel: model.PanelConfig{Mode: model.ModeRemote, InstallType: model.InstallDocs, BaseURL: panel.URL},
	}
	if err := a.AdminWebReconfigure(q); err == nil {
		t.Fatal("saved token could be sent to a different panel")
	}
	q.Panel.APIToken = "new-token"
	if err := a.AdminWebReconfigure(q); err != nil {
		t.Fatal(err)
	}
	if status := a.AdminWebDatabaseStatus(); status.Stage != "panel_failed" || a.storeRef() != old || a.panelClient() != active || a.botCfg.Panel != before {
		t.Fatalf("failed verification changed the configuration: %+v", status)
	}
}

func TestAdminReconfigureSameDatabaseKeepsCurrentCredentials(t *testing.T) {
	a, _, st := bkTestApp(t)
	panel := reconfigurePanelFixture(t)
	defer panel.Close()
	before := model.PanelConfig{Mode: model.ModeRemote, BaseURL: panel.URL, APIToken: "new-token"}
	a.botCfg.Panel = before
	a.botCfg.DBKind = model.DBSQLite
	if err := st.SaveConfig(context.Background(), a.botCfg); err != nil {
		t.Fatal(err)
	}
	a.newStore = func(_, _ string) (storage.Storage, error) {
		t.Fatal("database reopened for a panel-only change")
		return nil, nil
	}
	q := model.AdminReconfigure{
		Expected: model.DBSQLite, Kind: model.DBSQLite, Confirm: true,
		Panel: model.PanelConfig{Mode: model.ModeRemote, InstallType: model.InstallDocs, BaseURL: panel.URL},
	}
	if err := a.AdminWebReconfigure(q); err != nil {
		t.Fatal(err)
	}
	cfg, ok, err := st.LoadConfig(context.Background())
	if err != nil || !ok || cfg.Panel.InstallType != model.InstallDocs || cfg.Panel.APIToken != before.APIToken ||
		cfg.DBKind != model.DBSQLite || cfg.Language != "ru" || a.AdminWebDatabaseStatus().Stage != "done" {
		t.Fatal("updated panel configuration or unrelated settings were not saved")
	}
}

func TestAdminReconfigureKeepsLegacyLocalPanelToken(t *testing.T) {
	a, _, _ := newTestApp(t)
	legacy := model.PanelConfig{Mode: model.ModeLocal, InstallType: model.InstallEGames, APIToken: "current-token"}
	next, err := a.adminPanelCandidate(legacy, model.PanelConfig{Mode: model.ModeLocal})
	if err != nil || next.APIToken != legacy.APIToken || next.BaseURL != remnawave.LocalBaseURL || next.InstallType != "" {
		t.Fatal("refreshing a legacy local installation did not preserve its API token")
	}
}

func TestAdminReconfigureProvisionFailureKeepsActiveDatabaseAndPanel(t *testing.T) {
	a, _, st := bkTestApp(t)
	panel := reconfigurePanelFixture(t)
	defer panel.Close()
	before := a.botCfg.Panel
	currentPanel := a.panelClient()
	next := model.PanelConfig{Mode: model.ModeRemote, InstallType: model.InstallDocs, BaseURL: panel.URL, APIToken: "new-token"}
	a.newStore = func(_, _ string) (storage.Storage, error) {
		t.Fatal("destination opened after PostgreSQL provisioning failed")
		return nil, nil
	}
	if err := a.AdminWebReconfigure(model.AdminReconfigure{
		Expected: model.DBSQLite, Kind: model.DBPostgres, Confirm: true, Panel: next,
		ProvisionPostgres: true, DSN: "postgresql://different.example/db",
	}); err == nil {
		t.Fatal("request combined provisioning with an explicit database URL")
	}
	changed := &verifiedPanelChange{previous: before, next: next, provisionPostgres: func(context.Context) (string, error) {
		if stage := a.AdminWebDatabaseStatus().Stage; stage != "provisioning" {
			t.Fatalf("provisioner ran in stage %s", stage)
		}
		return "", errors.New("test provisioning failure")
	}}
	if err := a.startAdminDatabaseTransition(model.DBSQLite, model.DBPostgres, "", changed); err != nil {
		t.Fatal(err)
	}
	if status := a.AdminWebDatabaseStatus(); status.Stage != "provision_failed" || a.storeRef() != st ||
		a.panelClient() != currentPanel || a.botCfg.Panel != before || a.paused() {
		t.Fatalf("failed provisioning changed the running configuration: %+v", status)
	}
}

func reconfigurePanelFixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer new-token" {
			t.Error("new panel did not receive its configured token")
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/system/health":
			_, _ = io.WriteString(w, `{"response":{"status":"ok"}}`)
		case "/api/system/stats":
			_, _ = io.WriteString(w, `{"response":{"users":{"totalUsers":3}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestAdminDatabaseSwitchPreservesSourceOnBootstrapFailure(t *testing.T) {
	a, _, old := newTestApp(t)
	a.store = old
	a.botCfg = &model.BotConfig{Installed: true, DBKind: model.DBSQLite}
	a.newStore = func(_, _ string) (storage.Storage, error) {
		t.Fatal("destination opened before checking the bootstrap path")
		return nil, nil
	}
	if err := os.Mkdir(filepath.Join(a.cfg.DataDir, "bootstrap.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	err := a.switchStore(context.Background(), model.DBPostgres, "postgresql://db/test")
	if err == nil || a.storeRef() != old || a.botCfg.DBKind != model.DBSQLite {
		t.Fatalf("source changed on bootstrap failure: %v", err)
	}
}

func TestAdminDatabaseMigrationSQLitePostgresRoundTrip(t *testing.T) {
	rawDSN := os.Getenv("TEST_POSTGRES_DSN")
	u, err := url.Parse(rawDSN)
	if rawDSN == "" || err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Skip("requires TEST_POSTGRES_DSN as a PostgreSQL URL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, rawDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	schema := "admin_migration_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	name := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	a, _, _ := newTestApp(t)
	a.newStore = nil
	a.runInline = true
	a.crypter, err = crypto.NewFromKeyMaterial([]byte("test-encryption-material"))
	if err != nil {
		t.Fatal(err)
	}
	a.botCfg = &model.BotConfig{Installed: true, DBKind: model.DBSQLite, Language: "ru"}
	sqlite := filepath.Join(a.cfg.DataDir, "bot.db")
	if err := a.openStore(model.DBSQLite, sqlite); err != nil {
		t.Fatal(err)
	}
	original := a.storeRef()
	defer original.Close()
	if err := original.SaveConfig(ctx, a.botCfg); err != nil {
		t.Fatal(err)
	}
	const id int64 = -12345678901234567
	if err := original.UpsertUser(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := original.RecordAccessRequest(ctx, model.AdminAccessRequestCabinet, id); err != nil {
		t.Fatal(err)
	}
	panel := reconfigurePanelFixture(t)
	defer panel.Close()
	connection := model.PanelConfig{Mode: model.ModeRemote, InstallType: model.InstallDocs, BaseURL: panel.URL, APIToken: "new-token"}
	if err := a.AdminWebReconfigure(model.AdminReconfigure{
		Expected: model.DBSQLite, Kind: model.DBPostgres, DSN: u.String(), Panel: connection, Confirm: true,
	}); err != nil {
		t.Fatal(err)
	}
	status := a.AdminWebDatabaseStatus()
	if status.Kind != model.DBPostgres || status.Stage != "done" || a.paused() {
		t.Fatalf("PostgreSQL migration status: %+v", status)
	}
	if a.botCfg.Panel != connection || a.panelClient() == nil {
		t.Fatal("verified panel configuration was not published")
	}
	postgres := a.storeRef()
	defer postgres.Close()
	if _, total, err := postgres.ListAccessRequests(ctx, model.AdminAccessRequestCabinet, 20, 0); err != nil || total != 1 {
		t.Fatalf("access request did not migrate: %d %v", total, err)
	}
	if err := postgres.SetWebDecision(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSwitchDatabase(model.DBPostgres, model.DBSQLite, ""); err != nil {
		t.Fatal(err)
	}
	current := a.storeRef()
	defer current.Close()
	user, err := current.GetUser(ctx, id)
	if err != nil || user == nil || !user.WebApproved || current.Kind() != model.DBSQLite {
		t.Fatalf("returned user = %+v, %v", user, err)
	}
	boot, err := storage.LoadBootstrap(a.cfg.DataDir)
	if err != nil || boot == nil || boot.DBKind != model.DBSQLite || boot.DSN != sqlite {
		t.Fatalf("unexpected bootstrap data after reverse migration: %v", err)
	}
	cfg, ok, err := current.LoadConfig(ctx)
	if err != nil || !ok || cfg.DBKind != model.DBSQLite || cfg.Language != "ru" || cfg.Panel != connection {
		t.Fatalf("local configuration did not survive migration: %v", err)
	}
}
