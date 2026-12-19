package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"remnabot/internal/config"
	"remnabot/internal/hostctl"
	"remnabot/internal/model"
	"remnabot/internal/storage"
	"remnabot/internal/tribute"
)

func TestAdminCabinetAccessUnavailableDuringRestore(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.botCfg = &model.BotConfig{AdminCabinet: model.AdminCabinetConfig{Enabled: true}}
	if c, id := a.AdminCabinetAccess(); !c.Enabled || id == 0 {
		t.Fatal("cabinet not configured for test")
	}
	a.restoring.Store(true)
	if c, id := a.AdminCabinetAccess(); c.Enabled || id != 0 {
		t.Fatal("cabinet allowed access during restore")
	}
	if c, id := a.AdminWebDatabaseProgressAccess(); c.Enabled || id != 0 {
		t.Fatal("database status accepted a session during backup restore")
	}
	a.setWebDatabaseStage("provisioning")
	if c, id := a.AdminWebDatabaseProgressAccess(); !c.Enabled || id == 0 {
		t.Fatal("database status denied an existing session during migration")
	}
	if c, id := a.AdminCabinetAccess(); c.Enabled || id != 0 {
		t.Fatal("database migration reopened general cabinet authentication")
	}
}

func TestTelegramAdminCabinetSettingsLocalizeAndAuditOutcomes(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	a.botCfg.Language = "en"
	ctx := context.Background()
	id := a.cfg.AdminID
	a.handleCallback(ctx, cb(id, "menu:adminweb"))
	if !strings.Contains(messenger.joined(), "Web admin panel") {
		t.Fatal("English admin settings were not rendered")
	}
	a.handleCallback(ctx, cb(id, "menu:adminwebtoggle"))
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	a.handleCallback(ctx, cb(id, "menu:adminwebtoggle"))
	a.handleCallback(ctx, cb(id, "menu:adminweblogout"))
	a.handleCallback(ctx, cb(id, "menu:adminweblogin"))
	a.handleMessage(ctx, privText(id, "x"))
	a.handleCallback(ctx, cb(id, "menu:adminweblogin"))
	a.handleMessage(ctx, privText(id, "test-admin"))

	want := []struct {
		action string
		status int
	}{
		{"input:adminweb_login", telegramAuditOK},
		{"input:adminweb_login", telegramAuditFailed},
		{"menu:adminweblogout", telegramAuditOK},
		{"menu:adminwebtoggle", telegramAuditOK},
		{"menu:adminwebtg", telegramAuditOK},
		{"menu:adminwebtoggle", telegramAuditFailed},
	}
	items, count, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || len(items) != len(want) || count != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", items, count, err)
	}
	for i, item := range items {
		if item.Action != want[i].action || item.Status != want[i].status || item.Target != "" {
			t.Errorf("audit item %d: %+v, want %+v with empty target", i, item, want[i])
		}
	}
	if cfg, _ := a.AdminCabinetAccess(); !cfg.Enabled || !cfg.Telegram || cfg.Login != "test-admin" || cfg.SessionVersion != 4 {
		t.Errorf("unexpected saved settings: %+v", cfg)
	}
}

func TestAdminCabinetPathFromBot(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	id := a.cfg.AdminID
	a.botCfg.Cabinet = model.CabinetConfig{Init: true, Path: "/cabinet/"}
	setPath := func(text string) {
		a.handleCallback(ctx, cb(id, "menu:adminwebpath"))
		a.handleMessage(ctx, privText(id, text))
	}
	setPath("panel-1")
	if cfg, _ := a.AdminCabinetAccess(); cfg.Path != "/panel-1/" || cfg.PagePath() != "/panel-1/" {
		t.Fatalf("path not saved: %+v", cfg)
	}
	if !strings.Contains(messenger.joined(), "/panel-1/") {
		t.Fatal("new address not shown")
	}
	for _, bad := range []string{"api", "cabinet", "a/../b", "панель"} {
		setPath(bad)
		if cfg, _ := a.AdminCabinetAccess(); cfg.Path != "/panel-1/" {
			t.Fatalf("%q accepted: %+v", bad, cfg)
		}
	}
	setPath("-")
	if cfg, _ := a.AdminCabinetAccess(); cfg.Path != "" || cfg.PagePath() != "/admin/" {
		t.Fatalf("path not reset: %+v", cfg)
	}
	items, _, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || len(items) != 6 || items[0].Action != "input:adminweb_path" || items[0].Status != telegramAuditOK || items[1].Status != telegramAuditFailed {
		t.Fatalf("audit: %+v, err=%v", items, err)
	}
}

