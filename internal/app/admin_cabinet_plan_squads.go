package app

import (
	"context"
	"errors"
	"slices"

	"remnabot/internal/model"
)

func (a *App) AdminWebSetPlanSquads(ctx context.Context, code string, months int, internal []string, external string) error {
	if months != 0 && !slices.Contains(model.PlanMonths, months) {
		return errors.New("invalid period")
	}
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
	return a.editPlanPricing(ctx, code, func(p *model.Plan) error {
		if months == 0 {
			p.IntSquads = slices.Clone(internal)
			p.ExtSquad = external
			return nil
		}
		d := durationFor(p, months, len(internal) > 0 || external != "")
		if d == nil {
			return nil
		}
		if len(internal) == 0 {
			d.IntSquads = nil
		} else {
			v := slices.Clone(internal)
			d.IntSquads = &v
		}
		if external == "" {
			d.ExtSquad = nil
		} else {
			v := external
			d.ExtSquad = &v
		}
		return nil
	})
}
