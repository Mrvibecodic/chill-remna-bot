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
	// Разбивка — по срокам, сохранённым ботом, а не по списку панели.
	states, err := a.userStates(ctx, st)
	if err != nil {
		return out, err
	}
	out.AccessClosed = states.closed
	out.GraceEnabled = a.graceCfg().Enabled
	count := func(n *int, on bool) {
		if on {
			*n++
		}
	}
	if err := eachUser(ctx, st, "", func(u *model.User) {
		r := states.of(a, u)
		out.Users++
		count(&out.ActiveCached, r.active)
		count(&out.TrialCached, r.trial)
		count(&out.Expiring, r.expiring)
		count(&out.Blocked, r.blocked)
		count(&out.Pending, r.pending)
		count(&out.Grace, r.grace)
		count(&out.NoSub, r.noSub)
	}); err != nil {
		return out, err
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
func (a *App) dashboardPending(u *model.User) bool {
	if u.TelegramID == a.cfg.AdminID {
		return false
	}
	if u.TelegramID < 0 {
		return !u.WebApproved && !u.WebDenied
	}
	return !u.Whitelisted
}
