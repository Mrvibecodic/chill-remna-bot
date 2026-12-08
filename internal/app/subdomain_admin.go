package app

import (
	"context"
	"errors"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"
	"golang.org/x/net/idna"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// showSubdomain рисует экран домена подписки. note — итог последнего действия:
// отдельным сообщением его затёрла бы перерисовка экрана.
func (a *App) showSubdomain(ctx context.Context, chatID int64, note string) {
	lang := a.lang(chatID)
	cur := a.subOverride()
	statusKey := "subdomain.off"
	if cur != "" {
		statusKey = "subdomain.on"
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "subdomain.btn_change"), "subd:edit")},
	}
	if cur != "" {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "subdomain.btn_clear"), "subd:clear"),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), "menu:panelauth"),
		btn(i18n.T(lang, "btn.home"), "menu:home"),
	})

	display := i18n.T(lang, "admin.none")
	if cur != "" {
		display = html.EscapeString(cur)
	}
	text := i18n.T(lang, "subdomain.title", i18n.T(lang, statusKey), display)
	if note != "" {
		text = note + "\n\n" + text
	}
	a.sendSysKB(ctx, chatID, text, rows)
}

func (a *App) askSubdomain(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.getUI(chatID).adminInput = "subdomain"
	a.getUI(chatID).priceMonths = 0
	a.sendKB(ctx, chatID, i18n.T(lang, "subdomain.ask"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.cancel"), "subd:cancel")},
	})
}

// subHostRe — имя хоста с необязательным портом. Домен подставляется в ссылку
// подписки как есть, так что мусор здесь ломал бы ссылки всем пользователям.
var subHostRe = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*(:([1-9][0-9]{0,4}))?$`)
var errInvalidSubdomain = errors.New("invalid subscription domain")

// asciiHost переводит кириллический домен в punycode (порт сохраняется):
// ссылка подписки уходит в клиенты, которые IDN сами не понимают.
func asciiHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	name, port := h, ""
	if i := strings.LastIndex(h, ":"); i >= 0 {
		name, port = h[:i], h[i:]
	}
	name = strings.TrimSuffix(name, ".")
	if a, err := idna.Lookup.ToASCII(name); err == nil {
		name = a
	}
	return name + port
}

// validPort — порт после двоеточия, если он есть, в пределах 1–65535.
func validPort(host string) bool {
	i := strings.LastIndex(host, ":")
	if i < 0 {
		return true
	}
	n, err := strconv.Atoi(host[i+1:])
	return err == nil && n >= 1 && n <= 65535
}

func (a *App) setSubdomain(ctx context.Context, chatID int64, raw string) {
	lang := a.lang(chatID)
	a.getUI(chatID).adminInput = ""
	if err := a.AdminWebSetSubdomain(ctx, raw); err != nil {
		note := i18n.T(lang, "panelauth.save_fail", shortErr(err))
		if errors.Is(err, errInvalidSubdomain) {
			note = i18n.T(lang, "subdomain.bad")
		}
		a.showSubdomain(ctx, chatID, note)
		return
	}
	a.showSubdomain(ctx, chatID, "")
}

func (a *App) AdminWebSetSubdomain(ctx context.Context, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "-" || raw == "—" {
		raw = ""
	}

	host := asciiHost(extractHost(raw))
	if raw != "" && (len(host) > 253 || !subHostRe.MatchString(host) || !validPort(host)) {
		return errInvalidSubdomain
	}
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("configuration unavailable")
	}
	data, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(data)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.SubscriptionDomain = host
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.SubscriptionDomain = host
	return nil
}

func (a *App) onSubdomain(ctx context.Context, chatID int64, val string) {
	switch val {
	case "edit":
		a.askSubdomain(ctx, chatID)
	case "clear":
		a.setSubdomain(ctx, chatID, "")
	case "cancel":
		a.getUI(chatID).adminInput = ""
		a.showSubdomain(ctx, chatID, "")
	}
}
