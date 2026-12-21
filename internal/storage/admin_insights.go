package storage

import (
	"context"
	"strconv"
	"strings"

	"remnabot/internal/model"
)

// Чтения для сведений веб-админки: отборы платежей и журнала действий,
// приглашённые, промокоды и приглашение пользователя, итоги грейсов.

// ListPaymentsWhere — платежи с отбором по пользователю, статусу и способу
// (пустое значение не сужает), новые сверху.
func (b *base) ListPaymentsWhere(ctx context.Context, userID int64, status, method string, limit, offset int) ([]model.Payment, int, error) {
	var where []string
	var args []any
	add := func(cond string, value any) {
		args = append(args, value)
		where = append(where, cond+" = "+b.ph(len(args)))
	}
	if userID != 0 {
		add("telegram_id", userID)
	}
	if status != "" {
		add("status", status)
	}
	if method != "" {
		add("method", method)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	// #nosec G202 -- в запрос подставляются только имена колонок и placeholder драйвера
	if err := b.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM payments"+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	// #nosec G202 -- в запрос подставляются только имена колонок и placeholder драйвера
	rows, err := b.db.QueryContext(ctx, "SELECT "+paymentCols+" FROM payments"+clause+
		" ORDER BY created_at DESC, id DESC LIMIT "+b.ph(len(args)-1)+" OFFSET "+b.ph(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.Payment
	for rows.Next() {
		var p model.Payment
		var snapRaw string
		if err := rows.Scan(&p.ID, &p.TelegramID, &p.Method, &p.Months, &p.Amount, &p.Status, &p.Comment, &p.ExtID, &p.CreatedAt, &snapRaw); err != nil {
			return nil, 0, err
		}
		p.Snapshot = model.DecodePlanSnapshot(snapRaw)
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// adminAuditUserActions — действия, у которых цель — пользователь: веб
// (маршруты /users/ и /whitelist/) и бот (usr:, adm:u…, adm:w…).
const adminAuditUserActions = "(action LIKE '%/users/%' OR action LIKE '%/whitelist/%' OR action LIKE 'usr:%' OR action LIKE 'adm:u%' OR action LIKE 'adm:w%')"

// ListAdminAuditWhere — журнал действий администратора с отбором.
func (b *base) ListAdminAuditWhere(ctx context.Context, f model.AdminAuditFilter, limit, offset int) ([]model.AdminAuditEntry, int, error) {
	var where []string
	var args []any
	add := func(cond string, value any) {
		args = append(args, value)
		where = append(where, cond+" "+b.ph(len(args)))
	}
	if f.Source != "" {
		add("source =", f.Source)
	}
	if f.ActorID != 0 {
		add("actor_id =", f.ActorID)
	}
	if f.UserID != 0 {
		add("target =", int64String(f.UserID))
		where[len(where)-1] += " AND " + adminAuditUserActions
	}
	if f.From != "" {
		add("created_at >=", f.From)
	}
	if f.To != "" {
		// Конец дня включительно: время в журнале — RFC3339, «T…» больше даты.
		add("created_at <", f.To+"T99")
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	// #nosec G202 -- в запрос подставляются только условия из списка выше и placeholder драйвера
	if err := b.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM admin_audit"+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	// #nosec G202 -- в запрос подставляются только условия из списка выше и placeholder драйвера
	rows, err := b.db.QueryContext(ctx, "SELECT id, actor_id, source, action, target, status, created_at FROM admin_audit"+clause+
		" ORDER BY id DESC LIMIT "+b.ph(len(args)-1)+" OFFSET "+b.ph(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.AdminAuditEntry
	for rows.Next() {
		var e model.AdminAuditEntry
		var id, actor int64
		if err := rows.Scan(&id, &actor, &e.Source, &e.Action, &e.Target, &e.Status, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		e.ID, e.ActorID = int64String(id), int64String(actor)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// ListReferrals — кого пригласил человек: новые сверху; Paid — была хоть
// одна оплата, кроме триала и выдачи админом (как в топе рефералов).
func (b *base) ListReferrals(ctx context.Context, referrerID int64, limit, offset int) ([]model.ReferralRow, int, error) {
	var total int
	if err := b.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM users WHERE referred_by = "+b.ph(1), referrerID).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 || limit <= 0 {
		return nil, total, nil
	}
	rows, err := b.db.QueryContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значения передаются биндовыми параметрами
		"SELECT u.telegram_id, u.created_at, EXISTS (SELECT 1 FROM payments p WHERE p.telegram_id = u.telegram_id AND p.status = "+b.ph(1)+
			" AND p.method <> "+b.ph(2)+" AND p.method <> "+b.ph(3)+") FROM users u WHERE u.referred_by = "+b.ph(4)+
			" ORDER BY u.created_at DESC, u.telegram_id LIMIT "+b.ph(5)+" OFFSET "+b.ph(6),
		model.PaymentPaid, model.PayMethodTrial, model.PayMethodGrant, referrerID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []model.ReferralRow
	for rows.Next() {
		var r model.ReferralRow
		if err := rows.Scan(&r.TelegramID, &r.CreatedAt, &r.Paid); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// PromoRedemptionsOf — промокоды, которые активировал человек, новые сверху.
func (b *base) PromoRedemptionsOf(ctx context.Context, telegramID int64, limit int) ([]model.AdminUserPromo, error) {
	rows, err := b.db.QueryContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значения передаются биндовыми параметрами
		"SELECT code, created_at, source FROM promo_redemptions WHERE telegram_id = "+b.ph(1)+
			" ORDER BY created_at DESC, code LIMIT "+b.ph(2), telegramID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.AdminUserPromo
	for rows.Next() {
		var p model.AdminUserPromo
		if err := rows.Scan(&p.Code, &p.CreatedAt, &p.Source); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// InviteUseOf — по какому приглашению пришёл человек; nil — не по приглашению.
func (b *base) InviteUseOf(ctx context.Context, telegramID int64) (*model.InviteUse, error) {
	rows, err := b.db.QueryContext(ctx,
		"SELECT code, telegram_id, created_at FROM invite_uses WHERE telegram_id = "+b.ph(1)+" ORDER BY created_at LIMIT 1", telegramID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var u model.InviteUse
	if err := rows.Scan(&u.Code, &u.TelegramID, &u.CreatedAt); err != nil {
		return nil, err
	}
	return &u, rows.Err()
}

// InvitedUserIDs — все, кто пришёл по приглашению.
func (b *base) InvitedUserIDs(ctx context.Context) (map[int64]bool, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT DISTINCT telegram_id FROM invite_uses")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// PaymentsByStatus — все платежи со статусом (для возвратов в отчёте).
func (b *base) PaymentsByStatus(ctx context.Context, status string) ([]model.Payment, error) {
	out, _, err := b.ListPaymentsWhere(ctx, 0, status, "", 1<<30, 0)
	return out, err
}

// AddGraceOutcome записывает, чем кончился грейс; повтор той же строки
// ничего не меняет.
func (b *base) AddGraceOutcome(ctx context.Context, g model.GraceOutcome) error {
	_, err := b.db.ExecContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значения передаются биндовыми параметрами
		"INSERT INTO grace_log (telegram_id, started_at, ended_at, outcome) VALUES ("+b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+", "+b.ph(4)+
			") ON CONFLICT (telegram_id, started_at) DO NOTHING",
		g.TelegramID, g.StartedAt, g.EndedAt, g.Outcome)
	return err
}

// GraceOutcomes — законченные грейсы, все.
func (b *base) GraceOutcomes(ctx context.Context) ([]model.GraceOutcome, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT telegram_id, started_at, ended_at, outcome FROM grace_log")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.GraceOutcome
	for rows.Next() {
		var g model.GraceOutcome
		if err := rows.Scan(&g.TelegramID, &g.StartedAt, &g.EndedAt, &g.Outcome); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func int64String(v int64) string { return strconv.FormatInt(v, 10) }
