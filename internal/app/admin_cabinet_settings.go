package app

import (
	"context"
	"errors"
	"html"
	"regexp"
	"strings"

	"github.com/go-telegram/bot/models"
	"golang.org/x/crypto/bcrypt"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// errAdminPasswordOnly — вход по паролю нельзя выключить: другого входа нет.
var errAdminPasswordOnly = errors.New("сначала включите вход через Telegram новым способом")

var adminCabinetLoginPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,64}$`)

// AdminCabinetAccess returns a snapshot for the separate administrative web
// authentication mechanism. Never expose this value to an HTTP response.
func (a *App) AdminCabinetAccess() (model.AdminCabinetConfig, int64) {
	if a.restoring.Load() {
		return model.AdminCabinetConfig{}, 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.adminCabinetConfigLocked()
}

// AdminWebDatabaseProgressAccess permits only the database status handler to
// validate an existing session during migration. A backup restore can replace
// the access settings, so it continues to deny even status access.
func (a *App) AdminWebDatabaseProgressAccess() (model.AdminCabinetConfig, int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.restoring.Load() {
		switch a.webDatabaseStage {
		case "waiting", "checking_panel", "provisioning", "copying":
		default:
			return model.AdminCabinetConfig{}, 0
		}
	}
	return a.adminCabinetConfigLocked()
}

func (a *App) adminCabinetConfigLocked() (model.AdminCabinetConfig, int64) {
	if a.botCfg == nil || a.cfg == nil {
		return model.AdminCabinetConfig{}, 0
	}
	return a.botCfg.AdminCabinet, a.cfg.AdminID
}

func (a *App) AdminWebSessionEpoch() uint64 { return a.adminRestoreEpoch.Load() }

// editAdminCabinet serializes writes with the existing configuration save path.
// The candidate is published in memory only after persistent storage succeeds.
func (a *App) editAdminCabinet(ctx context.Context, edit func(*model.AdminCabinetConfig) error) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	if a.botCfg == nil || a.store == nil {
		a.mu.Unlock()
		return errors.New("бот не настроен")
	}
	st := a.store
	raw, err := a.botCfg.SnapshotJSON()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("не удалось прочитать настройки")
	}
	if err := edit(&cfg.AdminCabinet); err != nil {
		return err
	}
	cfg.AdminCabinet.SessionVersion++
	if err := st.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.mu.Lock()
	a.botCfg.AdminCabinet = cfg.AdminCabinet
	a.mu.Unlock()
	return nil
}

func (a *App) showAdminCabinetSettings(ctx context.Context, chatID int64, note string) {
	cfg, adminID := a.AdminCabinetAccess()
	if chatID != adminID || adminID == 0 {
		return
	}
	lang := a.lang(chatID)
	on := func(b bool) string {
		if b {
			return "✅"
		}
		return "❌"
	}
	text := i18n.T(lang, "adminweb.status", on(cfg.Enabled), on(cfg.Telegram), on(!cfg.PasswordOff), on(cfg.Login != ""), on(cfg.PasswordHash != ""))
	a.mu.Lock()
	base := ""
	if a.botCfg != nil {
		base = a.botCfg.Webhook.PublicBaseURL
		if base == "" && a.botCfg.Webhook.Domain != "" {
			base = "https://" + a.botCfg.Webhook.Domain
		}
	}
	a.mu.Unlock()
	text += "\n\n" + html.EscapeString(normalizeBaseURL(base)+cfg.PagePath())
	if note != "" {
		text += "\n\n" + note
	}
	a.sendKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "adminweb.access", on(cfg.Enabled)), "menu:adminwebtoggle"), btn(i18n.T(lang, "adminweb.telegram", on(cfg.Telegram)), "menu:adminwebtg")},
		{btn(i18n.T(lang, "adminweb.password_login", on(!cfg.PasswordOff)), "menu:adminwebpwd")},
		{btn(i18n.T(lang, "adminweb.set_login"), "menu:adminweblogin"), btn(i18n.T(lang, "adminweb.set_password"), "menu:adminwebpass")},
		{btn(i18n.T(lang, "adminweb.set_path"), "menu:adminwebpath")},
		{btn(i18n.T(lang, "adminweb.revoke"), "menu:adminweblogout")},
		{btn(i18n.T(lang, "btn.back"), "menu:system")},
	})
}

func (a *App) adminCabinetAction(ctx context.Context, chatID int64, action string) {
	_, adminID := a.AdminCabinetAccess()
	if chatID != adminID || adminID == 0 {
		return
	}
	lang := a.lang(chatID)
	if action == "login" || action == "pass" || action == "path" {
		a.getUI(chatID).adminInput = "adminweb_" + action
		prompt := "adminweb.ask_login"
		switch action {
		case "pass":
			prompt = "adminweb.ask_password"
		case "path":
			prompt = "adminweb.ask_path"
		}
		a.askInput(ctx, chatID, i18n.T(lang, prompt), "menu:adminweb")
		return
	}
	err := a.editAdminCabinet(ctx, func(c *model.AdminCabinetConfig) error {
		switch action {
		case "toggle":
			if !c.Enabled && !c.Telegram && !c.PasswordLogin() {
				return errors.New("сначала задайте логин и пароль или включите Telegram")
			}
			c.Enabled = !c.Enabled
		case "tg":
			c.Telegram = !c.Telegram
			// Последний способ входа выключен — выключаем и доступ, иначе
			// экран показывал бы «Доступ ✅» при кабинете, куда не войти.
			if !c.Telegram && !c.PasswordLogin() {
				c.Enabled = false
			}
		case "pwd":
			// Прежний виджет Telegram в админке кнопку не показывает: без
			// нового способа страница входа осталась бы пустой.
			if !c.PasswordOff && (!c.Telegram || !a.CabinetTGLoginNew()) {
				return errAdminPasswordOnly
			}
			c.PasswordOff = !c.PasswordOff
		case "logout":
		default:
			return errors.New("неизвестное действие")
		}
		return nil
	})
	setTelegramAuditError(ctx, err)
	note := "adminweb.saved"
	if err != nil {
		note = "adminweb.save_failed"
	}
	if errors.Is(err, errAdminPasswordOnly) {
		note = "adminweb.password_only"
	}
	a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, note))
}

func (a *App) setAdminCabinetCredential(ctx context.Context, chatID int64, kind, text string) {
	if a.cfg == nil || chatID == 0 || chatID != a.cfg.AdminID {
		return
	}
	lang := a.lang(chatID)
	value := strings.TrimSpace(text)
	if kind == "adminweb_login" && !adminCabinetLoginPattern.MatchString(value) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, "adminweb.invalid_login"))
		return
	}
	if kind == "adminweb_pass" {
		if len(value) < 12 || len(value) > 72 || strings.ContainsRune(value, 0) {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, "adminweb.invalid_password"))
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.DefaultCost)
		if err != nil {
			setTelegramAuditError(ctx, err)
			a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, "adminweb.password_save_failed"))
			return
		}
		value = string(hash)
	}
	err := a.editAdminCabinet(ctx, func(c *model.AdminCabinetConfig) error {
		if kind == "adminweb_login" {
			c.Login = value
		} else if kind == "adminweb_pass" {
			c.PasswordHash = value
		} else {
			return errors.New("неизвестное поле")
		}
		return nil
	})
	setTelegramAuditError(ctx, err)
	note := "adminweb.saved"
	if err != nil {
		note = "adminweb.save_failed"
	}
	a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, note))
}

// setAdminCabinetPath меняет путь страницы кабинета. «-» возвращает путь по
// умолчанию. Сессии отзываются, как при любой правке входа.
func (a *App) setAdminCabinetPath(ctx context.Context, chatID int64, text string) {
	if a.cfg == nil || chatID == 0 || chatID != a.cfg.AdminID {
		return
	}
	lang := a.lang(chatID)
	cabinet := a.CabinetPath()
	value, ok := "", true
	if raw := strings.TrimSpace(text); raw != "-" {
		value, ok = model.NormalizeAdminCabinetPath(raw, cabinet)
	}
	if !ok {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, "adminweb.invalid_path", html.EscapeString(cabinet)))
		return
	}
	err := a.editAdminCabinet(ctx, func(c *model.AdminCabinetConfig) error {
		c.Path = value
		return nil
	})
	setTelegramAuditError(ctx, err)
	note := "adminweb.saved"
	if err != nil {
		note = "adminweb.save_failed"
	}
	a.showAdminCabinetSettings(ctx, chatID, i18n.T(lang, note))
}