func TestCabinetPathInsideAdminPathRejected(t *testing.T) {
	a, _, _ := bkTestApp(t)
	ctx := context.Background()
	id := a.cfg.AdminID
	// Отказ не меняет ничего в настройках, в том числе то, что поправила бы нормализация.
	before := model.CabinetConfig{Init: true, Path: "/cabinet/", Approval: "bogus"}
	a.botCfg.Cabinet = before
	a.setCabinetPath(ctx, id, "/admin/clients/")
	if a.botCfg.Cabinet != before {
		t.Fatalf("rejected path changed settings: %+v", a.botCfg.Cabinet)
	}
	a.setCabinetPath(ctx, id, "/")
	if a.CabinetPath() != "/" {
		t.Fatalf("cabinet at the root rejected: %s", a.CabinetPath())
	}
}

func TestAdminCabinetTelegramOffWithoutPasswordClosesAccess(t *testing.T) {
	a, _, _ := bkTestApp(t)
	ctx := context.Background()
	id := a.cfg.AdminID
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	a.handleCallback(ctx, cb(id, "menu:adminwebtoggle"))
	if cfg, _ := a.AdminCabinetAccess(); !cfg.Enabled || !cfg.Telegram {
		t.Fatalf("access with Telegram not enabled: %+v", cfg)
	}
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	if cfg, _ := a.AdminCabinetAccess(); cfg.Enabled || cfg.Telegram {
		t.Fatalf("access stayed on without any sign-in method: %+v", cfg)
	}

	if err := a.editAdminCabinet(ctx, func(c *model.AdminCabinetConfig) error {
		c.Login, c.PasswordHash, c.Telegram, c.Enabled = "admin", "hash", true, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	if cfg, _ := a.AdminCabinetAccess(); !cfg.Enabled || cfg.Telegram {
		t.Fatalf("password sign-in should keep access on: %+v", cfg)
	}
}

func TestAdminCabinetPasswordLoginSwitch(t *testing.T) {
	a, messenger, _ := bkTestApp(t)
	ctx := context.Background()
	id := a.cfg.AdminID
	if err := a.editAdminCabinet(ctx, func(c *model.AdminCabinetConfig) error {
		c.Login, c.PasswordHash, c.Enabled = "admin", "hash", true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	press := func() model.AdminCabinetConfig {
		a.handleCallback(ctx, cb(id, "menu:adminwebpwd"))
		cfg, _ := a.AdminCabinetAccess()
		return cfg
	}
	if press().PasswordOff {
		t.Fatal("password switched off without Telegram")
	}
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	if press().PasswordOff || !strings.Contains(messenger.joined(), "новый способ входа") {
		t.Fatal("password switched off with the old widget")
	}
	a.botCfg.Cabinet.TGLoginNew = true
	if cfg := press(); !cfg.PasswordOff || !cfg.Enabled || cfg.Login != "admin" || cfg.PasswordHash != "hash" || cfg.PasswordLogin() {
		t.Fatalf("password not switched off: %+v", cfg)
	}
	if !strings.Contains(messenger.joined(), "Вход по паролю: ❌\nЗадано: логин ✅ · пароль ✅") {
		t.Fatal("status does not show that the password is off")
	}
	if cfg := press(); cfg.PasswordOff || !cfg.PasswordLogin() {
		t.Fatalf("password not switched back on: %+v", cfg)
	}
	// Выключен последний способ входа — закрывается и доступ.
	press()
	a.handleCallback(ctx, cb(id, "menu:adminwebtg"))
	if cfg, _ := a.AdminCabinetAccess(); cfg.Enabled || cfg.Telegram {
		t.Fatalf("access stayed on without any sign-in method: %+v", cfg)
	}
}

func TestAdminWebBotLanguageValidationAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Language: "ru"}}
	ctx := context.Background()
	if err := a.AdminWebSetBotLanguage(ctx, "en"); err != nil || a.AdminWebBotLanguage() != "en" {
		t.Fatalf("set language: %v", err)
	}
	if err := a.AdminWebSetBotLanguage(ctx, "other"); err == nil || a.AdminWebBotLanguage() != "en" {
		t.Fatal("invalid language accepted")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetBotLanguage(ctx, "ru"); err == nil || a.AdminWebBotLanguage() != "en" {
		t.Fatal("failed save changed language")
	}
}

func TestAdminWebTributeBindingPreservesOldAndRejectsConflict(t *testing.T) {
	c := model.TributeConfig{Links: []model.TributeLink{{Plan: "one", SubID: 1, URL: "https://example.org/pay"}, {Plan: "two", SubID: 2}}}
	if err := tributeBind(&c, "one", tribute.Subscription{ID: 3}); err != nil {
		t.Fatal(err)
	}
	old := c.LinkBySub(1)
	current := c.LinkFor("one")
	if old == nil || !old.Old || old.URL != "" || current == nil || current.SubID != 3 {
		t.Fatalf("links: %+v", c.Links)
	}
	if err := tributeBind(&c, "one", tribute.Subscription{ID: 2}); err == nil {
		t.Fatal("subscription from another plan accepted")
	}
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Tribute: c}}
	if err := a.AdminWebTributeChange(context.Background(), "unbind", "one", ""); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Tribute.LinkFor("one") != nil || !a.botCfg.Tribute.LinkBySub(3).Old {
		t.Fatal("unbind removed or retained active subscription")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebTributeChange(context.Background(), "forget", "one", "3"); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Tribute.LinkBySub(3) == nil {
		t.Fatal("failed save forgot subscription")
	}
}

func TestAdminWebStarsSavePreservesPricesAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Stars: model.StarsConfig{Prices: map[int]int{1: 100}}}}
	if err := a.AdminWebSetStars(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !a.AdminWebStars() || a.botCfg.Stars.Prices[1] != 100 {
		t.Fatal("stars settings lost")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetStars(context.Background(), false); err == nil {
		t.Fatal("expected save failure")
	}
	if !a.AdminWebStars() {
		t.Fatal("failed save changed state")
	}
}

func TestAdminWebEmojiSaveResetAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, cfg: &config.Config{PremiumEmoji: map[string]string{"✅": "123"}}, botCfg: &model.BotConfig{PremiumEmoji: map[string]string{"❌": "456"}}}
	ctx := context.Background()
	if err := a.AdminWebSetEmoji(ctx, "✅", "789"); err != nil {
		t.Fatal(err)
	}
	if a.premiumMap()["✅"] != "789" || a.premiumMap()["❌"] != "456" {
		t.Fatal("override or other setting lost")
	}
	if a.AdminWebSetEmoji(ctx, "unknown", "789") == nil || a.AdminWebSetEmoji(ctx, "✅", "bad") == nil {
		t.Fatal("invalid value accepted")
	}
	store.err = errors.New("write failed")
	if a.AdminWebSetEmoji(ctx, "✅", "") == nil || a.premiumMap()["✅"] != "789" {
		t.Fatal("failed save changed state")
	}
	store.err = nil
	if err := a.AdminWebSetEmoji(ctx, "✅", ""); err != nil || a.premiumMap()["✅"] != "123" {
		t.Fatal("reset did not restore default")
	}
}

