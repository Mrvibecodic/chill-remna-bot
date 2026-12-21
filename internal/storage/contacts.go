package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"remnabot/internal/model"
)

// scanListedUser читает строку списка пользователей (ListUsers, SearchUsers).
func scanListedUser(rows *sql.Rows) (model.User, error) {
	var u model.User
	var p2p, blocked, whitelisted, webApproved, webDenied int
	var trial sql.NullString
	var snapRaw string
	err := rows.Scan(&u.TelegramID, &u.Username, &u.FirstName, &p2p, &blocked, &u.CreatedAt, &u.SubExpireAt, &u.NotifyKind,
		&whitelisted, &webApproved, &webDenied, &u.Balance, &u.ReferredBy, &trial, &snapRaw)
	u.P2PApproved, u.Blocked, u.Whitelisted = p2p != 0, blocked != 0, whitelisted != 0
	u.WebApproved, u.WebDenied = webApproved != 0, webDenied != 0
	u.TrialUsedAt, u.Snapshot = trial.String, model.DecodePlanSnapshot(snapRaw)
	return u, err
}

// listedUserExtra — колонки строки списка сверх имени и состояния: баланс,
// пригласивший, триал и условия сделки (для тарифа, сортировки и отчёта в
// веб-админке). prefix — псевдоним таблицы с точкой или пусто.
func listedUserExtra(prefix string) string {
	return prefix + "balance, " + prefix + "referred_by, " + prefix + "trial_used_at, " + prefix + "plan_snapshot"
}

// userContactsBatch — сколько номеров в одном запросе: у sqlite есть потолок
// на число параметров.
const userContactsBatch = 400

func (b *base) UserContacts(ctx context.Context, ids []int64) (map[int64]model.UserContact, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	out := make(map[int64]model.UserContact, len(ids))
	for batch := range slices.Chunk(ids, userContactsBatch) {
		if err := b.userContactsBatch(ctx, batch, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (b *base) userContactsBatch(ctx context.Context, ids []int64, out map[int64]model.UserContact) error {
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i], args[i] = b.ph(i+1), id
	}
	// #nosec G202 -- в запрос подставляются только placeholder драйвера, номера передаются параметрами
	rows, err := b.db.QueryContext(ctx, "SELECT u.telegram_id, u.first_name, u.username, COALESCE(w.email, '') "+
		"FROM users u LEFT JOIN web_users w ON w.tg_id = u.telegram_id WHERE u.telegram_id IN ("+strings.Join(marks, ", ")+")", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var c model.UserContact
		if err := rows.Scan(&id, &c.Name, &c.Username, &c.Email); err != nil {
			return err
		}
		out[id] = c
	}
	return rows.Err()
}

func (b *base) SwapBalance(ctx context.Context, telegramID int64, expected, next int64) (bool, error) {
	if next < 0 {
		return false, errors.New("баланс не может быть отрицательным")
	}
	res, err := b.db.ExecContext(ctx, "UPDATE users SET balance = "+b.ph(1)+" WHERE telegram_id = "+b.ph(2)+" AND balance = "+b.ph(3),
		next, telegramID, expected)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
