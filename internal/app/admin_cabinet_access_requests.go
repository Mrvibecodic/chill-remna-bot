package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) recordAccessRequest(ctx context.Context, kind string, uid int64) error {
	if st := a.storeRef(); st != nil {
		if err := st.RecordAccessRequest(ctx, kind, uid); err != nil {
			a.log.Warn("access request not saved", "kind", kind, "err", err)
			return err
		}
	}
	return nil
}

func (a *App) AdminWebAccessRequests(ctx context.Context, kind string, page int) ([]model.AdminAccessRequest, int, error) {
	st := a.storeRef()
	if st == nil || page < 0 || page > 100000 {
		return nil, 0, errors.New("access queue unavailable")
	}
	const pageSize = 20
	return st.ListAccessRequests(ctx, kind, pageSize, page*pageSize)
}

// AdminWebDecideAccessRequest решает заявку из очереди кабинета. Решение
// записывается, только если заявка с показанным временем ещё ждёт: карточка,
// открытая до решения в боте или в другой вкладке, его не перезапишет.
func (a *App) AdminWebDecideAccessRequest(ctx context.Context, kind string, uid int64, requestedAt string, approve bool) error {
	st := a.storeRef()
	if st == nil || uid == 0 || requestedAt == "" || (kind != model.AdminAccessRequestP2P && kind != model.AdminAccessRequestCabinet) {
		return errors.New("invalid access decision")
	}
	decided, err := st.DecideAccessRequest(ctx, kind, uid, requestedAt, approve)
	if err != nil {
		return err
	}
	if !decided {
		return model.ErrAccessRequestDecided
	}
	if kind == model.AdminAccessRequestP2P {
		a.thrMu.Lock()
		delete(a.p2pReqNotified, uid)
		a.thrMu.Unlock()
		a.p2pDecisionMade(ctx, uid, approve)
	} else {
		a.cabinetDecisionMade(ctx, uid, approve)
	}
	return nil
}
