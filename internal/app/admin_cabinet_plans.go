package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebPlans(ctx context.Context) ([]model.Plan, error) { return a.planList(ctx) }

// AdminWebPlanStats — пользователи по тарифам для списка тарифов в кабинете.
func (a *App) AdminWebPlanStats(ctx context.Context) (map[string]model.PlanUserStats, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	return st.PlanUserStats(ctx, time.Now().UTC().Format(time.RFC3339))
}

func (a *App) AdminWebMovePlan(ctx context.Context, code string, delta int) error {
	return a.movePlanCore(ctx, code, delta)
}

func (a *App) AdminWebSetPlanEnabled(ctx context.Context, code string, enabled bool) error {
	if code == "" || len(code) > 128 || strings.TrimSpace(code) != code {
		return errors.New("invalid plan")
	}
	return a.editPlanEnabled(ctx, code, &enabled)
}

func (a *App) AdminWebSetPlanText(ctx context.Context, code, field, value string) error {
	switch field {
	case "plan_name", "plan_desc", "plan_icon", "plan_addsub_name", "plan_addsub_desc":
	default:
		return errors.New("invalid field")
	}
	v := strings.TrimSpace(value)
	if field != "plan_desc" && field != "plan_addsub_desc" {
		v = firstLine(v)
	}
	if len([]rune(v)) > planFieldLimit(field) || (field == "plan_name" && (v == "" || v == "-")) {
		return errors.New("invalid value")
	}
	_, err := a.editPlan(ctx, code, func(p *model.Plan) error { applyPlanTextValue(p, field, v); return nil })
	return err
}

func (a *App) AdminWebSetPlanPricing(ctx context.Context, code, field, value string, months int) error {
	if code == "" || len(code) > 128 {
		return errors.New("invalid plan")
	}
	switch field {
	case "strategy":
		if !model.ValidStrategy(value) {
			return errors.New("invalid strategy")
		}
		return a.setPlanStrategy(ctx, code, value)
	case "currency":
		return a.setPlanCurrency(ctx, code, value)
	case "device_limit":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 {
			return errors.New("invalid limit")
		}
		return a.setPlanDeviceLimit(ctx, code, n)
	case "plan_traffic":
		// Трафик тарифа на период сброса — его берут сроки без своего лимита.
		gb, ok := parseGBOrZero(value)
		if !ok {
			return errors.New("invalid limit")
		}
		return a.setPlanTrafficGB(ctx, code, gb)
	case "base", "p2p", "yk", "stars", "traffic", "devices":
		if !slices.Contains(model.PlanMonths, months) {
			return errors.New("invalid period")
		}
	default:
		return errors.New("invalid field")
	}
	switch field {
	case "base", "p2p", "yk":
		return a.setPlanPrice(ctx, code, months, field, value)
	case "stars":
		n, ok := parseStars(value)
		if !ok {
			return errors.New("invalid stars")
		}
		return a.setPlanStars(ctx, code, months, n)
	case "traffic":
		// Как в боте: «-» (или пусто) — срок берёт трафик тарифа, 0 — безлимит.
		if v := strings.TrimSpace(value); v == "" || v == "-" {
			return a.inheritPlanTraffic(ctx, code, months)
		}
		gb, ok := parseGBOrZero(value)
		if !ok {
			return errors.New("invalid limit")
		}
		return a.setPlanTraffic(ctx, code, months, gb)
	case "devices":
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || n < 0 {
			return errors.New("invalid limit")
		}
		return a.setPlanDevices(ctx, code, months, n)
	}
	return errors.New("invalid field")
}

func (a *App) AdminWebSetBasePlanQuick(ctx context.Context, months int, price string, trafficGB, deviceLimit int) error {
	if !slices.Contains(model.PlanMonths, months) {
		return errors.New("invalid period")
	}
	if trafficGB < 0 || trafficGB > model.PlanTrafficMaxGB || deviceLimit < 0 {
		return errors.New("invalid limit")
	}
	price, err := parsePlanPrice(price)
	if err != nil {
		return err
	}
	if price != "" {
		if _, ok := parseRubInput(price); !ok {
			return errPlanPriceInvalid
		}
	}
	return a.editPlanPricing(ctx, model.PlanCodeBase, func(plan *model.Plan) error {
		duration := durationFor(plan, months, price != "" || trafficGB > 0 || plan.TrafficGB > 0 || deviceLimit > 0)
		if duration == nil {
			return nil
		}
		duration.Base = price
		// 0 — безлимит, записанный явно, как в боте (setPlanTraffic).
		gb := trafficGB
		duration.TrafficGB = &gb
		duration.DeviceLimit = durationLimitOverride(deviceLimit)
		return nil
	})
}

func (a *App) AdminWebCreatePlan(ctx context.Context, kind, source string) (string, error) {
	if kind != "" && kind != model.PlanKindTraffic {
		return "", errors.New("invalid kind")
	}
	var src *model.Plan
	if source != "" {
		var err error
		src, err = a.planByCode(ctx, source)
		if err != nil {
			return "", err
		}
		if src == nil {
			return "", errors.New("plan not found")
		}
	}
	return a.createPlanCore(ctx, a.botLang(), src, kind)
}

// AdminWebDeletePlan удаляет тариф, только если он не изменился с
// предпросмотра: version обязателен.
func (a *App) AdminWebDeletePlan(ctx context.Context, code, version string) error {
	if version == "" || len(version) > 64 {
		return errors.New("invalid version")
	}
	err := a.deletePlanCore(ctx, code, version)
	if errors.Is(err, errPlanChanged) || errors.Is(err, errPlanGone) {
		return model.ErrPlanChanged
	}
	return err
}

func (a *App) AdminWebPlanDeletePreview(ctx context.Context, code string) (model.AdminPlanDeletePreview, error) {
	var out model.AdminPlanDeletePreview
	if code == "" || code == model.PlanCodeBase {
		return out, errors.New("invalid plan")
	}
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	p, err := st.GetPlan(ctx, code)
	if err != nil {
		return out, err
	}
	if p == nil {
		return out, errors.New("plan missing")
	}
	n, err := st.CountUsersOnPlan(ctx, code, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return out, err
	}
	out.ActiveUsers = n
	out.Traffic = p.IsTraffic()
	out.Name = p.Name
	out.Version = planVersion(p)
	if model.NormalizeAvailability(p.Availability) == model.PlanAvailList {
		list, err := st.ListPlanAccess(ctx, code)
		if err != nil {
			return out, err
		}
		out.AllowedUsers = len(list)
	}
	return out, nil
}
