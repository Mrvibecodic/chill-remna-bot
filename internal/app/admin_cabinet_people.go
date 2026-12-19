package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

// adminExpiringSoon — «истекает скоро» в веб-админке и рассылке: подписка
// кончается раньше, чем через это время.
const adminExpiringSoon = 3 * 24 * time.Hour

// adminUsersPage — строк на странице списка пользователей.
const adminUsersPage = 20

// userStates — по каким группам раскладываются пользователи: один и тот же
// разбор даёт числа на «Обзоре» и отборы списка.
type userStates struct {
	now    time.Time
	closed bool
	graces map[int64]string // номер → до какого времени идёт грейс
}

// userState — группы одного пользователя. blocked, pending, grace и noSub не
// пересекаются; active (и части trial, expiring) считается отдельно.
type userState struct {
	active, trial, expiring, expired bool
	blocked, pending, grace, noSub   bool
	expires                          time.Time
}

func (a *App) userStates(ctx context.Context, st storage.Storage) (*userStates, error) {
	s := &userStates{now: time.Now(), closed: a.accessMode() != model.AccessPublic, graces: map[int64]string{}}
	graces, err := st.ListGraces(ctx)
	if err != nil {
		return nil, err
	}
	for i := range graces {
		if graces[i].Active() {
			s.graces[graces[i].TelegramID] = graces[i].GraceUntil
		}
	}
	return s, nil
}

func (s *userStates) of(a *App, u *model.User) userState {
	var r userState
	var known bool
	r.expires, known = parseStamp(u.SubExpireAt)
	r.active = known && r.expires.After(s.now)
	r.trial = r.active && u.NotifyKind == "trial"
	_, grace := s.graces[u.TelegramID]
	switch {
	case u.Blocked:
		r.blocked = true
	case s.closed && a.dashboardPending(u):
		r.pending = true
	case !r.active && grace:
		r.grace = true
	case !r.active:
		r.noSub = true
	}
	r.expiring = r.active && !r.blocked && r.expires.Before(s.now.Add(adminExpiringSoon))
	r.expired = known && !r.active && !r.blocked && !grace
	return r
}

func (r userState) in(filter string) bool {
	switch filter {
	case model.AdminUsersActive:
		return r.active
	case model.AdminUsersTrial:
		return r.trial
	case model.AdminUsersExpiring:
		return r.expiring
	case model.AdminUsersExpired:
		return r.expired
	case model.AdminUsersNoSub:
		return r.noSub
	case model.AdminUsersGrace:
		return r.grace
	case model.AdminUsersBlocked:
		return r.blocked
	case model.AdminUsersPending:
		return r.pending
	}
	return false
}

func validUsersFilter(filter string) bool {
	switch filter {
	case "", model.AdminUsersActive, model.AdminUsersTrial, model.AdminUsersExpiring, model.AdminUsersExpired,
		model.AdminUsersNoSub, model.AdminUsersGrace, model.AdminUsersBlocked, model.AdminUsersPending:
		return true
	}
	return false
}

// eachUser обходит пользователей порциями; query — поисковая строка или пусто.
func eachUser(ctx context.Context, st storage.Storage, query string, visit func(*model.User)) error {
	const batch = 500
	for offset := 0; ; offset += batch {
		users, total, err := listOrSearchUsers(ctx, st, query, batch, offset)
		if err != nil {
			return err
		}
		for i := range users {
			visit(&users[i])
		}
		if len(users) < batch || offset+len(users) >= total {
			return nil
		}
	}
}

func listOrSearchUsers(ctx context.Context, st storage.Storage, query string, limit, offset int) ([]model.User, int, error) {
	if query != "" {
		return st.SearchUsers(ctx, query, limit, offset)
	}
	return st.ListUsers(ctx, limit, offset)
}

