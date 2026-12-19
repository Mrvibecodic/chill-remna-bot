package app

import (
	"context"
	"errors"
	"slices"

	"remnabot/internal/model"
)

func (a *App) AdminWebSetPlanAddSub(ctx context.Context, code, mode string, traffic *int, squads []string) error {
	if !slices.Contains([]string{model.PlanAddSubInherit, model.PlanAddSubOn, model.PlanAddSubOff}, mode) {
		return errors.New("invalid mode")
	}
	if traffic != nil && (*traffic < 0 || *traffic > addSubMaxGB) {
		return errors.New("invalid traffic")
	}
	if squads != nil {
		live := a.liveSquads(ctx)
		if !live.IntKnown {
			return errors.New("panel squads unavailable")
		}
		seen := map[string]bool{}
		for _, id := range squads {
			if _, ok := live.Int[id]; !ok || seen[id] {
				return errors.New("invalid squad")
			}
			seen[id] = true
		}
	}
	_, err := a.editPlan(ctx, code, func(p *model.Plan) error {
		p.AddSub = mode
		p.AddSubTrafficGB = traffic
		if squads != nil {
			p.AddSubSquads = slices.Clone(squads)
		}
		return nil
	})
	return err
}
