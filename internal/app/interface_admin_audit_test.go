package app

import (
	"context"
	"errors"
	"testing"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/storage"
)

func assertInterfaceAudit(t *testing.T, store storage.Storage, count int, action string, status int) {
	t.Helper()
	items, total, err := store.ListAdminAudit(context.Background(), 1, 0)
	if err != nil || total != count || len(items) != 1 {
		t.Fatalf("audit: %v, count %d, err %v", items, total, err)
	}
	item := items[0]
	if item.Source != "telegram" || item.Action != action || item.Target != "" || item.Status != status {
		t.Fatalf("want Telegram %q status %d without target, got %+v", action, status, item)
	}
}

func privateFixtureImage(id int64, fileID string, document bool) *models.Message {
	message := privText(id, "")
	if document {
		message.Document = &models.Document{FileID: fileID, MimeType: "image/png", FileSize: 64}
	} else {
		message.Photo = []models.PhotoSize{{FileID: fileID, FileSize: 64}}
	}
	return message
}

func TestTelegramInterfaceAuditPersistsSettingsAndRejectsFailures(t *testing.T) {
	ctx := context.Background()
	a, _, store := bkTestApp(t)
	admin := a.cfg.AdminID
	a.botCfg.NormalizeDevices()

	a.handleCallback(ctx, cb(admin, "wel:txt"))
	a.handleMessage(ctx, privText(admin, "Fixture welcome text"))
	assertInterfaceAudit(t, store, 1, "input:welcome", telegramAuditOK)
	a.handleCallback(ctx, cb(admin, "wel:img"))
	a.handleMessage(ctx, privText(admin, "definitely not a URL"))
	assertInterfaceAudit(t, store, 2, "input:welcome", telegramAuditFailed)
	a.handleMessage(ctx, privText(admin, "https://example.test/banner.jpg"))
	assertInterfaceAudit(t, store, 3, "input:welcome", telegramAuditOK)

	a.handleCallback(ctx, cb(admin, "emo:set:✅"))
	a.handleMessage(ctx, privText(admin, "😀"))
	assertInterfaceAudit(t, store, 4, "input:emoji", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "emo:set:✅"))
	emoji := privText(admin, "😀")
	emoji.Entities = []models.MessageEntity{{Type: "custom_emoji", Offset: 0, Length: 2, CustomEmojiID: "98765"}}
	a.handleMessage(ctx, emoji)
	assertInterfaceAudit(t, store, 5, "input:emoji", telegramAuditOK)

	a.handleCallback(ctx, cb(admin, "ctc:group"))
	a.handleMessage(ctx, privText(admin, "definitely not a URL"))
	assertInterfaceAudit(t, store, 6, "input:ctc_group", telegramAuditFailed)
	a.handleMessage(ctx, privText(admin, "@test_group"))
	assertInterfaceAudit(t, store, 7, "input:ctc_group", telegramAuditOK)

	a.handleCallback(ctx, cb(admin, "wui:accent"))
	a.handleMessage(ctx, privText(admin, "invalid color"))
	assertInterfaceAudit(t, store, 8, "input:wui_accent", telegramAuditFailed)
	a.handleMessage(ctx, privText(admin, "#abc"))
	assertInterfaceAudit(t, store, 9, "input:wui_accent", telegramAuditOK)
	a.handleCallback(ctx, cb(admin, "wui:design"))
	assertInterfaceAudit(t, store, 10, "wui:design", telegramAuditOK)
	devicesShown := a.AdminWebDevices().List
	a.handleCallback(ctx, cb(admin, "devadm:list"))
	assertInterfaceAudit(t, store, 11, "devadm:list", telegramAuditOK)
	if a.AdminWebDevices().List == devicesShown {
		t.Fatal("device display toggle did not change the saved setting")
	}

	a.store = configSaveFailureStore{store}
	a.handleCallback(ctx, cb(admin, "ctc:clear"))
	assertInterfaceAudit(t, store, 12, "ctc:clear", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "devadm:list"))
	assertInterfaceAudit(t, store, 13, "devadm:list", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "wui:design"))
	assertInterfaceAudit(t, store, 14, "wui:design", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "wel:txt"))
	a.handleMessage(ctx, privText(admin, "Fixture failed welcome text"))
	assertInterfaceAudit(t, store, 15, "input:welcome", telegramAuditFailed)
	a.handleCallback(ctx, cb(admin, "emo:set:✅"))
	emoji.Entities[0].CustomEmojiID = "87654"
	a.handleMessage(ctx, emoji)
	assertInterfaceAudit(t, store, 16, "input:emoji", telegramAuditFailed)
	current := a.AdminWebWelcome()
	if group, _ := a.AdminWebContacts(); group != "https://t.me/test_group" ||
		a.AdminWebDevices().List == devicesShown || a.webUICfg().Normalized().Design != "minimal" ||
		current.Text != "Fixture welcome text" || current.ImageURL != "https://example.test/banner.jpg" ||
		a.premiumMap()["✅"] != "98765" {
		t.Fatal("a failed save changed active interface settings")
	}

	a.store = store
	a.handleCallback(ctx, cb(admin, "ctc:clear"))
	assertInterfaceAudit(t, store, 17, "ctc:clear", telegramAuditOK)
	group, support := a.AdminWebContacts()
	if group != "" || support != "" {
		t.Fatal("clear did not remove contact URLs")
	}
}

