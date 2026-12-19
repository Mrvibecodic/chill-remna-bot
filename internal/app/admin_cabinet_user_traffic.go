package app

import (
	"context"
	"errors"
	"strconv"
)

// AdminWebSetUserTraffic updates only the main panel account's traffic limit.
// A pending traffic bonus has separate expiry semantics and must not be overwritten.
func (a *App) AdminWebUserTrafficPreview(ctx context.Context, uid int64) (string, string, error) {
	if uid == 0 {
		return "", "", errors.New("invalid user")
	}
	st := a.storeRef()
	if st == nil {
		return "", "", errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil || u.TrafficBonus != nil {
		return "", "", errors.New("user unavailable or traffic bonus active")
	}
	panel := a.panelClient()
	if panel == nil {
		return "", "", errors.New("panel unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() {
		return "", "", errors.New("subscription unavailable")
	}
	return pu.Ref.Key(), strconv.FormatInt(pu.TrafficLimit, 10), nil
}

func (a *App) AdminWebSetUserTraffic(ctx context.Context, uid int64, ref string, expected, next int64) error {
	const maxBytes int64 = 1 << 60
	if uid == 0 || ref == "" || len(ref) > 256 || expected < 0 || next < 0 || next > maxBytes {
		return errors.New("invalid limit")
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
	if u.TrafficBonus != nil {
		return errors.New("traffic bonus active")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() {
		return errors.New("subscription unavailable")
	}
	if pu.Ref.Key() != ref || pu.TrafficLimit != expected {
		return errors.New("account or limit changed")
	}
	if pu.TrafficLimit == next {
		return nil
	}
	if err := panel.SetTrafficLimit(ctx, pu.Ref, next); err != nil {
		return err
	}
	a.invalidateSubCache(uid)
	return nil
}
