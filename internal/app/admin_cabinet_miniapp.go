package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) AdminWebMiniApp() (model.AdminWebMiniApp, error) {
	a.mu.Lock()
	if a.botCfg == nil {
		a.mu.Unlock()
		return model.AdminWebMiniApp{}, errors.New("configuration unavailable")
	}
	enabled := a.botCfg.MiniApp.Enabled
	a.mu.Unlock()
	return model.AdminWebMiniApp{Enabled: enabled, URL: a.miniAppURL()}, nil
}

func (a *App) editMiniApp(ctx context.Context, edit func(*model.MiniAppConfig)) error {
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
	edit(&cfg.MiniApp)
	cfg.MiniApp.Init = true
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.MiniApp = cfg.MiniApp
	return nil
}

func (a *App) AdminWebSetMiniApp(ctx context.Context, enabled bool) error {
	return a.editMiniApp(ctx, func(c *model.MiniAppConfig) { c.Enabled = enabled })
}
