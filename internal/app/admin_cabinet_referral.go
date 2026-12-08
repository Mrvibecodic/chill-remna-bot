package app

import (
	"context"
	"errors"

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