func TestTelegramInterfaceAuditImageInputAndLogoRemoval(t *testing.T) {
	ctx := context.Background()
	a, msg, store := bkTestApp(t)
	admin := a.cfg.AdminID

	a.handleCallback(ctx, cb(admin, "wel:img"))
	a.handleDocument(ctx, privateFixtureImage(admin, "fixture-non-photo", true))
	assertInterfaceAudit(t, store, 1, "input:welcome", telegramAuditFailed)
	a.handlePhoto(ctx, privateFixtureImage(admin, "fixture-photo", false))
	assertInterfaceAudit(t, store, 2, "input:welcome", telegramAuditOK)
	if a.botCfg.Welcome.ImageFileID != "fixture-photo" {
		t.Fatal("welcome photo was not persisted")
	}
	a.handleCallback(ctx, cb(admin, "wel:img"))
	a.store = configSaveFailureStore{store}
	a.handlePhoto(ctx, privateFixtureImage(admin, "fixture-failed-photo", false))
	assertInterfaceAudit(t, store, 3, "input:welcome", telegramAuditFailed)
	if a.botCfg.Welcome.ImageFileID != "fixture-photo" {
		t.Fatal("failed upload changed the welcome photo")
	}

	a.store = store
	msg.downloads = map[string][]byte{
		"fixture-not-image": []byte("<html>bad</html>"),
		"fixture-logo":      []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
	}
	a.handleCallback(ctx, cb(admin, "wui:logo"))
	a.handleDocument(ctx, privateFixtureImage(admin, "fixture-missing-logo", true))
	assertInterfaceAudit(t, store, 4, "input:logo", telegramAuditFailed)
	a.handleDocument(ctx, privateFixtureImage(admin, "fixture-not-image", true))
	assertInterfaceAudit(t, store, 5, "input:logo", telegramAuditFailed)
	a.store = configSaveFailureStore{store}
	a.handleDocument(ctx, privateFixtureImage(admin, "fixture-logo", true))
	assertInterfaceAudit(t, store, 6, "input:logo", telegramAuditFailed)
	if a.webUICfg().LogoFile != "" || a.brandCache["fixture-logo"].data != nil {
		t.Fatal("failed logo write published the image")
	}
	a.store = store
	a.handleDocument(ctx, privateFixtureImage(admin, "fixture-logo", true))
	assertInterfaceAudit(t, store, 7, "input:logo", telegramAuditOK)
	if logo, ok := a.BrandLogo(ctx, false); !ok || string(logo) != string(msg.downloads["fixture-logo"]) {
		t.Fatal("saved logo was not available")
	}
	a.store = configSaveFailureStore{store}
	a.handleCallback(ctx, cb(admin, "wui:logodel"))
	assertInterfaceAudit(t, store, 8, "wui:logodel", telegramAuditFailed)
	if a.webUICfg().LogoFile != "fixture-logo" {
		t.Fatal("failed logo removal changed the active logo")
	}
	a.store = store
	a.handleCallback(ctx, cb(admin, "wui:logoreset"))
	assertInterfaceAudit(t, store, 9, "wui:logoreset", telegramAuditOK)
}