func TestAdminWebWelcomePreservesOtherFieldsAndRollsBack(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Welcome: model.WelcomeConfig{Text: "old", Entities: []byte(`[{"type":"bold"}]`), ImageFileID: "telegram"}}}
	ctx := context.Background()
	if !a.AdminWebWelcome().HasFormatting {
		t.Fatal("formatting not reported")
	}
	if err := a.AdminWebSetWelcome(ctx, "text", "new"); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Welcome.Text != "new" || len(a.botCfg.Welcome.Entities) != 0 || a.botCfg.Welcome.ImageFileID != "telegram" {
		t.Fatal("wrong welcome state")
	}
	if err := a.AdminWebSetWelcome(ctx, "image_url", "not a url"); err == nil {
		t.Fatal("invalid URL accepted")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetWelcome(ctx, "text", "other"); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Welcome.Text != "new" {
		t.Fatal("failed save changed text")
	}
}

func TestAdminWebWelcomeImageUsesTelegramFileID(t *testing.T) {
	a, fm, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	fm.photoNewID = "saved-image-id"
	data := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	if err := a.AdminWebUploadWelcome(context.Background(), data); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Welcome.ImageFileID != "saved-image-id" || a.botCfg.Welcome.ImageURL != "" {
		t.Fatal("file ID not saved")
	}
	if err := a.AdminWebUploadWelcome(context.Background(), []byte("bad")); err == nil {
		t.Fatal("invalid image accepted")
	}
}

