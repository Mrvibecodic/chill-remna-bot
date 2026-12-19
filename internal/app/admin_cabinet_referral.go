package app

import (
	"context"
	"errors"
	"strconv"

	"remnabot/internal/model"
)

func (a *App) AdminWebReferral() model.ReferralConfig { return a.referralCfg() }

func (a *App) AdminWebSetReferral(ctx context.Context, next model.ReferralConfig) error {
	if (next.BonusKind != model.ReferralBonusBalance && next.BonusKind != model.ReferralBonusDays) ||
		(next.InviteeKind != "" && next.InviteeKind != model.ReferralBonusBalance && next.InviteeKind != model.ReferralBonusDays) ||
		next.BonusValue < 0 || next.InviteeValue < 0 || next.Percent < 0 || next.Percent > 100 {
		return errors.New("invalid referral settings")
	}
	next.Init = true
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("storage unavailable")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.Referral = next
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Referral = next
	return nil
}

// referralTopSize — сколько пригласивших показывает топ.
const referralTopSize = 50

// AdminWebReferralTop — лучшие пригласившие по приглашённым, оплатившим или
// заработанному.
func (a *App) AdminWebReferralTop(ctx context.Context, order string) ([]model.AdminWebReferralTopRow, error) {
	switch order {
	case model.ReferralTopInvited, model.ReferralTopPaid, model.ReferralTopEarned:
	default:
		return nil, errors.New("invalid order")
	}
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	rows, err := st.ReferralTop(ctx, order, referralTopSize)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].TelegramID
	}
	ref := a.userRefs(ctx, st, ids)
	out := make([]model.AdminWebReferralTopRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.AdminWebReferralTopRow{ID: strconv.FormatInt(r.TelegramID, 10), Username: r.Username, Name: r.FirstName, Email: ref(r.TelegramID).Email,
			Invited: r.Invited, Paid: r.Paid, Earned: kopecksToRub(r.Earned)})
	}
	return out, nil
}
