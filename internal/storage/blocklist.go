package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"remnabot/internal/model"
)

// blocklistBatch — сколько записей уходит одной вставкой.
const blocklistBatch = 300

// ImportBlocklist добавляет записи в список блокировок. Кто уже есть в боте,
// в список не попадает: решение о действующем клиенте остаётся за админом.
// У записи, которая уже была в списке, обновляется причина.
func (b *base) ImportBlocklist(ctx context.Context, entries []model.BlocklistEntry) (model.BlocklistImport, error) {
	var res model.BlocklistImport
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()
	users, err := idFlags(ctx, tx, "SELECT telegram_id, blocked FROM users WHERE telegram_id > 0")
	if err != nil {
		return res, err
	}
	listed, err := idFlags(ctx, tx, "SELECT telegram_id, 1 FROM blocklist")
	if err != nil {
		return res, err
	}
	now := nowStr()
	seen := make(map[int64]bool, len(entries))
	var fresh []model.BlocklistEntry
	for _, e := range entries {
		if seen[e.TelegramID] {
			continue
		}
		seen[e.TelegramID] = true
		blocked, registered := users[e.TelegramID]
		switch {
		case listed[e.TelegramID]:
			res.Known++
			if e.Reason == "" {
				continue
			}
		case blocked:
			res.Known++
		case registered:
			res.Registered = append(res.Registered, e.TelegramID)
			continue
		default:
			res.Added++
		}
		fresh = append(fresh, e)
	}
	for len(fresh) > 0 {
		n := min(len(fresh), blocklistBatch)
		var q strings.Builder
		q.WriteString("INSERT INTO blocklist (telegram_id, reason, created_at) VALUES ")
		args := make([]any, 0, n*3)
		for i, e := range fresh[:n] {
			if i > 0 {
				q.WriteString(", ")
			}
			q.WriteString("(" + b.ph(i*3+1) + ", " + b.ph(i*3+2) + ", " + b.ph(i*3+3) + ")")
			args = append(args, e.TelegramID, e.Reason, now)
		}
		q.WriteString(" ON CONFLICT (telegram_id) DO UPDATE SET reason = excluded.reason")
		if _, err := tx.ExecContext(ctx, q.String(), args...); err != nil {
			return model.BlocklistImport{}, err
		}
		fresh = fresh[n:]
	}
	if err := tx.Commit(); err != nil {
		return model.BlocklistImport{}, err
	}
	return res, nil
}

func idFlags(ctx context.Context, tx *sql.Tx, query string) (map[int64]bool, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var flag int
		if err := rows.Scan(&id, &flag); err != nil {
			return nil, err
		}
		out[id] = flag != 0
	}
	return out, rows.Err()
}

// BlocklistReason — есть ли ID в списке блокировок и с какой причиной.
func (b *base) BlocklistReason(ctx context.Context, telegramID int64) (reason string, listed bool, err error) {
	err = b.db.QueryRowContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значение telegramID передаётся биндовым параметром
		"SELECT reason FROM blocklist WHERE telegram_id = "+b.ph(1), telegramID).Scan(&reason)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return reason, err == nil, err
}

// ApplyBlocklist блокирует в боте того, кто есть в списке: его видно среди
// пользователей, и доступ возвращается обычной разблокировкой в карточке.
// Список проверяется той же командой: снятая тем временем запись никого не
// заблокирует.
func (b *base) ApplyBlocklist(ctx context.Context, telegramID int64) error {
	_, err := b.db.ExecContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значения передаются биндовыми параметрами
		"INSERT INTO users (telegram_id, p2p_approved, blocked, created_at) "+
			"SELECT telegram_id, 0, 1, "+b.ph(1)+" FROM blocklist WHERE telegram_id = "+b.ph(2)+" "+
			"ON CONFLICT (telegram_id) DO UPDATE SET blocked = 1",
		nowStr(), telegramID)
	return err
}

func (b *base) RemoveBlocklistID(ctx context.Context, telegramID int64) (bool, error) {
	res, err := b.db.ExecContext(ctx,
		// #nosec G202 -- b.ph выдаёт только placeholder драйвера ($1/?), значение telegramID передаётся биндовым параметром
		"DELETE FROM blocklist WHERE telegram_id = "+b.ph(1), telegramID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// CountBlocklist — сколько ID в списке блокировок.
func (b *base) CountBlocklist(ctx context.Context) (int, error) {
	var n int
	err := b.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM blocklist").Scan(&n)
	return n, err
}

// ClearBlocklist опустошает список. Кто по нему уже заблокирован в боте,
// остаётся заблокированным.
func (b *base) ClearBlocklist(ctx context.Context) (int64, error) {
	res, err := b.db.ExecContext(ctx, "DELETE FROM blocklist")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
