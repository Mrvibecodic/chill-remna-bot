package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebEmojis() []model.AdminWebEmoji {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]model.AdminWebEmoji, 0, len(botEmojis))
	for _, e := range botEmojis {
		item := model.AdminWebEmoji{Emoji: e.E, Use: e.Use}
		if a.cfg != nil {
			item.DefaultID = a.cfg.PremiumEmoji[e.E]
		}
		if a.botCfg != nil {
			item.ID = a.botCfg.PremiumEmoji[e.E]
		}
		out = append(out, item)
	}
	return out
}

// An empty ID removes the saved override and exposes any environment default.
func (a *App) AdminWebSetEmoji(ctx context.Context, target, id string) error {
	valid := false
	for _, e := range botEmojis {
		if e.E == target {
			valid = true
			break
		}
	}
	id = strings.TrimSpace(id)
	if !valid || len(id) > 32 {
		return errors.New("invalid emoji")
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return errors.New("invalid custom emoji ID")
		}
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
	if cfg.PremiumEmoji == nil {
		cfg.PremiumEmoji = make(map[string]string)
	}
	if id == "" {
		delete(cfg.PremiumEmoji, target)
	} else {
		cfg.PremiumEmoji[target] = id
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.PremiumEmoji = cfg.PremiumEmoji
	return nil
}
