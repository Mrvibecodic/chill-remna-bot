package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/storage"
)

// Сведения веб-админки: активность и приглашённые пользователя, отборы
// списков, выгрузка, итоги грейса. Чтения, которых нет в общем интерфейсе
// хранилища, берутся через storeAs: у тестовых заглушек их может не быть.

func storeAs[T any](st storage.Storage) (T, bool) {
	v, ok := st.(T)
	return v, ok
}

var errInsightUnavailable = errors.New("unavailable")

// ——— Пользователи ———

type adminUsersSorted struct {
	user    model.User
	expires time.Time
	active  bool
}

func validUsersSort(sort string) bool {
	switch sort {
	case "", model.AdminUsersSortNew, model.AdminUsersSortExpires, model.AdminUsersSortBalance:
		return true
	}
	return false
}

// AdminWebUsersList — страница списка пользователей: поиск, отбор по
// состоянию и тарифу, сортировка.
func (a *App) AdminWebUsersList(ctx context.Context, q model.AdminUsersQuery) ([]model.AdminWebUser, int, error) {
	if q.Page < 0 || q.Page > 100000 || len(q.Query) > 200 || len(q.Plan) > 64 || !validUsersFilter(q.Filter) || !validUsersSort(q.Sort) {
		return nil, 0, model.ErrAdminBadQuery
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	states, err := a.userStates(ctx, st)
	if err != nil {
		return nil, 0, err
	}
	q.Query = strings.TrimSpace(q.Query)
	var users []model.User
	var total int
	if q.Plan == "" && q.Sort == "" {
		users, total, err = filteredUsers(ctx, a, st, states, q.Query, q.Filter, q.Page)
	} else {
		var all []model.User
		all, err = a.selectedUsers(ctx, st, states, q)
		total = len(all)
		from := min(q.Page*adminUsersPage, total)
		users = all[from:min(from+adminUsersPage, total)]
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := a.adminUserRows(ctx, st, states, users)
	return rows, total, err
}

// selectedUsers — все пользователи под отбором, в порядке сортировки.
func (a *App) selectedUsers(ctx context.Context, st storage.Storage, states *userStates, q model.AdminUsersQuery) ([]model.User, error) {
	var hits []adminUsersSorted
	err := eachUser(ctx, st, strings.TrimSpace(q.Query), func(u *model.User) {
		r := states.of(a, u)
		if q.Filter != "" && !r.in(q.Filter) {
			return
		}
		if q.Plan != "" && (!r.active || planCodeOf(u.Snapshot) != q.Plan) {
			return
		}
		hits = append(hits, adminUsersSorted{*u, r.expires, r.active})
	})
	if err != nil {
		return nil, err
	}
	switch q.Sort {
	case model.AdminUsersSortNew:
		slices.SortStableFunc(hits, func(x, y adminUsersSorted) int {
			xt, _ := parseStamp(x.user.CreatedAt)
			yt, _ := parseStamp(y.user.CreatedAt)
			return yt.Compare(xt)
		})
	case model.AdminUsersSortExpires:
		// Действующие — кто кончается раньше, выше; без подписки — в конце.
		slices.SortStableFunc(hits, func(x, y adminUsersSorted) int {
			if x.active != y.active {
				if x.active {
					return -1
				}
				return 1
			}
			return x.expires.Compare(y.expires)
		})
	case model.AdminUsersSortBalance:
		slices.SortStableFunc(hits, func(x, y adminUsersSorted) int { return cmp.Compare(y.user.Balance, x.user.Balance) })
	}
	out := make([]model.User, len(hits))
	for i := range hits {
		out[i] = hits[i].user
	}
	return out, nil
}

func (a *App) adminUserRows(ctx context.Context, st storage.Storage, states *userStates, users []model.User) ([]model.AdminWebUser, error) {
	ids := make([]int64, len(users))
	for i := range users {
		ids[i] = users[i].TelegramID
	}
	contacts, err := st.UserContacts(ctx, ids)
	if err != nil {
		return nil, err
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	names := map[string]string{}
	out := make([]model.AdminWebUser, 0, len(users))
	for i := range users {
		u := &users[i]
		out = append(out, model.AdminWebUser{
			ID: strconv.FormatInt(u.TelegramID, 10), Username: u.Username, Name: u.FirstName, Email: contacts[u.TelegramID].Email,
			Blocked: u.Blocked, SubscriptionExpires: u.SubExpireAt, Trial: u.NotifyKind == "trial", GraceUntil: states.graces[u.TelegramID],
			Plan: a.payPlanName(ctx, lang, u.Snapshot, names), Balance: kopecksToRub(u.Balance), CreatedAt: u.CreatedAt,
		})
	}
	return out, nil
}

// adminUsersCSVLimit — потолок строк выгрузки списка пользователей.
const adminUsersCSVLimit = 100000

// AdminWebUsersCSV — выгрузка списка пользователей под отбором: все
// страницы сразу. rows — строк в файле, total — под отбором.
func (a *App) AdminWebUsersCSV(ctx context.Context, q model.AdminUsersQuery) ([]byte, int, int, error) {
	if len(q.Query) > 200 || len(q.Plan) > 64 || !validUsersFilter(q.Filter) || !validUsersSort(q.Sort) {
		return nil, 0, 0, model.ErrAdminBadQuery
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, 0, errors.New("storage unavailable")
	}
	states, err := a.userStates(ctx, st)
	if err != nil {
		return nil, 0, 0, err
	}
	users, err := a.selectedUsers(ctx, st, states, q)
	if err != nil {
		return nil, 0, 0, err
	}
	total := len(users)
	users = users[:min(total, adminUsersCSVLimit)]
	ids := make([]int64, len(users))
	for i := range users {
		ids[i] = users[i].TelegramID
	}
	contacts, err := st.UserContacts(ctx, ids)
	if err != nil {
		return nil, 0, 0, err
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	names := map[string]string{}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"telegram_id", "username", "name", "email", "state", "expires", "plan", "balance_rub", "created_at", "referred_by"})
	for i := range users {
		u := &users[i]
		referrer := ""
		if u.ReferredBy != 0 {
			referrer = strconv.FormatInt(u.ReferredBy, 10)
		}
		_ = w.Write([]string{strconv.FormatInt(u.TelegramID, 10), csvLogText(u.Username), csvLogText(u.FirstName), csvLogText(contacts[u.TelegramID].Email),
			adminUserStateName(states.of(a, u)), u.SubExpireAt, csvLogText(a.payPlanName(ctx, lang, u.Snapshot, names)), kopecksToRub(u.Balance), u.CreatedAt, referrer})
	}
	w.Flush()
	return buf.Bytes(), len(users), total, w.Error()
}

func adminUserStateName(r userState) string {
	switch {
	case r.blocked:
		return "blocked"
	case r.pending:
		return "pending"
	case r.grace:
		return "grace"
	case r.trial:
		return "trial"
	case r.active:
		return "active"
	case r.expired:
		return "expired"
	}
	return "none"
}

// AdminWebUserActivity — активность пользователя по панели: в сети, первое
// подключение, нода, трафик за всё время, устройства, обращения за
// подпиской, доп-подписка.
func (a *App) AdminWebUserActivity(ctx context.Context, uid int64) (model.AdminUserActivity, error) {
	var out model.AdminUserActivity
	if uid == 0 {
		return out, errors.New("invalid user")
	}
	panel, _, suffix, _, _ := a.addSubParams()
	if panel == nil {
		return out, errInsightUnavailable
	}
	pu, err := panel.OwnedUser(ctx, uid)
	if err != nil {
		return out, err
	}
	if pu == nil {
		return out, nil
	}
	out.Present = true
	out.OnlineAt, out.FirstConnectedAt = pu.OnlineAt, pu.FirstConnectedAt
	out.SubOpenedAt, out.SubUserAgent = pu.SubOpenedAt, pu.SubUserAgent
	out.LifetimeBytes = strconv.FormatInt(pu.TrafficLifetime, 10)
	if pu.DeviceLimitRaw != nil {
		out.DeviceLimit, out.DeviceLimitKnown = max(*pu.DeviceLimitRaw, 0), true
	}
	// Остальное — независимыми запросами: панель отвечает на каждый сама,
	// и сбой одного не прячет остальные.
	part, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	wg.Add(4)
	go func() {
		defer wg.Done()
		if n := panel.DeviceCount(part, pu.Ref); n >= 0 {
			mu.Lock()
			out.Devices = &n
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		if pu.LastNodeUUID == "" {
			return
		}
		nodes, err := panel.ListNodes(part)
		if err != nil {
			return
		}
		for _, n := range nodes {
			if n.UUID == pu.LastNodeUUID {
				mu.Lock()
				out.LastNode, out.LastNodeCountry = n.Name, n.CountryCode
				mu.Unlock()
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		reqs, err := panel.SubscriptionRequests(part, pu.Ref)
		if err != nil {
			return
		}
		list := make([]model.AdminSubRequest, 0, min(len(reqs), 10))
		for _, r := range reqs[:min(len(reqs), 10)] {
			list = append(list, model.AdminSubRequest{At: r.At, UserAgent: r.UserAgent})
		}
		mu.Lock()
		out.Requests = list
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		info, ok := panel.AddSubStatus(part, uid, suffix)
		if !ok {
			return
		}
		mu.Lock()
		out.AddSub = &model.AdminUserAddSub{Username: info.Username, Status: info.Status, ExpireAt: info.ExpireAt, URL: a.rewriteSub(info.URL),
			TrafficUsed: strconv.FormatInt(info.Used, 10), TrafficLimit: strconv.FormatInt(info.Limit, 10)}
		mu.Unlock()
	}()
	wg.Wait()
	return out, nil
}

// adminReferralsPage — строк на странице приглашённых.
const adminReferralsPage = 10

// AdminWebUserReferrals — кого пригласил пользователь.
func (a *App) AdminWebUserReferrals(ctx context.Context, uid int64, page int) ([]model.AdminUserReferral, int, error) {
	if uid == 0 || page < 0 || page > 100000 {
		return nil, 0, model.ErrAdminBadQuery
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	lister, ok := storeAs[interface {
		ListReferrals(context.Context, int64, int, int) ([]model.ReferralRow, int, error)
	}](st)
	if !ok {
		return nil, 0, errInsightUnavailable
	}
	rows, total, err := lister.ListReferrals(ctx, uid, adminReferralsPage, page*adminReferralsPage)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].TelegramID
	}
	ref := a.userRefs(ctx, st, ids)
	out := make([]model.AdminUserReferral, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.AdminUserReferral{User: ref(r.TelegramID), CreatedAt: r.CreatedAt, Paid: r.Paid})
	}
	return out, total, nil
}

// adminUserExtras дополняет карточку: промокоды, приглашение, напоминания.
func adminUserExtras(ctx context.Context, st storage.Storage, u *model.User, out *model.AdminWebUserDetail) {
	out.TermsAcceptedAt, out.TrialUsedAt = u.TermsAcceptedAt, u.TrialUsedAt
	for day := range parseCSVInts(u.NotifySent) {
		out.RemindersSent = append(out.RemindersSent, day)
	}
	slices.SortFunc(out.RemindersSent, func(x, y int) int { return cmp.Compare(y, x) })
	if promos, ok := storeAs[interface {
		PromoRedemptionsOf(context.Context, int64, int) ([]model.AdminUserPromo, error)
	}](st); ok {
		out.Promos, _ = promos.PromoRedemptionsOf(ctx, u.TelegramID, 20)
	}
	if invites, ok := storeAs[interface {
		InviteUseOf(context.Context, int64) (*model.InviteUse, error)
	}](st); ok {
		if use, err := invites.InviteUseOf(ctx, u.TelegramID); err == nil && use != nil {
			out.InviteCode, out.InviteAt = use.Code, use.CreatedAt
		}
	}
}

// AdminWebUserRefs — имена пользователей по номерам (для строк журналов).
func (a *App) AdminWebUserRefs(ctx context.Context, ids []int64) map[int64]model.AdminUserRef {
	out := map[int64]model.AdminUserRef{}
	st := a.storeRef()
	if st == nil || len(ids) == 0 {
		return out
	}
	ref := a.userRefs(ctx, st, ids)
	for _, id := range ids {
		out[id] = ref(id)
	}
	return out
}

// ——— Журнал действий ———

// moscowDay — начало дня по Москве из даты ГГГГ-ММ-ДД.
func moscowDay(date string) (time.Time, bool) {
	t, err := time.ParseInLocation(time.DateOnly, date, displayTZ)
	return t, err == nil && t.Format(time.DateOnly) == date
}

// AdminWebAuditFiltered — журнал действий с отбором; даты — по Москве, как
// в отчёте и отборе платежей.
func (a *App) AdminWebAuditFiltered(ctx context.Context, f model.AdminAuditFilter, page int) ([]model.AdminAuditEntry, int, error) {
	if page < 0 || page > 100000 || (f.Source != "" && f.Source != "web" && f.Source != "telegram") || (f.From != "" && f.To != "" && f.From > f.To) {
		return nil, 0, model.ErrAdminBadQuery
	}
	if f.From != "" {
		day, ok := moscowDay(f.From)
		if !ok {
			return nil, 0, model.ErrAdminBadQuery
		}
		f.From = day.UTC().Format(time.RFC3339)
	}
	if f.To != "" {
		day, ok := moscowDay(f.To)
		if !ok {
			return nil, 0, model.ErrAdminBadQuery
		}
		f.To = day.AddDate(0, 0, 1).UTC().Format(time.RFC3339)
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	lister, ok := storeAs[interface {
		ListAdminAuditWhere(context.Context, model.AdminAuditFilter, int, int) ([]model.AdminAuditEntry, int, error)
	}](st)
	if !ok {
		return nil, 0, errInsightUnavailable
	}
	items, total, err := lister.ListAdminAuditWhere(ctx, f, 20, page*20)
	if err != nil {
		return nil, 0, err
	}
	a.auditActors(ctx, st, items)
	return items, total, nil
}

// auditActors подписывает, кто действовал.
func (a *App) auditActors(ctx context.Context, st storage.Storage, items []model.AdminAuditEntry) {
	ids := make([]int64, 0, len(items))
	for _, e := range items {
		if id, err := strconv.ParseInt(e.ActorID, 10, 64); err == nil && id != 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	ref := a.userRefs(ctx, st, ids)
	for i := range items {
		if id, err := strconv.ParseInt(items[i].ActorID, 10, 64); err == nil && id != 0 {
			r := ref(id)
			items[i].Actor = &r
		}
	}
}

// ——— Платежи ———

// adminPaymentScan — сколько платежей просматривается при отборе по виду
// или датам: их сравнивают с разобранным временем, а не строкой в базе.
const adminPaymentScan = 20000

var payMethodRe = regexp.MustCompile(`^[a-z_]{1,32}$`)

func validPaymentFilter(f model.PaymentFilter) bool {
	switch f.Status {
	case "", model.PaymentPaid, model.PaymentRejected, model.PaymentRefunded:
	default:
		return false
	}
	switch f.Kind {
	case "", "subscription", "topup", "trial", "grant", "balance", "pack", "pack_refund":
	default:
		return false
	}
	if f.Method != "" && !payMethodRe.MatchString(f.Method) {
		return false
	}
	for _, d := range []string{f.From, f.To} {
		if _, ok := moscowDay(d); d != "" && !ok {
			return false
		}
	}
	return f.From == "" || f.To == "" || f.From <= f.To
}

// AdminWebPaymentsFiltered — список платежей с отбором. truncated —
// просмотрены не все платежи (больше adminPaymentScan под отбором базы).
func (a *App) AdminWebPaymentsFiltered(ctx context.Context, f model.PaymentFilter, page int) ([]model.AdminWebPayment, int, bool, error) {
	if page < 0 || page > 100000 || !validPaymentFilter(f) {
		return nil, 0, false, model.ErrAdminBadQuery
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, false, errors.New("storage unavailable")
	}
	lister, ok := storeAs[interface {
		ListPaymentsWhere(context.Context, int64, string, string, int, int) ([]model.Payment, int, error)
	}](st)
	if !ok {
		return nil, 0, false, errInsightUnavailable
	}
	if f.Kind == "" && f.From == "" && f.To == "" {
		items, total, err := lister.ListPaymentsWhere(ctx, f.UserID, f.Status, f.Method, 20, page*20)
		if err != nil {
			return nil, 0, false, err
		}
		return a.adminPayments(ctx, st, items), total, false, nil
	}
	all, scanned, err := lister.ListPaymentsWhere(ctx, f.UserID, f.Status, f.Method, adminPaymentScan, 0)
	if err != nil {
		return nil, 0, false, err
	}
	from, _ := moscowDay(f.From)
	to, _ := moscowDay(f.To)
	to = to.AddDate(0, 0, 1)
	hits := all[:0]
	for i := range all {
		p := &all[i]
		if f.Kind != "" && adminPayKind(p) != f.Kind {
			continue
		}
		if f.From != "" || f.To != "" {
			at, ok := payStamp(p.CreatedAt)
			if !ok || (f.From != "" && at.Before(from)) || (f.To != "" && !at.Before(to)) {
				continue
			}
		}
		hits = append(hits, *p)
	}
	start := min(page*20, len(hits))
	return a.adminPayments(ctx, st, hits[start:min(start+20, len(hits))]), len(hits), scanned > adminPaymentScan, nil
}

// ——— Грейс ———

// logGraceOutcome записывает, чем кончился грейс. Сбой записи на сам грейс
// не влияет: это только итоги для веб-админки.
func (a *App) logGraceOutcome(ctx context.Context, g *model.GraceState, outcome string) {
	st := a.storeRef()
	if st == nil || g == nil || g.StartedAt == "" {
		return
	}
	w, ok := storeAs[interface {
		AddGraceOutcome(context.Context, model.GraceOutcome) error
	}](st)
	if !ok {
		return
	}
	ended := g.EndedAt
	if ended == "" {
		ended = time.Now().UTC().Format(time.RFC3339)
	}
	if err := w.AddGraceOutcome(ctx, model.GraceOutcome{TelegramID: g.TelegramID, StartedAt: g.StartedAt, EndedAt: ended, Outcome: outcome}); err != nil {
		a.log.Warn("грейс: запись итога", "tg_id", g.TelegramID, "err", err)
	}
}

// graceStats — итоги грейсов: за 30 дней (по дате окончания, а начатые —
// по дате начала) и за всё время.
func (a *App) graceStats(ctx context.Context, st storage.Storage) (last30, all *model.AdminGraceStats) {
	r, ok := storeAs[interface {
		GraceOutcomes(context.Context) ([]model.GraceOutcome, error)
	}](st)
	if !ok {
		return nil, nil
	}
	outcomes, err := r.GraceOutcomes(ctx)
	if err != nil {
		return nil, nil
	}
	active, err := st.ListGraces(ctx)
	if err != nil {
		return nil, nil
	}
	pays, err := st.PaidPayments(ctx)
	if err != nil {
		return nil, nil
	}
	// Покупки (не пополнения) по людям — чтобы понять, платил ли человек
	// во время грейса.
	bought := map[int64][]time.Time{}
	for i := range pays {
		if payKindOf(&pays[i]) == payKindTopUp {
			continue
		}
		if at, ok := parseStamp(pays[i].CreatedAt); ok {
			bought[pays[i].TelegramID] = append(bought[pays[i].TelegramID], at)
		}
	}
	since := time.Now().AddDate(0, 0, -30)
	last30, all = &model.AdminGraceStats{}, &model.AdminGraceStats{}
	started := func(raw string) {
		all.Started++
		if at, ok := parseStamp(raw); ok && at.After(since) {
			last30.Started++
		}
	}
	for _, g := range active {
		if g.Active() {
			started(g.StartedAt)
		}
	}
	for _, o := range outcomes {
		started(o.StartedAt)
		begin, okBegin := parseStamp(o.StartedAt)
		end, okEnd := parseStamp(o.EndedAt)
		add := func(s *model.AdminGraceStats) {
			switch o.Outcome {
			case model.GraceExpired:
				s.Expired++
			case model.GraceGranted, model.GraceChanged:
				paid := false
				if okBegin && okEnd {
					for _, at := range bought[o.TelegramID] {
						if !at.Before(begin) && !at.After(end.Add(time.Hour)) {
							paid = true
							break
						}
					}
				}
				if paid {
					s.Paid++
				} else {
					s.Renewed++
				}
			}
		}
		add(all)
		if okEnd && end.After(since) {
			add(last30)
		}
	}
	return last30, all
}
