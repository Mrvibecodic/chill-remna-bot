package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) AdminWebStars() bool { return a.starsConfig().Enabled }

func (a *App) editStarsEnabled(ctx context.Context, edit func(bool) bool) error {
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
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.Stars.Enabled = edit(cfg.Stars.Enabled)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Stars.Enabled = cfg.Stars.Enabled
	return nil
}

func (a *App) AdminWebSetStars(ctx context.Context, enabled bool) error {
	return a.editStarsEnabled(ctx, func(bool) bool { return enabled })
}
