package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

var errInvalidPromo = errors.New("invalid promo")

func (a *App) AdminWebPromos(ctx context.Context) ([]model.PromoCode, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	return st.ListPromos(ctx)
}

func (a *App) AdminWebCreatePromo(ctx context.Context, text string) error {
	if len(text) > 512 {
		return errInvalidPromo
	}
	p, err := promoFromText(text)
	if err != nil {
		return err
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	return st.CreatePromo(ctx, &p)
}

// promoCodeArg — код из запроса веба. Длину не ограничиваем пределом новых
// кодов: старые и перенесённые импортом коды бывают длиннее.
func promoCodeArg(code string) (string, error) {
	if len(code) == 0 || len(code) > 200 || len(strings.Fields(code)) != 1 {
		return "", errInvalidPromo
	}
	return strings.ToUpper(code), nil
}

// AdminWebDeletePromo удаляет код вместе с историей активаций.
func (a *App) AdminWebDeletePromo(ctx context.Context, code string) error {
	code, err := promoCodeArg(code)
	if err != nil {
		return err
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	return st.DeletePromo(ctx, code)
}

// AdminWebSetPromoDisabled отключает или включает код. Несуществующий код —
// model.ErrPromoNotFound, чтобы веб не рисовал успех по устаревшему списку.
func (a *App) AdminWebSetPromoDisabled(ctx context.Context, code string, off bool) error {
	code, err := promoCodeArg(code)
	if err != nil {
		return err
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	p, err := st.GetPromo(ctx, code)
	if err != nil {
		return err
	}
	if p == nil {
		return model.ErrPromoNotFound
	}
	return st.SetPromoDisabled(ctx, code, off)
}

// AdminWebPromoUses — страница истории активаций кода.
func (a *App) AdminWebPromoUses(ctx context.Context, code string, page int) (*model.AdminPromoUses, error) {
	code, err := promoCodeArg(code)
	if err != nil {
		return nil, err
	}
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	page = max(page, 0)
	list, total, err := st.PromoRedemptions(ctx, code, promoUsesPageSize, page*promoUsesPageSize)
	if err != nil {
		return nil, err
	}
	out := &model.AdminPromoUses{Code: code, Page: page, PageSize: promoUsesPageSize, Total: total, Items: []model.AdminPromoUse{}}
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].TelegramID
	}
	ref := a.userRefs(ctx, st, ids)
	for _, r := range list {
		out.Items = append(out.Items, model.AdminPromoUse{TelegramID: r.TelegramID, CreatedAt: r.CreatedAt, Source: r.Source, User: ref(r.TelegramID)})
	}
	return out, nil
}
