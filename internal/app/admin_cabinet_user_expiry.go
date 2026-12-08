package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) AdminWebUserExpiry(ctx context.Context, uid int64) (model.AdminUserExpiryPreview, error) {
	st := a.storeRef()
	panel := a.panelClient()
	if uid == 0 || st == nil || panel == nil {
		return model.AdminUserExpiryPreview{}, errors.New("user or panel unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil || u.Snapshot.IsTraffic() {
		return model.AdminUserExpiryPreview{}, errors.New("time-based subscription required")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() || pu.Tag == remnawave.BotTagAdd {
		return model.AdminUserExpiryPreview{}, errors.New("subscription unavailable")
	}
	if _, err := time.Parse(time.RFC3339, pu.ExpireAt); err != nil {
		return model.AdminUserExpiryPreview{}, err
	}
	return model.AdminUserExpiryPreview{Ref: pu.Ref.Key(), Expiry: pu.ExpireAt}, nil
}

func (a *App) AdminWebShortenUserExpiry(ctx context.Context, uid int64, ref, expectedRaw, nextRaw string) (model.AdminUserExpiryResult, error) {
	var result model.AdminUserExpiryResult
	expected, expectedErr := time.Parse(time.RFC3339, expectedRaw)
	next, nextErr := time.Parse(time.RFC3339, nextRaw)
	if uid == 0 || ref == "" || len(ref) > 256 || expectedErr != nil || nextErr != nil ||
		next.IsZero() || next.Nanosecond()%int(time.Millisecond) != 0 || !next.Before(expected) {
		return result, errors.New("invalid expiry change")
	}
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lk.Lock()
	defer lk.Unlock()

	st := a.storeRef()
	panel, _, suffix, _, _ := a.addSubParams()
	if st == nil || panel == nil {
		return result, errors.New("storage or panel unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil || u.Snapshot.IsTraffic() {
		return result, errors.New("time-based subscription required")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Key() != ref || pu.Tag == remnawave.BotTagAdd {
		return result, errors.New("account changed")
	}
	current, err := time.Parse(time.RFC3339, pu.ExpireAt)
	if err != nil || (!current.Equal(expected) && !current.Equal(next)) {
		return result, errors.New("expiry changed")
	}
	// Allow retry of the same absolute deadline after a partial change.
	if !current.Equal(next) {
		if !next.After(time.Now()) {
			return result, errors.New("expiry must be in the future")
		}
		if err := panel.SetUserExpiry(ctx, pu.Ref, next); err != nil {
			a.invalidateSubCache(uid)
			return result, err
		}
	}
	defer a.invalidateSubCache(uid)
	nextText := next.UTC().Format(time.RFC3339Nano)
	localExpiry, _ := time.Parse(time.RFC3339, u.SubExpireAt)
	result.LocalSynced = localExpiry.Equal(next) || st.SetSubExpiry(ctx, uid, nextText, u.NotifyKind) == nil
	result.AddSubSynced = panel.ClampAddSubExpiry(ctx, pu, uid, suffix, next) == nil
	return result, nil
}
