package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/storage"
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
	now := time.Now().In(displayTZ)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, displayTZ)
	week := today.AddDate(0, 0, -6)
	var expiring []model.AdminExpiringUser
	var expiringAt []time.Time
	if err := eachUser(ctx, st, "", func(u *model.User) {
		r := states.of(a, u)
		if at, ok := parseStamp(u.CreatedAt); ok {
			count(&out.NewToday, !at.Before(today))
			count(&out.New7, !at.Before(week))
		}
		if r.expiring {
			expiring = append(expiring, model.AdminExpiringUser{User: model.AdminUserRef{ID: strconv.FormatInt(u.TelegramID, 10)}, Expires: u.SubExpireAt})
			expiringAt = append(expiringAt, r.expires)
		}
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
	out.ExpiringSoon = a.soonest(ctx, st, expiring, expiringAt, 5)
	a.dashboardSignals(ctx, st, &out.AdminDashboardExtra)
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

// soonest — до limit пользователей, у кого подписка кончится раньше всех, с именами.
func (a *App) soonest(ctx context.Context, st storage.Storage, users []model.AdminExpiringUser, at []time.Time, limit int) []model.AdminExpiringUser {
	order := make([]int, len(users))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return at[x].Compare(at[y]) })
	order = order[:min(len(order), limit)]
	ids := make([]int64, 0, len(order))
	for _, i := range order {
		if id, err := strconv.ParseInt(users[i].User.ID, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	ref := a.userRefs(ctx, st, ids)
	out := make([]model.AdminExpiringUser, 0, len(order))
	for _, i := range order {
		id, _ := strconv.ParseInt(users[i].User.ID, 10, 64)
		out = append(out, model.AdminExpiringUser{User: ref(id), Expires: users[i].Expires})
	}
	return out
}

// dashboardSignals — что ещё может требовать внимания: неудачные
// автоплатежи, ошибки платежей за сутки, бэкап, обновление.
func (a *App) dashboardSignals(ctx context.Context, st storage.Storage, out *model.AdminDashboardExtra) {
	if list, err := st.ListAutoPay(ctx); err == nil {
		for _, ap := range list {
			if ap.Enabled && ap.Fails > 0 {
				out.AutoPayFailed++
			}
		}
	}
	if _, total, err := a.paymentErrorRows(ctx, 1, 1); err == nil {
		out.PayErrors24h = int(total)
	}
	bc := a.backupCfg()
	out.BackupHours, out.BackupLastAt = bc.Hours, bc.LastAt
	a.mu.Lock()
	if a.botCfg != nil {
		u := a.botCfg.UpdateCheck
		// Проверку должна была сделать работающая сборка: после обновления
		// LastSeenAt до следующей проверки указывает на старую сборку.
		out.UpdateAvailable = u.Enabled && u.LastSeenAt != "" && a.cfg != nil && matchSHA(u.SeenFrom, a.cfg.Commit) && !matchSHA(u.LastSeenAt, a.cfg.Commit)
	}
	a.mu.Unlock()
}
