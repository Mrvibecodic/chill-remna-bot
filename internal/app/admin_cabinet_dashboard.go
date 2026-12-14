package app

import (
	"context"
	"errors"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebDashboard(ctx context.Context) (model.AdminWebDashboard, error) {
	var out model.AdminWebDashboard
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	// These are cached bot records, not an authoritative panel inventory.
	const batch = 500
	now := time.Now()
	out.AccessClosed = a.accessMode() != model.AccessPublic
	out.GraceEnabled = a.graceCfg().Enabled
	inGrace := map[int64]bool{}
	if graces, err := st.ListGraces(ctx); err == nil {
		for i := range graces {
			if graces[i].Active() {
				inGrace[graces[i].TelegramID] = true
			}
		}
	}
	for offset := 0; ; offset += batch {
		users, total, err := st.ListUsers(ctx, batch, offset)
		if err != nil {
			return out, err
		}
		out.Users = total
		for _, u := range users {
			active := false
			if t, ok := parseStamp(u.SubExpireAt); ok && t.After(now) {
				active = true
				out.ActiveCached++
				if u.NotifyKind == "trial" {
					out.TrialCached++
				}
			}
			switch {
			case u.Blocked:
				out.Blocked++
			case out.AccessClosed && a.dashboardPending(u):
				out.Pending++
			case !active && inGrace[u.TelegramID]:
				out.Grace++
			case !active:
				out.NoSub++
			}
		}
		if len(users) < batch || offset+len(users) >= total {
			break
		}
	}
	out.Panel = "not_configured"
	if panel := a.panelClient(); panel != nil {
		out.Panel = "unavailable"
		healthCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := panel.Health(healthCtx)
		cancel()
		if err == nil {
			out.Panel = "available"
		}
	}
	return out, nil
}

// dashboardPending — пользователь закрытого бота без доступа: Telegram-аккаунт
// не в белом списке (ID, добавленные заранее, при регистрации переносятся в
// флаг), e-mail-аккаунт кабинета ещё не одобрен и не отклонён. Админ доступ
// имеет всегда.
func (a *App) dashboardPending(u model.User) bool {
	if u.TelegramID == a.cfg.AdminID {
		return false
	}
	if u.TelegramID < 0 {
		return !u.WebApproved && !u.WebDenied
	}
	return !u.Whitelisted
}
