package app

import (
	"context"
	"sync/atomic"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
)

func (a *App) interfaceConfigSaved(ctx context.Context, chatID int64, err error) {
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.notify(ctx, chatID, i18n.T(a.lang(chatID), "adminweb.save_failed"))
	}
}

// Telegram delivers photos and documents outside the text-input router.
// Start auditing only when a recognised admin editor takes the media.
func (a *App) beginInterfaceMediaAudit(ctx context.Context, m *models.Message, action string) (context.Context, func()) {
	if a.cfg == nil || m.From == nil || m.From.ID != a.cfg.AdminID || m.Chat.Type != models.ChatTypePrivate {
		return ctx, func() {}
	}
	var status atomic.Int32
	return context.WithValue(ctx, telegramAuditStatusKey{}, &status), func() {
		a.auditTelegramInputResult(ctx, action, int(status.Load()))
	}
}