func TestAdminWebSectionBannerUploadAndReset(t *testing.T) {
	a, fm, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	fm.photoNewID = "banner-file-id"
	ctx := context.Background()
	data := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	if err := a.AdminWebBannerUpload(ctx, "admin_stats", data); err == nil {
		t.Fatal("admin section accepted")
	}
	if err := a.AdminWebBannerUpload(ctx, "buy_subscription", data); err != nil {
		t.Fatal(err)
	}
	id, ok, err := store.LoadMediaFileID(ctx, "buy_subscription")
	if err != nil || !ok || id != "banner-file-id" {
		t.Fatalf("saved: %q %v %v", id, ok, err)
	}
	if err := a.AdminWebBannerReset(ctx, "buy_subscription"); err != nil {
		t.Fatal(err)
	}
	_, ok, _ = store.LoadMediaFileID(ctx, "buy_subscription")
	if ok {
		t.Fatal("banner not reset")
	}
}

type adminConfigStore struct {
	storage.Storage
	saved *model.BotConfig
	err   error
}

type adminBackupStore struct {
	storage.Storage
	saved *model.BackupConfig
	err   error
}

func (s *adminBackupStore) SaveBackupState(_ context.Context, c *model.BackupConfig) error {
	if s.err != nil {
		return s.err
	}
	copy := *c
	s.saved = &copy
	return nil
}

func TestAdminWebBackupSettingsAndRollback(t *testing.T) {
	store := &adminBackupStore{}
	a := &App{store: store, bkState: model.BackupConfig{Hours: 6, Password: "old-password"}}
	ctx := context.Background()
	if err := a.AdminWebBackupSchedule(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if a.bkState.Hours != 12 || store.saved.Hours != 12 {
		t.Fatal("schedule not saved")
	}
	if err := a.AdminWebBackupPassword(ctx, "short"); err == nil {
		t.Fatal("short password accepted")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebBackupPassword(ctx, "new-password"); err == nil {
		t.Fatal("expected save failure")
	}
	if a.bkState.Password != "old-password" {
		t.Fatal("failed write changed password")
	}
	if err := a.AdminWebBackupSchedule(ctx, 3); err == nil {
		t.Fatal("invalid interval accepted")
	}
}

func TestAdminWebMoyNalogKeepsSecretAndRollsBack(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{MoyNalog: model.MoyNalogConfig{Password: "secret"}}}
	ctx := context.Background()
	if err := a.AdminWebSetMoyNalog(ctx, true, "login", "service", nil); err != nil {
		t.Fatal(err)
	}
	if !a.AdminWebMoyNalog().PasswordSet || a.botCfg.MoyNalog.Password != "secret" {
		t.Fatal("password was lost")
	}
	store.err = errors.New("write failed")
	pw := "new-secret"
	if err := a.AdminWebSetMoyNalog(ctx, false, "other", "", &pw); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.MoyNalog.Login != "login" || a.botCfg.MoyNalog.Password != "secret" {
		t.Fatal("failed write changed live settings")
	}
}

func TestAdminWebUIKeepsUploadedLogoAndValidates(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{WebUI: model.WebUIConfig{LogoFile: "uploaded"}}}
	ctx := context.Background()
	q := model.AdminWebUI{Design: model.WebDesignMinimal, Theme: model.WebThemeDark, Accent: "#abc", Name: "Service"}
	if err := a.AdminWebSetUI(ctx, q, false, false); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.WebUI.LogoFile != "uploaded" || a.botCfg.WebUI.Accent != "#aabbcc" {
		t.Fatalf("settings: %+v", a.botCfg.WebUI)
	}
	q.LogoURL = "javascript:alert(1)"
	if err := a.AdminWebSetUI(ctx, q, false, false); err == nil {
		t.Fatal("invalid URL accepted")
	}
	store.err = errors.New("write failed")
	q.LogoURL = "https://example.test/logo.png"
	if err := a.AdminWebSetUI(ctx, q, false, false); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.WebUI.LogoFile != "uploaded" {
		t.Fatal("failed save changed uploaded logo")
	}
}

