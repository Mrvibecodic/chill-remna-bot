package app

import (
	"context"
	"errors"
	"remnabot/internal/model"
	"strconv"
	"strings"
)

func (a *App) AdminWebAccessMode() string { return a.accessMode() }

// AdminWebRefAccess — вход по реферальной ссылке в режиме «по приглашениям»
// и включена ли сама рефералка (без неё настройка не действует).
func (a *App) AdminWebRefAccess() (on, referral bool) {
	return a.refAccessOn(), a.referralCfg().Enabled
}

func (a *App) AdminWebSetRefAccess(ctx context.Context, on bool) error {
	return a.setRefAccess(ctx, on)
}
func (a *App) AdminWebSetAccessMode(ctx context.Context, mode string, keep bool) (int64, error) {
	if mode != model.AccessPublic && mode != model.AccessInvite && mode != model.AccessWhitelist {
		return 0, errors.New("invalid mode")
	}
	a.mu.Lock()
	ready := a.botCfg != nil && a.store != nil
	a.mu.Unlock()
	if !ready {
		return 0, errors.New("storage unavailable")
	}
	return a.setAccessModeCore(ctx, mode, keep)
}

func (a *App) AdminWebWhitelistAdd(ctx context.Context, raw string) (int, error) {
	count, skipped, err := a.addWhitelistIDs(ctx, raw)
	if count > 0 && (err != nil || skipped > 0) {
		return count, errors.Join(model.ErrWhitelistPartial, err)
	}
	if count == 0 && err == nil {
		return 0, errors.New("no usable IDs")
	}
	return count, err
}

func (a *App) addWhitelistIDs(ctx context.Context, raw string) (count, skipped int, err error) {
	st := a.storeRef()
	if st == nil {
		return 0, 0, errors.New("storage unavailable")
	}
	if len(raw) > 8192 {
		return 0, 0, errors.New("input too long")
	}
	fields := strings.Fields(strings.NewReplacer(",", " ", "\n", " ", ";", " ").Replace(raw))
	for _, f := range fields {
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil || id == 0 {
			skipped++
			continue
		}
		u, err := st.GetUser(ctx, id)
		if err != nil {
			return count, skipped, err
		}
		if u != nil {
			err = st.SetWhitelisted(ctx, id, true)
		} else {
			err = st.AddWhitelistID(ctx, id)
		}
		if err != nil {
			return count, skipped, err
		}
		count++
	}
	return count, skipped, nil
}
func (a *App) AdminWebWhitelist(ctx context.Context, page int) ([]model.AdminWebUser, []string, int, error) {
	if page < 0 || page > 100000 {
		return nil, nil, 0, errors.New("invalid page")
	}
	st := a.storeRef()
	if st == nil {
		return nil, nil, 0, errors.New("storage unavailable")
	}
	users, total, err := st.ListWhitelistedUsers(ctx, 20, page*20)
	if err != nil {
		return nil, nil, 0, err
	}
	ids, err := st.ListWhitelistIDs(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	out := make([]model.AdminWebUser, 0, len(users))
	for _, u := range users {
		out = append(out, model.AdminWebUser{ID: strconv.FormatInt(u.TelegramID, 10), Username: u.Username, Name: u.FirstName, Blocked: u.Blocked, SubscriptionExpires: u.SubExpireAt})
	}
	pending := make([]string, 0, len(ids))
	for _, id := range ids {
		pending = append(pending, strconv.FormatInt(id, 10))
	}
	return out, pending, total, nil
}
func (a *App) AdminWebWhitelistClear(ctx context.Context) (int64, error) {
	st := a.storeRef()
	if st == nil {
		return 0, errors.New("storage unavailable")
	}
	n, err := st.ClearWhitelistAll(ctx)
	if err != nil {
		return 0, err
	}
	m, err := st.ClearWhitelistIDs(ctx)
	if err != nil && n > 0 {
		return n + m, errors.Join(model.ErrWhitelistPartial, err)
	}
	return n + m, err
}
func (a *App) AdminWebWhitelistRemoveID(ctx context.Context, id int64) error {
	if id == 0 {
		return errors.New("invalid id")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	pending, err := st.IsWhitelistID(ctx, id)
	if err != nil {
		return err
	}
	if err := st.RemoveWhitelistID(ctx, id); err != nil {
		return err
	}
	err = st.SetWhitelisted(ctx, id, false)
	if err != nil && pending {
		return errors.Join(model.ErrWhitelistPartial, err)
	}
	return err
}

func (a *App) AdminWebInvites(ctx context.Context) ([]model.Invite, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	return st.ListInvites(ctx)
}
func (a *App) AdminWebCreateInvite(ctx context.Context, days, uses int, note string) (model.Invite, string, error) {
	inv, err := a.createInviteNote(ctx, days, uses, note)
	if err != nil {
		return model.Invite{}, "", err
	}
	return *inv, a.inviteLink(ctx, inv.Code), nil
}
func (a *App) AdminWebEditInvite(ctx context.Context, code, action string) error {
	return a.editInviteCore(ctx, code, action)
}
func (a *App) AdminWebInviteUses(ctx context.Context, code string, page int) ([]model.InviteUse, int, error) {
	if code == "" || len(code) > 128 || page < 0 || page > 100000 {
		return nil, 0, errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	return st.InviteUses(ctx, code, 10, page*10)
}
