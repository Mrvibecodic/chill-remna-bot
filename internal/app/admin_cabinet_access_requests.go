package app

import (
	"context"
	"errors"
	"strconv"

	"remnabot/internal/model"
	"remnabot/internal/storage"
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
	items, total, err := st.ListAccessRequests(ctx, kind, pageSize, page*pageSize)
	if err != nil {
		return nil, 0, err
	}
	a.accessRequestOrigins(ctx, st, items)
	return items, total, nil
}

// accessRequestOrigins дополняет заявки: когда человек пришёл в бот, кто его
// пригласил и по какому приглашению. В закрытом боте это главное для
// решения. Сбой чтения оставляет заявку без этих сведений.
func (a *App) accessRequestOrigins(ctx context.Context, st storage.Storage, items []model.AdminAccessRequest) {
	invites, hasInvites := storeAs[interface {
		InviteUseOf(context.Context, int64) (*model.InviteUse, error)
	}](st)
	var referrers []int64
	by := map[int]int64{}
	for i := range items {
		id, err := strconv.ParseInt(items[i].UserID, 10, 64)
		if err != nil {
			continue
		}
		if u, err := st.GetUser(ctx, id); err == nil && u != nil {
			items[i].JoinedAt = u.CreatedAt
			if u.ReferredBy != 0 {
				by[i] = u.ReferredBy
				referrers = append(referrers, u.ReferredBy)
			}
		}
		if hasInvites {
			if use, err := invites.InviteUseOf(ctx, id); err == nil && use != nil {
				items[i].Invite = use.Code
			}
		}
	}
	if len(referrers) == 0 {
		return
	}
	ref := a.userRefs(ctx, st, referrers)
	for i, id := range by {
		r := ref(id)
		items[i].Referrer = &r
	}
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
