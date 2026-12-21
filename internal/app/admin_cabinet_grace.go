package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) AdminWebGrace(ctx context.Context) model.AdminWebGrace {
	out := model.AdminWebGrace{GraceConfig: a.graceCfg()}
	if st := a.storeRef(); st != nil {
		out.Active, _ = st.CountActiveGraces(ctx)
		out.Stats30, out.StatsAll = a.graceStats(ctx, st)
	}
	return out
}

func (a *App) AdminWebSetGrace(ctx context.Context, g model.GraceConfig) error {
	if !g.Valid() {
		return errors.New("invalid grace")
	}
	if g.InternalSquad != "" || g.ExternalSquad != "" {
		live := a.liveSquads(ctx)
		if g.InternalSquad != "" {
			if _, ok := live.Int[g.InternalSquad]; !live.IntKnown || !ok {
				return errors.New("invalid squad")
			}
		}
		if g.ExternalSquad != "" {
			if _, ok := live.Ext[g.ExternalSquad]; !live.ExtKnown || !ok {
				return errors.New("invalid squad")
			}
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
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	g.Init = true
	cfg.Grace = g
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Grace = cfg.Grace
	return nil
}
