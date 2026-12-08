package app

import (
	"context"
	"errors"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebDashboard(ctx context.Context) (model.AdminWebDashboard, error) {
	var out model.AdminWebDashboard
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	// These are cached bot records, not an authoritative panel inventory.
	const batch = 500
	now := time.Now()
	for offset := 0; ; offset += batch {
		users, total, err := st.ListUsers(ctx, batch, offset)
		if err != nil {
			return out, err
		}
		out.Users = total
		for _, u := range users {
			if t, ok := parseStamp(u.SubExpireAt); ok && t.After(now) {
				out.ActiveCached++
				if u.NotifyKind == "trial" {
					out.TrialCached++
				}
			}
		}
		if len(users) < batch || offset+len(users) >= total {
			break
		}
	}
	out.Panel = "not_configured"
	if panel := a.panelClient(); panel != nil {
		out.Panel = "unavailable"
		healthCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := panel.Health(healthCtx)
		cancel()
		if err == nil {
			out.Panel = "available"
		}
	}
	return out, nil
}
