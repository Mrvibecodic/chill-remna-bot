package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebMoyNalog() model.AdminWebMoyNalog {
	c := a.moynalogCfg()
	return model.AdminWebMoyNalog{Enabled: c.Enabled, Login: c.Login, PasswordSet: c.Password != "", ServiceName: c.ServiceName}
}

func (a *App) editMoyNalog(ctx context.Context, edit func(*model.MoyNalogConfig)) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	if a.botCfg == nil || a.store == nil {
		a.mu.Unlock()
		return errors.New("configuration unavailable")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		a.mu.Unlock()
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		a.mu.Unlock()
		return errors.New("configuration unavailable")
	}
	edit(&cfg.MoyNalog)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		a.mu.Unlock()
		return err
	}
	a.botCfg.MoyNalog = cfg.MoyNalog
	a.mu.Unlock()
	a.mnMu.Lock()
	a.mnClient = nil
	a.mnKey = ""
	a.mnMu.Unlock()
	return nil
}

func (a *App) AdminWebSetMoyNalog(ctx context.Context, enabled bool, login, name string, password *string) error {
	login, name = strings.TrimSpace(login), strings.TrimSpace(name)
	if len(login) > 512 || len(name) > 1024 || (password != nil && len(*password) > 1024) {
		return errors.New("invalid settings")
	}
	return a.editMoyNalog(ctx, func(c *model.MoyNalogConfig) {
		c.Enabled, c.Login, c.ServiceName = enabled, login, name
		if password != nil {
			c.Password = strings.TrimSpace(*password)
		}
	})
}
