package app

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) adminUserSquadTarget(ctx context.Context, uid int64) (*remnawave.Client, *remnawave.PanelUser, error) {
	st := a.storeRef()
	if uid == 0 || st == nil {
		return nil, nil, errors.New("user unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return nil, nil, errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return nil, nil, errors.New("panel unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() || pu.Tag == remnawave.BotTagAdd {
		return nil, nil, errors.New("account unavailable")
	}
	return panel, pu, nil
}

func (a *App) AdminWebUserSquads(ctx context.Context, uid int64) (model.AdminUserSquads, error) {
	var out model.AdminUserSquads
	panel, pu, err := a.adminUserSquadTarget(ctx, uid)
	if err != nil {
		return out, err
	}
	if !pu.InternalSquadsKnown {
		return out, errors.New("account squads unavailable")
	}
	live := panel.LiveSquads(ctx)
	if !live.IntKnown {
		return out, errors.New("squads unavailable")
	}
	out = model.AdminUserSquads{Ref: pu.Ref.Key(), Selected: append([]string{}, pu.InternalSquads...), Available: live.Int}
	if pu.ExternalSquad != nil && live.ExtKnown {
		out.External = pu.ExternalSquad
		out.ExternalAvailable = live.Ext
		out.ExternalKnown = true
	}
	slices.Sort(out.Selected)
	return out, nil
}

func (a *App) AdminWebSetUserSquads(ctx context.Context, uid int64, ref string, expected, next []string) error {
	if uid == 0 || ref == "" || len(ref) > 256 || len(expected) > 500 || len(next) > 500 {
		return errors.New("invalid request")
	}
	seen := map[string]bool{}
	for _, id := range next {
		if id == "" || len(id) > 256 || seen[id] {
			return errors.New("invalid squad")
		}
		seen[id] = true
	}
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lk.Lock()
	defer lk.Unlock()
	panel, pu, err := a.adminUserSquadTarget(ctx, uid)
	if err != nil || pu.Ref.Key() != ref || !pu.InternalSquadsKnown {
		return errors.New("account unavailable")
	}
	current := append([]string{}, pu.InternalSquads...)
	want := append([]string{}, expected...)
	slices.Sort(current)
	slices.Sort(want)
	if !slices.Equal(current, want) {
		return errors.New("squads changed")
	}
	live := panel.LiveSquads(ctx)
	if !live.IntKnown {
		return errors.New("squads unavailable")
	}
	for _, id := range next {
		if _, ok := live.Int[id]; !ok {
			return errors.New("squad unavailable")
		}
	}
	sorted := append([]string{}, next...)
	slices.Sort(sorted)
	if slices.Equal(current, sorted) {
		return nil
	}
	if err := panel.SetInternalSquads(ctx, pu.Ref, sorted); err != nil {
		return err
	}
	a.invalidateSubCache(uid)
	return nil
}

func (a *App) AdminWebSetUserExternalSquad(ctx context.Context, uid int64, ref, expected, next string) error {
	if uid == 0 || ref == "" || len(ref) > 256 || len(expected) > 256 || len(next) > 256 {
		return errors.New("invalid request")
	}
	lock := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lock.Lock()
	defer lock.Unlock()

	panel, user, err := a.adminUserSquadTarget(ctx, uid)
	if err != nil || user.Ref.Key() != ref || user.ExternalSquad == nil || *user.ExternalSquad != expected {
		return errors.New("account or squad changed")
	}
	if expected == next {
		return nil
	}
	if next != "" {
		live := panel.LiveSquads(ctx)
		if _, found := live.Ext[next]; !live.ExtKnown || !found {
			return errors.New("external squad unavailable")
		}
	}
	if err := panel.SetExternalSquad(ctx, user.Ref, next); err != nil {
		return err
	}
	a.invalidateSubCache(uid)
	return nil
}
