package app

import (
	"context"
	"errors"
	"slices"

	"remnabot/internal/model"
)

func (a *App) AdminWebTrial() model.TrialConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.TrialConfig{}
	}
	t := a.botCfg.Trial
	t.InternalSquads = append([]string(nil), t.InternalSquads...)
	return t
}

func (a *App) AdminWebSquads(ctx context.Context) model.AdminWebSquads {
	l := a.liveSquads(ctx)
	return model.AdminWebSquads{Internal: l.Int, External: l.Ext, InternalKnown: l.IntKnown, ExternalKnown: l.ExtKnown}
}

func (a *App) AdminWebSetTrialSquads(ctx context.Context, internal []string, external string) error {
	live := a.liveSquads(ctx)
	if !live.IntKnown || !live.ExtKnown {
		return errors.New("panel squads unavailable")
	}
	seen := map[string]bool{}
	for _, id := range internal {
		if _, ok := live.Int[id]; !ok || seen[id] {
			return errors.New("invalid squad")
		}
		seen[id] = true
	}
	if external != "" {
		if _, ok := live.Ext[external]; !ok {
			return errors.New("invalid squad")
		}
	}
	return a.saveAdminTrial(ctx, func(trial *model.TrialConfig) {
		trial.InternalSquads = slices.Clone(internal)
		trial.ExternalSquadUUID = external
	})
}

func (a *App) AdminWebSetTrial(ctx context.Context, t model.TrialConfig) error {
	if t.Days < 0 || t.TrafficGB < 0 || t.DeviceLimit < 0 || t.ResetUnusedPct < 0 || t.ResetUnusedPct > 99 || t.ResetUnusedMax < 0 || t.ResetUnusedMax > 10 || (t.Strategy != "" && !model.ValidStrategy(t.Strategy)) {
		return errors.New("invalid trial")
	}
	if t.ResetUnused && t.ResetUnusedMax == 0 {
		return errors.New("reset limit required")
	}
	return a.saveAdminTrial(ctx, func(trial *model.TrialConfig) {
		// Squads are edited separately and never accepted from this form.
		t.InternalSquads = trial.InternalSquads
		t.ExternalSquadUUID = trial.ExternalSquadUUID
		*trial = t
	})
}

func (a *App) AdminWebSetTrialQuick(ctx context.Context, days, trafficGB, deviceLimit int) error {
	if days < 1 || days > 30 || trafficGB < 0 || deviceLimit < 0 {
		return errors.New("invalid quick trial settings")
	}
	return a.saveTrialQuick(ctx, days, trafficGB, deviceLimit)
}

func (a *App) saveTrialQuick(ctx context.Context, days, trafficGB, deviceLimit int) error {
	return a.saveAdminTrial(ctx, func(trial *model.TrialConfig) {
		trial.Days = days
		trial.TrafficGB = trafficGB
		trial.DeviceLimit = deviceLimit
		trial.Enabled = true
	})
}

func (a *App) saveAdminTrial(ctx context.Context, change func(*model.TrialConfig)) error {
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
	change(&cfg.Trial)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Trial = cfg.Trial
	return nil
}