func TestAdminWebLogoPersistsAndCanBeReplaced(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{}}
	data := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0}
	if err := a.AdminWebUploadLogo(context.Background(), false, data); err != nil {
		t.Fatal(err)
	}
	data[0] = 0
	if !a.AdminWebUI().LogoUploaded || len(store.saved.WebUI.LogoData) == 0 {
		t.Fatal("logo not persisted")
	}
	restarted := &App{botCfg: store.saved}
	got, ok := restarted.BrandLogo(context.Background(), false)
	if !ok || got[0] != 0x89 || restarted.WebUI().Logo == "" {
		t.Fatal("persisted logo unavailable")
	}
	if err := a.AdminWebUploadLogo(context.Background(), true, []byte("not an image")); err == nil {
		t.Fatal("invalid image accepted")
	}
	q := a.AdminWebUI()
	q.LogoURL = "https://example.org/logo.png"
	if err := a.AdminWebSetUI(context.Background(), q, false, false); err != nil {
		t.Fatal(err)
	}
	if len(a.botCfg.WebUI.LogoData) != 0 || a.botCfg.WebUI.LogoURL == "" {
		t.Fatal("URL did not replace uploaded logo")
	}
}

func TestAdminWebTorrentSettingsRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Torrent: model.TorrentConfig{UnblockText: "preserve"}}}
	ctx := context.Background()
	if err := a.AdminWebSetTorrent(ctx, true, false, 3); err != nil {
		t.Fatal(err)
	}
	if !a.botCfg.Torrent.NotifyAdmin || a.botCfg.Torrent.NotifyUser || a.botCfg.Torrent.StrikeLimit != 3 || a.botCfg.Torrent.UnblockText != "preserve" {
		t.Fatalf("settings: %+v", a.botCfg.Torrent)
	}
	if err := a.AdminWebSetTorrent(ctx, false, false, -1); err == nil {
		t.Fatal("negative limit accepted")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetTorrent(ctx, false, true, 4); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Torrent.StrikeLimit != 3 {
		t.Fatal("failed save changed settings")
	}
}

func TestAdminWebTorrentTextClearsFormatting(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Torrent: model.TorrentConfig{Init: true, UnblockText: "old", UnblockEntities: []byte(`[{"type":"bold"}]`)}}}
	if !a.AdminWebTorrent().HasFormatting {
		t.Fatal("formatting not detected")
	}
	if err := a.AdminWebTorrentText(context.Background(), "new"); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Torrent.UnblockText != "new" || len(a.botCfg.Torrent.UnblockEntities) != 0 {
		t.Fatal("text or formatting not updated")
	}
}

