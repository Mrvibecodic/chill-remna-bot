package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebUserPlanAccess(ctx context.Context, uid int64) ([]model.AdminUserPlanAccess, error) {
	if uid == 0 {
		return nil, errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return nil, errStorageUnavailable
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return nil, errors.New("user unavailable")
	}
	plans, err := a.planList(ctx)
	if err != nil {
		return nil, err
	}
	email := a.userEmail(ctx, uid)
	items := []model.AdminUserPlanAccess{}
	for _, p := range plans {
		if model.NormalizeAvailability(p.Availability) != model.PlanAvailList {
			continue
		}
		has, err := st.HasPlanAccess(ctx, p.Code, uid, email)
		if err != nil {
			return nil, err
		}
		items = append(items, model.AdminUserPlanAccess{Code: p.Code, Name: p.Name, Enabled: has})
	}
	return items, nil
}

func (a *App) AdminWebSetUserPlanAccess(ctx context.Context, uid int64, code string, enabled bool) error {
	if uid == 0 || !model.ValidPlanCode(code) {
		return errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return errors.New("user unavailable")
	}
	email := a.userEmail(ctx, uid)
	tg := uid
	if uid < 0 {
		if email == "" {
			return errors.New("email unavailable")
		}
		tg = 0
	}
	if enabled {
		if tg != 0 {
			return a.grantPlanAccessChecked(ctx, code, tg, "")
		}
		return a.grantPlanAccessChecked(ctx, code, 0, email)
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	p, err := a.planByCode(ctx, code)
	if err != nil {
		return err
	}
	if p == nil {
		return errPlanGone
	}
	if model.NormalizeAvailability(p.Availability) != model.PlanAvailList {
		return errPlanNotList
	}
	if email != "" {
		if err = st.RevokePlanAccess(ctx, code, 0, email); err != nil {
			return err
		}
	}
	if err = st.RevokePlanAccess(ctx, code, uid, ""); err != nil {
		return err
	}
	return nil
}

func (a *App) AdminWebPlanAccess(ctx context.Context, code string) (model.AdminWebPlanAccess, error) {
	var out model.AdminWebPlanAccess
	p, err := a.planByCode(ctx, code)
	if err != nil {
		return out, err
	}
	if p == nil {
		return out, errPlanGone
	}
	out.Mode = model.NormalizeAvailability(p.Availability)
	if out.Mode == model.PlanAvailLink {
		out.Link = a.planLink(ctx, p)
	}
	if out.Mode == model.PlanAvailList {
		entries, err := a.planAccessList(ctx, code)
		if err != nil {
			return out, err
		}
		for _, entry := range entries {
			value := entry.Email
			if value == "" {
				value = strconv.FormatInt(entry.TelegramID, 10)
			}
			out.Items = append(out.Items, value)
		}
	}
	return out, nil
}

func (a *App) AdminWebSetPlanAccessMode(ctx context.Context, code, mode string, confirm bool) error {
	_, err := a.changePlanAvailability(ctx, code, mode, confirm)
	return err
}

func (a *App) AdminWebSetPlanAccessEntry(ctx context.Context, code, value string, enabled bool) error {
	value = strings.TrimSpace(value)
	var id int64
	var email string
	if strings.Contains(value, "@") {
		email = model.NormalizeEmail(value)
		at := strings.IndexByte(email, '@')
		if at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 {
			return errors.New("invalid email")
		}
	} else {
		var err error
		id, err = strconv.ParseInt(value, 10, 64)
		if err != nil || id == 0 {
			return errors.New("invalid id")
		}
	}
	if enabled {
		return a.grantPlanAccessChecked(ctx, code, id, email)
	}
	return a.revokePlanAccessChecked(ctx, code, id, email)
}

func (a *App) revokePlanAccessChecked(ctx context.Context, code string, id int64, email string) error {
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	p, err := a.planByCode(ctx, code)
	if err != nil {
		return err
	}
	if p == nil {
		return errPlanGone
	}
	if model.NormalizeAvailability(p.Availability) != model.PlanAvailList {
		return errPlanNotList
	}
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	return st.RevokePlanAccess(ctx, code, id, email)
}

// AdminWebRegenPlanLink — перевыпуск ссылки на тариф из веба (общая операция
// с кнопкой бота).
func (a *App) AdminWebRegenPlanLink(ctx context.Context, code string) error {
	if code == "" || len(code) > 128 || strings.TrimSpace(code) != code {
		return errors.New("invalid plan")
	}
	return a.regenPlanLinkCore(ctx, code)
}
