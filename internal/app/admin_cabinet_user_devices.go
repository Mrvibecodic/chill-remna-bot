package app

import (
	"context"
	"errors"
	"strconv"
)

func deviceLimitValue(p *int) string {
	if p == nil {
		return "default"
	}
	return strconv.Itoa(*p)
}

func parseDeviceLimit(s string) (*int, error) {
	if s == "default" {
		return nil, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 1000000 || strconv.Itoa(n) != s {
		return nil, errors.New("invalid device limit")
	}
	return &n, nil
}

func (a *App) AdminWebUserDeviceLimitPreview(ctx context.Context, uid int64) (string, string, error) {
	if uid == 0 || a.storeRef() == nil {
		return "", "", errors.New("user unavailable")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil || u == nil {
		return "", "", errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return "", "", errors.New("panel unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() {
		return "", "", errors.New("subscription unavailable")
	}
	return pu.Ref.Key(), deviceLimitValue(pu.DeviceLimitRaw), nil
}

func (a *App) AdminWebSetUserDeviceLimit(ctx context.Context, uid int64, ref, expected, next string) error {
	if uid == 0 || ref == "" || len(ref) > 256 {
		return errors.New("invalid request")
	}
	if _, err := parseDeviceLimit(expected); err != nil {
		return err
	}
	value, err := parseDeviceLimit(next)
	if err != nil {
		return err
	}
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lk.Lock()
	defer lk.Unlock()
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Key() != ref || deviceLimitValue(pu.DeviceLimitRaw) != expected {
		return errors.New("account or limit changed")
	}
	if expected == next {
		return nil
	}
	if err := panel.SetDeviceLimit(ctx, pu.Ref, value); err != nil {
		return err
	}
	a.invalidateSubCache(uid)
	return nil
}