func TestAdminWebTorrentActionRejectsInvalidInput(t *testing.T) {
	a := &App{}
	if err := a.AdminWebTorrentUnblock(context.Background(), "not an ip"); err == nil {
		t.Fatal("invalid IP accepted")
	}
	if _, _, err := a.AdminWebTorrentIgnore(context.Background(), -1); err == nil {
		t.Fatal("invalid user accepted")
	}
}

func TestAdminWebMailKeepsSecretsAndRollsBack(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Mail: model.MailConfig{Host: "SMTP.example.org", Password: "smtp-secret", APIKey: "api-secret"}}}
	ctx := context.Background()
	q := model.AdminWebMail{Enabled: true, Mode: model.MailModeSMTP, From: "mail@example.org", Host: "smtp.example.org", Port: 587, TLS: model.MailTLSStartTLS}
	if err := a.AdminWebSetMail(ctx, q, nil, nil); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Mail.Password != "smtp-secret" || a.botCfg.Mail.APIKey != "api-secret" {
		t.Fatal("secrets lost")
	}
	q.APIURL = "http://example.org"
	if err := a.AdminWebSetMail(ctx, q, nil, nil); err == nil {
		t.Fatal("insecure API accepted")
	}
	q.APIURL = "https://example.org"
	store.err = errors.New("write failed")
	secret := "changed"
	if err := a.AdminWebSetMail(ctx, q, &secret, nil); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Mail.Password != "smtp-secret" {
		t.Fatal("failed save changed secret")
	}
}

func TestAdminWebMailDropsSecretsOnNewHost(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Mail: model.MailConfig{Host: "smtp.old.org", APIURL: "https://api.old.org/send", Password: "smtp-secret", APIKey: "api-secret"}}}
	ctx := context.Background()
	q := model.AdminWebMail{Mode: model.MailModeSMTP, Host: "smtp.old.org", Port: 587, TLS: model.MailTLSStartTLS, APIURL: "https://api.old.org/v2"}
	if err := a.AdminWebSetMail(ctx, q, nil, nil); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Mail.Password != "smtp-secret" || a.botCfg.Mail.APIKey != "api-secret" {
		t.Fatal("secrets dropped without a host change")
	}
	q.Host, q.APIURL = "smtp.new.org", "https://api.new.org/send"
	if err := a.AdminWebSetMail(ctx, q, nil, nil); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Mail.Password != "" || a.botCfg.Mail.APIKey != "" {
		t.Fatalf("old secrets kept for a new host: %+v", a.botCfg.Mail)
	}
	secret := "new-secret"
	q.Host = "smtp.other.org"
	if err := a.AdminWebSetMail(ctx, q, &secret, nil); err != nil || a.botCfg.Mail.Password != "new-secret" {
		t.Fatalf("new secret not saved: %v", err)
	}
}

func TestAdminWebP2PSettingsPreservePricingAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{P2P: model.P2PConfig{Prices: map[int]string{1: "100"}, RotateIdx: 5}}}
	ctx := context.Background()
	q := model.AdminWebP2PSettings{Enabled: true, OpenForAll: true, Rotate: true, Cards: []string{" card one "}}
	if err := a.AdminWebSetP2PSettings(ctx, q); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.P2P.Cards[0] != "card one" || a.botCfg.P2P.Prices[1] != "100" || a.botCfg.P2P.RotateIdx != 5 {
		t.Fatalf("settings: %+v", a.botCfg.P2P)
	}
	store.err = errors.New("write failed")
	q.Enabled = false
	if err := a.AdminWebSetP2PSettings(ctx, q); err == nil {
		t.Fatal("expected save failure")
	}
	if !a.botCfg.P2P.Enabled {
		t.Fatal("failed save changed live settings")
	}
}

