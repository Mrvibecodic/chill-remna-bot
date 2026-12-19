package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebContacts() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return "", ""
	}
	return a.botCfg.Contact.GroupURL, a.botCfg.Contact.SupportURL
}

func (a *App) AdminWebSetContacts(ctx context.Context, group, support string) error {
	normalize := func(v string) (string, bool) {
		v = strings.TrimSpace(v)
		if v == "-" || v == "—" {
			v = ""
		}
		return normalizeContactURL(v)
	}
	g, ok := normalize(group)
	if !ok {
		return errors.New("invalid group")
	}
	s, ok := normalize(support)
	if !ok {
		return errors.New("invalid support")
	}
	return a.editContacts(ctx, func(cfg *model.BotConfig) {
		cfg.Contact.GroupURL, cfg.Contact.SupportURL = g, s
	})
}

func (a *App) editContacts(ctx context.Context, edit func(*model.BotConfig)) error {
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
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	edit(cfg)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Contact = cfg.Contact
	return nil
}
