package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

func (a *App) AdminWebPanelUserSearch(ctx context.Context, query string) (model.AdminPanelSearchResult, error) {
	var out model.AdminPanelSearchResult
	query = strings.TrimPrefix(strings.TrimSpace(query), "@")
	if query == "" || len(query) > 200 || a.storeRef() == nil {
		return out, errors.New("invalid query")
	}
	panel := a.panelClient()
	if panel == nil {
		return out, errors.New("panel unavailable")
	}
	var pu *remnawave.PanelUser
	var err error
	if id, parseErr := strconv.ParseInt(query, 10, 64); parseErr == nil && id != 0 {
		pu, err = panel.FindByTelegramID(ctx, id)
	} else {
		pu, err = panel.FindByUsername(ctx, query)
	}
	if err != nil {
		return out, err
	}
	if pu == nil {
		return out, nil
	}
	out.Found, out.Username = true, pu.Username
	if pu.TelegramID != 0 {
		out.UserID = strconv.FormatInt(pu.TelegramID, 10)
		u, err := a.storeRef().GetUser(ctx, pu.TelegramID)
		if err != nil {
			return model.AdminPanelSearchResult{}, err
		}
		out.InBot = u != nil
	}
	switch {
	case pu.Tag == remnawave.BotTagAdd:
		out.Kind = "addon"
	case pu.TelegramID == 0:
		out.Kind = "unlinked"
	case out.InBot:
		out.Kind = "existing"
	default:
		out.Kind = "new"
		out.AccessClosed = a.accessMode() != model.AccessPublic && !a.accessGranted(ctx, pu.TelegramID)
	}
	return out, nil
}

func (a *App) AdminWebUserDetail(ctx context.Context, uid int64) (model.AdminWebUserDetail, error) {
	var result model.AdminWebUserDetail
	if uid == 0 {
		return result, errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return result, errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return result, err
	}
	if u == nil {
		return result, errors.New("user not found")
	}
	result.User = model.AdminWebUser{ID: strconv.FormatInt(u.TelegramID, 10), Username: u.Username, Name: u.FirstName, Blocked: u.Blocked,
		SubscriptionExpires: u.SubExpireAt, Trial: u.NotifyKind == "trial"}
	ref := a.userRefs(ctx, st, []int64{uid, u.ReferredBy})
	result.User.Email = ref(uid).Email
	if u.ReferredBy != 0 {
		r := ref(u.ReferredBy)
		result.Referrer = &r
	}
	if result.Referrals, err = st.CountReferrals(ctx, uid); err != nil {
		return result, err
	}
	if result.AutoPay, err = adminUserAutoPay(ctx, st, uid); err != nil {
		return result, err
	}
	g, err := st.GetGrace(ctx, uid)
	if err != nil {
		return result, err
	}
	if g.Active() {
		result.User.GraceUntil, result.PaidUntil = g.GraceUntil, g.PaidExpire
	}
	result.Plan = a.payPlanName(ctx, i18n.ContextLanguage(ctx, a.botLang()), u.Snapshot, map[string]string{})
	result.Traffic = u.Snapshot.IsTraffic()
	result.TrafficBonus = u.TrafficBonus != nil
	result.BlockReason = a.blockReason(ctx, u)
	result.CreatedAt = u.CreatedAt
	result.P2PApproved = u.P2PApproved
	result.WebApproved = u.WebApproved
	result.WebDenied = u.WebDenied
	result.Whitelisted = u.Whitelisted
	if !result.Whitelisted {
		result.Whitelisted, _ = st.IsWhitelistID(ctx, uid)
	}
	adminUserExtras(ctx, st, u, &result)
	result.Balance = kopecksToRub(u.Balance)
	result.BalanceKopecks = strconv.FormatInt(u.Balance, 10)
	if u.RefEarned > 0 {
		result.RefEarned = kopecksToRub(u.RefEarned)
	}
	result.SubscriptionState = "unavailable"
	if panel := a.panelClient(); panel != nil {
		snap, exists, err := panel.SubscriptionSnapshot(ctx, uid)
		if err == nil {
			result.SubscriptionState = "missing"
			if exists {
				result.SubscriptionState = "present"
				result.SubscriptionURL = a.rewriteSub(snap.URL)
				result.SubscriptionExpires = snap.ExpireAt
				result.SubscriptionStatus = snap.Status
				result.TrafficUsedBytes = strconv.FormatInt(snap.TrafficUsed, 10)
				result.TrafficLimitBytes = strconv.FormatInt(snap.TrafficLimit, 10)
				if !snap.NextReset.IsZero() {
					result.TrafficNextReset = snap.NextReset.Format(time.RFC3339)
				}
			}
		}
	}
	return result, nil
}