func TestAdminWebWebhookKeepsSecretAndRollsBack(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Webhook: model.WebhookConfig{RemnawaveSecret: "secret", ListenAddr: ":8080"}}}
	ctx := context.Background()
	if err := a.AdminWebSetWebhook(ctx, "example.org", "example.org", true, nil); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Webhook.PublicBaseURL != "https://example.org" || a.botCfg.Webhook.RemnawaveSecret != "secret" || a.botCfg.Webhook.ListenAddr != ":8080" {
		t.Fatalf("settings: %+v", a.botCfg.Webhook)
	}
	if err := a.AdminWebSetWebhook(ctx, "https://", "example.org", true, nil); err == nil {
		t.Fatal("invalid URL accepted")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetWebhook(ctx, "other.org", "other.org", false, nil); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Webhook.Domain != "example.org" {
		t.Fatal("failed save changed settings")
	}
}

func TestAdminWebWebhookPortRejectsBeforeWriting(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{store: store, cfg: &config.Config{AdminID: 42}, botCfg: &model.BotConfig{Webhook: model.WebhookConfig{ListenAddr: ":8080"}}}
	ctx := context.Background()
	if err := a.AdminWebSetWebhookPort(ctx, "invalid"); err == nil {
		t.Fatal("invalid port accepted")
	}
	a.restoring.Store(true)
	if err := a.AdminWebSetWebhookPort(ctx, "8081"); err == nil {
		t.Fatal("restore allowed port change")
	}
	if a.bgActive.Load() != 0 || a.botCfg.Webhook.ListenAddr != ":8080" {
		t.Fatal("failed change altered state")
	}
}

func (s *adminConfigStore) SaveConfig(_ context.Context, c *model.BotConfig) error {
	if s.err != nil {
		return s.err
	}
	s.saved = c
	return nil
}

func TestAdminCabinetSettingsPublishOnlyAfterSave(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{cfg: &config.Config{AdminID: 42}, botCfg: &model.BotConfig{}, store: store}
	if err := a.editAdminCabinet(context.Background(), func(c *model.AdminCabinetConfig) error { c.Login = "admin"; return nil }); err != nil {
		t.Fatal(err)
	}
	got, id := a.AdminCabinetAccess()
	if id != 42 || got.Login != "admin" || got.SessionVersion != 1 || store.saved.AdminCabinet.Login != "admin" {
		t.Fatal("configuration was not persisted and published")
	}
	store.err = errors.New("write failed")
	if err := a.editAdminCabinet(context.Background(), func(c *model.AdminCabinetConfig) error { c.Login = "other"; return nil }); err == nil {
		t.Fatal("expected storage error")
	}
	got, _ = a.AdminCabinetAccess()
	if got.Login != "admin" || got.SessionVersion != 1 {
		t.Fatal("failed write changed live access")
	}
}

func TestAdminWebUpdatesSaveAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{botCfg: &model.BotConfig{UpdateCheck: model.UpdateCheckConfig{Channel: "stable", ChannelChosen: true, LastSeenAt: "abc", Hour: 9}}, store: store}
	ctx := context.Background()
	if err := a.AdminWebSetUpdates(ctx, true, "dev"); err != nil {
		t.Fatal(err)
	}
	got := a.botCfg.UpdateCheck
	if !got.Enabled || !got.Init || got.Channel != "dev" || got.LastSeenAt != "" || got.Hour != 9 || !got.ChannelChosen {
		t.Fatalf("unexpected settings: %+v", got)
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetUpdates(ctx, false, "stable"); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.UpdateCheck != got {
		t.Fatal("failed save changed live settings")
	}
	if err := a.AdminWebSetUpdates(ctx, true, "other"); err == nil {
		t.Fatal("invalid channel accepted")
	}
}

func TestAdminWebUpdateRequiresChannelAndController(t *testing.T) {
	a := &App{cfg: &config.Config{AdminID: 42}, botCfg: &model.BotConfig{}}
	if err := a.AdminWebStartUpdate(context.Background()); err == nil {
		t.Fatal("update without channel accepted")
	}
	a.botCfg.UpdateCheck.ChannelChosen = true
	if err := a.AdminWebStartUpdate(context.Background()); err == nil {
		t.Fatal("update without controller accepted")
	}
}