// AdminWebUsers — страница списка пользователей: поиск и отбор по состоянию.
func (a *App) AdminWebUsers(ctx context.Context, query, filter string, page int) ([]model.AdminWebUser, int, error) {
	if page < 0 || page > 100000 || len(query) > 200 || !validUsersFilter(filter) {
		return nil, 0, errors.New("invalid query")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	states, err := a.userStates(ctx, st)
	if err != nil {
		return nil, 0, err
	}
	query = strings.TrimSpace(query)
	users, total, err := filteredUsers(ctx, a, st, states, query, filter, page)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, len(users))
	for i := range users {
		ids[i] = users[i].TelegramID
	}
	contacts, err := st.UserContacts(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AdminWebUser, 0, len(users))
	for i := range users {
		u := &users[i]
		out = append(out, model.AdminWebUser{
			ID: strconv.FormatInt(u.TelegramID, 10), Username: u.Username, Name: u.FirstName, Email: contacts[u.TelegramID].Email,
			Blocked: u.Blocked, SubscriptionExpires: u.SubExpireAt, Trial: u.NotifyKind == "trial", GraceUntil: states.graces[u.TelegramID],
		})
	}
	return out, total, nil
}

func filteredUsers(ctx context.Context, a *App, st storage.Storage, states *userStates, query, filter string, page int) ([]model.User, int, error) {
	if filter == "" {
		return listOrSearchUsers(ctx, st, query, adminUsersPage, page*adminUsersPage)
	}
	type hit struct {
		user    model.User
		expires time.Time
	}
	var hits []hit
	if err := eachUser(ctx, st, query, func(u *model.User) {
		if r := states.of(a, u); r.in(filter) {
			hits = append(hits, hit{*u, r.expires})
		}
	}); err != nil {
		return nil, 0, err
	}
	// Кто кончается раньше — сверху; у истёкших сверху недавние.
	switch filter {
	case model.AdminUsersExpiring:
		slices.SortStableFunc(hits, func(x, y hit) int { return x.expires.Compare(y.expires) })
	case model.AdminUsersExpired:
		slices.SortStableFunc(hits, func(x, y hit) int { return y.expires.Compare(x.expires) })
	}
	from := min(page*adminUsersPage, len(hits))
	to := min(from+adminUsersPage, len(hits))
	out := make([]model.User, 0, to-from)
	for _, h := range hits[from:to] {
		out = append(out, h.user)
	}
	return out, len(hits), nil
}

// userRefs — как назвать пользователей в строках веб-админки. Не прочиталось —
// остаются номера: список платежей важнее имён в нём.
func (a *App) userRefs(ctx context.Context, st storage.Storage, ids []int64) func(int64) model.AdminUserRef {
	contacts, err := st.UserContacts(ctx, ids)
	if err != nil && a.log != nil {
		a.log.Warn("имена пользователей для веб-админки", "err", err)
	}
	return func(id int64) model.AdminUserRef {
		c := contacts[id]
		return model.AdminUserRef{ID: strconv.FormatInt(id, 10), Name: c.Name, Username: c.Username, Email: c.Email}
	}
}

// adminPayments — платежи строками веб-админки, с именами плательщиков.
func (a *App) adminPayments(ctx context.Context, st storage.Storage, payments []model.Payment) []model.AdminWebPayment {
	ids := make([]int64, len(payments))
	for i := range payments {
		ids[i] = payments[i].TelegramID
	}
	ref := a.userRefs(ctx, st, ids)
	out := make([]model.AdminWebPayment, 0, len(payments))
	for _, p := range payments {
		out = append(out, model.AdminWebPayment{ID: strconv.FormatInt(p.ID, 10), User: ref(p.TelegramID), Method: p.Method,
			Amount: p.Amount, Status: p.Status, CreatedAt: p.CreatedAt})
	}
	return out
}

// AdminWebPendingCounts — счётчики заявок для меню: дешевле, чем три списка.
func (a *App) AdminWebPendingCounts(ctx context.Context) (model.AdminPendingCounts, error) {
	var out model.AdminPendingCounts
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	var err error
	if _, out.Cabinet, err = st.ListAccessRequests(ctx, model.AdminAccessRequestCabinet, 1, 0); err != nil {
		return out, err
	}
	if _, out.P2PAccess, err = st.ListAccessRequests(ctx, model.AdminAccessRequestP2P, 1, 0); err != nil {
		return out, err
	}
	reqs, err := st.ListP2PRequestsByStatus(ctx, model.P2PSubmitted, adminP2PPendingLimit)
	out.P2P = len(reqs)
	return out, err
}