// adminUserAutoPay — автопродление пользователя; nil — не подключено.
func adminUserAutoPay(ctx context.Context, st storage.Storage, uid int64) (*model.AdminUserAutoPay, error) {
	ap, err := st.GetAutoPay(ctx, uid)
	if err != nil || ap == nil {
		return nil, err
	}
	return &model.AdminUserAutoPay{Enabled: ap.Enabled, Method: ap.Method, Title: ap.Title, Months: ap.Months,
		Amount: strings.TrimSpace(ap.Amount + " " + ap.Currency), LastPayAt: ap.LastPayAt, Fails: ap.Fails, LastError: ap.LastError}, nil
}

func (a *App) AdminWebSetCabinetApproval(ctx context.Context, uid int64, approved bool) error {
	if uid == 0 {
		return errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	if err := st.SetWebDecision(ctx, uid, approved); err != nil {
		return err
	}
	a.cabinetDecisionMade(ctx, uid, approved)
	return nil
}

func (a *App) cabinetDecisionMade(ctx context.Context, uid int64, approved bool) {
	cabNotifyMu.Lock()
	delete(cabNotified, uid)
	cabNotifyMu.Unlock()
	if uid > 0 {
		key := "cabinet.denied"
		if approved {
			key = "cabinet.approved"
		}
		a.notify(ctx, uid, i18n.T(a.lang(uid), key))
	}
}

func (a *App) AdminWebSetWhitelist(ctx context.Context, uid int64, enabled bool) error {
	if uid == 0 {
		return errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	if u == nil {
		return errors.New("user unavailable")
	}
	if err := st.SetWhitelisted(ctx, uid, enabled); err != nil {
		return err
	}
	if !enabled {
		err := st.RemoveWhitelistID(ctx, uid)
		if err != nil && u.Whitelisted {
			return errors.Join(model.ErrWhitelistPartial, err)
		}
		return err
	}
	return nil
}

func (a *App) AdminWebSetP2PApproval(ctx context.Context, uid int64, enabled bool) error {
	return a.setP2PApprovalCore(ctx, uid, enabled)
}

func (a *App) setP2PApprovalCore(ctx context.Context, uid int64, enabled bool) error {
	if uid == 0 {
		return errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	a.thrMu.Lock()
	delete(a.p2pReqNotified, uid)
	a.thrMu.Unlock()
	if err := st.SetP2PApproved(ctx, uid, enabled); err != nil {
		return err
	}
	a.p2pDecisionMade(ctx, uid, enabled)
	return nil
}

func (a *App) p2pDecisionMade(ctx context.Context, uid int64, enabled bool) {
	if enabled && hasChat(uid) {
		a.notify(ctx, uid, i18n.T(a.lang(uid), "p2p.user_approved"))
	}
}

func (a *App) AdminWebDeleteUser(ctx context.Context, uid int64, deleteSub bool) (model.AdminDeleteUserResult, error) {
	if uid == 0 || a.storeRef() == nil {
		return model.AdminDeleteUserResult{}, errors.New("invalid user or unavailable storage")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil {
		return model.AdminDeleteUserResult{}, err
	}
	if u == nil {
		return model.AdminDeleteUserResult{}, errors.New("user not found")
	}
	result, panelErr, userErr := a.deleteUserCore(ctx, uid, deleteSub)
	if panelErr != nil || userErr != nil {
		return result, errors.New("operation partially failed")
	}
	return result, nil
}

func (a *App) AdminWebSetUserAccess(ctx context.Context, uid int64, target string, blocked bool) (model.AdminAccessResult, error) {
	if uid == 0 || (target != "bot" && target != "sub" && target != "both") {
		return model.AdminAccessResult{}, errors.New("invalid access request")
	}
	st := a.storeRef()
	if st == nil {
		return model.AdminAccessResult{}, errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return model.AdminAccessResult{}, err
	}
	if u == nil {
		return model.AdminAccessResult{}, errors.New("user not found")
	}
	prefix := "unblock"
	if blocked {
		prefix = "block"
	}
	result, panelErr := a.setUserAccessCore(ctx, uid, prefix+target, blocked)
	if eff := effMode(prefix, result.BotApplied, result.SubscriptionApplied); eff != "" {
		if blocked {
			a.notifyBlockState(ctx, uid, eff)
		} else {
			a.notifyUnblockState(ctx, uid, eff)
		}
	}
	return result, panelErr
}
