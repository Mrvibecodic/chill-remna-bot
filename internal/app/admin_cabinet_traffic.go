package app

import (
	"context"
	"errors"
	"strconv"

	"remnabot/internal/model"
)

func (a *App) AdminWebTrafficEdit(ctx context.Context, code, action, id, value string) error {
	var change func(*model.Plan) error
	switch action {
	case "price":
		v, err := parsePlanPrice(value)
		if err != nil {
			return err
		}
		change = func(p *model.Plan) error {
			if p.Traffic == nil {
				p.Traffic = &model.PlanTraffic{}
			}
			p.Traffic.Price = v
			return nil
		}
	case "stars":
		n, ok := parseStars(value)
		if !ok {
			return errors.New("invalid stars")
		}
		change = func(p *model.Plan) error {
			if p.Traffic == nil {
				p.Traffic = &model.PlanTraffic{}
			}
			p.Traffic.Stars = n
			return nil
		}
	case "gb", "ref_gb":
		n, ok := parseGBOrZero(value)
		if !ok || (action == "gb" && n == 0) {
			return errors.New("invalid traffic")
		}
		change = func(p *model.Plan) error {
			if action == "gb" {
				p.TrafficGB = n
			} else {
				if p.Traffic == nil {
					p.Traffic = &model.PlanTraffic{}
				}
				p.Traffic.RefGB = n
			}
			return nil
		}
	case "ref_to":
		if !model.ValidRefTo(value) {
			return errors.New("invalid referral target")
		}
		change = func(p *model.Plan) error {
			if p.Traffic == nil {
				p.Traffic = &model.PlanTraffic{}
			}
			p.Traffic.RefTo = value
			return nil
		}
	case "addsub_strategy":
		if !model.ValidStrategy(value) {
			return errors.New("invalid strategy")
		}
		change = func(p *model.Plan) error {
			if p.Traffic == nil {
				p.Traffic = &model.PlanTraffic{}
			}
			p.Traffic.AddSubStrategy = value
			return nil
		}
	case "pack_add":
		pk, ok := parsePackLine(value)
		if !ok {
			return errors.New("invalid package")
		}
		generated, err := newCode(model.PlanPackIDLen)
		if err != nil {
			return err
		}
		pk.ID = generated
		change = func(p *model.Plan) error {
			if p.Traffic == nil {
				p.Traffic = &model.PlanTraffic{}
			}
			if p.Pack(generated) != nil {
				return errPlanCodeTaken
			}
			if len(p.Traffic.Packs) >= model.PlanPacksMax {
				return errPacksFull
			}
			p.Traffic.Packs = append(p.Traffic.Packs, pk)
			return nil
		}
	case "pack_gb":
		n, ok := parseGB(value)
		if !ok {
			return errors.New("invalid traffic")
		}
		change = editPack(id, func(pk *model.PlanPack) { pk.GB = n })
	case "pack_price":
		v, err := parsePlanPrice(value)
		if err != nil {
			return err
		}
		change = editPack(id, func(pk *model.PlanPack) { pk.Price = v })
	case "pack_stars":
		n, ok := parseStars(value)
		if !ok {
			return errors.New("invalid stars")
		}
		change = editPack(id, func(pk *model.PlanPack) { pk.Stars = n })
	case "pack_delete":
		if !model.ValidPackID(id) {
			return errors.New("invalid package")
		}
		change = func(p *model.Plan) error {
			if p.Pack(id) == nil {
				return errPackGone
			}
			for i, pk := range p.Traffic.Packs {
				if pk.ID == id {
					p.Traffic.Packs = append(p.Traffic.Packs[:i], p.Traffic.Packs[i+1:]...)
					break
				}
			}
			return nil
		}
	default:
		return errors.New("invalid action " + strconv.Quote(action))
	}
	_, err := a.editPlan(ctx, code, func(p *model.Plan) error {
		if !p.IsTraffic() {
			return errPlanKind
		}
		return change(p)
	})
	return err
}