type fixtureBannerAuditStore struct {
	storage.Storage
	failRead, failSave, failDelete bool
}

func (s fixtureBannerAuditStore) LoadMediaFileID(ctx context.Context, section string) (string, bool, error) {
	if s.failRead {
		return "", false, errors.New("fixture read failure")
	}
	return s.Storage.LoadMediaFileID(ctx, section)
}

func (s fixtureBannerAuditStore) SaveMediaFileID(ctx context.Context, section, id string) error {
	if s.failSave {
		return errors.New("fixture save failure")
	}
	return s.Storage.SaveMediaFileID(ctx, section, id)
}

func (s fixtureBannerAuditStore) DeleteMediaFileID(ctx context.Context, section string) error {
	if s.failDelete {
		return errors.New("fixture delete failure")
	}
	return s.Storage.DeleteMediaFileID(ctx, section)
}

type fixtureBannerAuditMessenger struct{ *fakeMsg }

func (m fixtureBannerAuditMessenger) sendPhotoCacheable(ctx context.Context, admin int64, cached string, image []byte, caption string, rows [][]models.InlineKeyboardButton) (int, string, bool) {
	if cached == "fixture-failed-send" {
		return 0, "", false
	}
	id, fileID := m.fakeMsg.SendPhotoCacheable(ctx, admin, cached, image, caption, rows)
	if cached == "fixture-transient-fallback" {
		return id, "", false
	}
	return id, fileID, cached == "" || fileID == "" || fileID == cached
}

func TestTelegramInterfaceAuditBannerStoreReadAndPreview(t *testing.T) {
	ctx := context.Background()
	a, msg, store := bkTestApp(t)
	admin := a.cfg.AdminID
	section := assets.SectionReferral
	a.msg = fixtureBannerAuditMessenger{msg}

	upload := func(id string) {
		a.handleCallback(ctx, cb(admin, "sec:upload:"+section))
		a.handlePhoto(ctx, privateFixtureImage(admin, id, false))
	}
	a.store = fixtureBannerAuditStore{Storage: store, failSave: true}
	upload("fixture-failed-save")
	assertInterfaceAudit(t, store, 1, "input:banner", telegramAuditFailed)

	a.store = fixtureBannerAuditStore{Storage: store, failRead: true}
	msg.photoNewID = "fixture-built-in"
	upload("fixture-saved-no-read")
	assertInterfaceAudit(t, store, 2, "input:banner", telegramAuditPartial)
	if id, _, _ := store.LoadMediaFileID(ctx, section); id != "fixture-saved-no-read" {
		t.Fatal("read failure replaced otherwise saved custom image")
	}
	a.store = store
	upload("fixture-failed-send")
	assertInterfaceAudit(t, store, 3, "input:banner", telegramAuditPartial)
	upload("fixture-rejected-photo")
	assertInterfaceAudit(t, store, 4, "input:banner", telegramAuditPartial)
	upload("fixture-transient-fallback")
	assertInterfaceAudit(t, store, 5, "input:banner", telegramAuditPartial)
	if id, _, _ := store.LoadMediaFileID(ctx, section); id != "fixture-transient-fallback" {
		t.Fatal("transient preview fallback changed the uploaded image")
	}
	msg.photoNewID = ""
	upload("fixture-good-banner")
	assertInterfaceAudit(t, store, 6, "input:banner", telegramAuditOK)

	a.store = fixtureBannerAuditStore{Storage: store, failDelete: true}
	a.handleCallback(ctx, cb(admin, "sec:reset:"+section))
	assertInterfaceAudit(t, store, 7, "sec:reset", telegramAuditFailed)
	a.store = store
	a.handleCallback(ctx, cb(admin, "sec:reset:"+section))
	assertInterfaceAudit(t, store, 8, "sec:reset", telegramAuditOK)
}
