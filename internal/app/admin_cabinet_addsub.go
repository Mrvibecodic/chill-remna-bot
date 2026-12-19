package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebAddSub() model.AddSubConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AddSubConfig{}
	}
	c := a.botCfg.AddSub
	c.InternalSquads = slices.Clone(c.InternalSquads)
	return c
}

func (a *App) AdminWebAddSubSyncing() bool { return a.addSubSyncing.Load() }

func (a *App) AdminWebStartAddSubSync(ctx context.Context, onlyExisting bool) error {
	_, id := a.AdminCabinetAccess()
	if id == 0 || !a.startAddSubBackfill(ctx, id, onlyExisting, "web") {
		return errors.New("sync unavailable or already running")
	}
	return nil
}

func (a *App) AdminWebSetAddSub(ctx context.Context, enabled bool, traffic int, name, description string, squads []string) error {
	name = firstLine(strings.TrimSpace(name))
	description = strings.TrimSpace(description)
	if traffic < 0 || traffic > addSubMaxGB || len([]rune(name)) > planFieldLimit("plan_addsub_name") || len([]rune(description)) > planFieldLimit("plan_addsub_desc") {
		return errors.New("invalid settings")
	}
	if squads != nil {
		live := a.liveSquads(ctx)
		if !live.IntKnown {
			return errors.New("panel unavailable")
		}
		seen := map[string]bool{}
		for _, id := range squads {
			if _, ok := live.Int[id]; !ok || seen[id] {
				return errors.New("invalid squad")
			}
			seen[id] = true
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
	cfg.AddSub.Enabled = enabled
	cfg.AddSub.Init = true
	cfg.AddSub.TrafficGB = traffic
	cfg.AddSub.Name = name
	cfg.AddSub.Description = description
	if squads != nil {
		cfg.AddSub.InternalSquads = slices.Clone(squads)
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.AddSub = cfg.AddSub
	return nil
}