// До того как Run завёл отправителя Telegram, веб-обновление не стартует и
// не занимает флаг обновления.
func TestAdminWebUpdateWaitsForMessenger(t *testing.T) {
	a := &App{cfg: &config.Config{AdminID: 42}, botCfg: &model.BotConfig{}, ctl: hostctl.New()}
	a.botCfg.UpdateCheck.ChannelChosen = true
	if err := a.AdminWebStartUpdate(context.Background()); err == nil {
		t.Fatal("update without messenger accepted")
	}
	if a.updateActive.Load() {
		t.Fatal("update flag left busy")
	}
}

func TestAdminWebMiniAppSaveAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{botCfg: &model.BotConfig{}, store: store}
	ctx := context.Background()
	if err := a.AdminWebSetMiniApp(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !a.botCfg.MiniApp.Enabled || !a.botCfg.MiniApp.Init || !store.saved.MiniApp.Enabled {
		t.Fatal("mini app not saved")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebSetMiniApp(ctx, false); err == nil {
		t.Fatal("expected save failure")
	}
	if !a.botCfg.MiniApp.Enabled {
		t.Fatal("failed save changed live setting")
	}
}

func TestAdminWebUserCabinetValidationAndRollback(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{botCfg: &model.BotConfig{Cabinet: model.CabinetConfig{Init: true, Path: "/cabinet/", SessionVer: 7}}, store: store}
	ctx := context.Background()
	in := model.AdminWebUserCabinet{Path: "clients", Approval: model.CabinetApprovalTG, Title: "Title", ChatSrc: "https://example.org/chat.js", ChatAll: true}
	if err := a.AdminWebSetUserCabinet(ctx, in); err != nil {
		t.Fatal(err)
	}
	got := a.botCfg.Cabinet
	if got.Path != "/clients/" || got.SessionVer != 7 || got.ChatSrc != in.ChatSrc || !got.ChatAll {
		t.Fatalf("unexpected settings: %+v", got)
	}
	in.Path = "/admin/"
	if err := a.AdminWebSetUserCabinet(ctx, in); err == nil || a.botCfg.Cabinet != got {
		t.Fatal("cabinet at the admin panel path accepted")
	}
	in.Path = "clients"
	in.ChatSrc = "http://unsafe.example/chat.js"
	if err := a.AdminWebSetUserCabinet(ctx, in); err == nil {
		t.Fatal("insecure chat accepted")
	}
	store.err = errors.New("write failed")
	in.ChatSrc, in.Title = "", "other"
	if err := a.AdminWebSetUserCabinet(ctx, in); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Cabinet != got {
		t.Fatal("failed save changed live settings")
	}
}

func TestAdminWebRevokeUserCabinetSessions(t *testing.T) {
	store := &adminConfigStore{}
	a := &App{botCfg: &model.BotConfig{Cabinet: model.CabinetConfig{SessionVer: 7}}, store: store}
	ctx := context.Background()
	if err := a.AdminWebRevokeUserCabinetSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if a.botCfg.Cabinet.SessionVer != 8 || store.saved.Cabinet.SessionVer != 8 {
		t.Fatal("session version not saved")
	}
	store.err = errors.New("write failed")
	if err := a.AdminWebRevokeUserCabinetSessions(ctx); err == nil {
		t.Fatal("expected save failure")
	}
	if a.botCfg.Cabinet.SessionVer != 8 {
		t.Fatal("failed save revoked sessions")
	}
}

func TestBotMailHostChangeDropsPassword(t *testing.T) {
	a, _, fs := newTestApp(t)
	a.store = fs
	a.botCfg = &model.BotConfig{Installed: true, Mail: model.MailConfig{Host: "smtp.old.org", Password: "smtp-secret"}}
	a.setMailField(context.Background(), 100, "host", "smtp.old.org:465")
	if a.botCfg.Mail.Password != "smtp-secret" {
		t.Fatal("password dropped for the same host")
	}
	a.setMailField(context.Background(), 100, "host", "smtp.new.org")
	if a.botCfg.Mail.Password != "" {
		t.Fatal("old password kept for a new host")
	}
}
