package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) AdminWebBotLanguage() string { return a.botLang() }

func (a *App) AdminWebSetBotLanguage(ctx context.Context, code string) error {
	return a.setBotLangCore(ctx, code)
}

func (a *App) setBotLangCore(ctx context.Context, code string) error {
	if code != "ru" && code != "en" {
		return errors.New("invalid language")
	}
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
	cfg.Language = code
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Language = code
	return nil
}
