package storage

import (
	"context"
	"errors"
	"strconv"

	"remnabot/internal/model"
)

func accessQueueFields(kind string) (column, pending string) {
	switch kind {
	case model.AdminAccessRequestP2P:
		return "p2p_access_requested_at", "p2p_approved = 0"
	case model.AdminAccessRequestCabinet:
		return "web_access_requested_at", "web_approved = 0 AND web_denied = 0"
	default:
		return "", ""
	}
}

func (b *base) RecordAccessRequest(ctx context.Context, kind string, telegramID int64) error {
	column, pending := accessQueueFields(kind)
	if column == "" || telegramID == 0 {
		return errors.New("invalid access request")
	}
	// #nosec G202 -- column and condition are selected from fixed SQL fragments above.
	_, err := b.db.ExecContext(ctx, "UPDATE users SET "+column+" = "+b.ph(1)+
		" WHERE telegram_id = "+b.ph(2)+" AND "+column+" = '' AND "+pending,
		nowStr(), telegramID)
	return err
}

func (b *base) ListAccessRequests(ctx context.Context, kind string, limit, offset int) ([]model.AdminAccessRequest, int, error) {
	column, pending := accessQueueFields(kind)
	if column == "" || limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, errors.New("invalid access queue")
	}
	where := " FROM users WHERE " + column + " <> '' AND " + pending
	var total int
	// #nosec G202 -- where consists of fixed SQL fragments.
	if err := b.db.QueryRowContext(ctx, "SELECT COUNT(*)"+where).Scan(&total); err != nil {
		return nil, 0, err
	}
	// #nosec G202 -- column and condition come from accessQueueFields; pagination is parameterized.
	rows, err := b.db.QueryContext(ctx, "SELECT telegram_id, first_name, username, COALESCE((SELECT email FROM web_users WHERE tg_id = users.telegram_id), ''), "+column+where+
		" ORDER BY "+column+" DESC, telegram_id DESC LIMIT "+b.ph(1)+" OFFSET "+b.ph(2), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []model.AdminAccessRequest{}
	for rows.Next() {
		var item model.AdminAccessRequest
		var id int64
		if err := rows.Scan(&id, &item.Name, &item.Username, &item.Email, &item.RequestedAt); err != nil {
			return nil, 0, err
		}
		item.UserID = strconv.FormatInt(id, 10)
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (b *base) DecideAccessRequest(ctx context.Context, kind string, telegramID int64, requestedAt string, approve bool) (bool, error) {
	column, pending := accessQueueFields(kind)
	if column == "" || telegramID == 0 || requestedAt == "" {
		return false, errors.New("invalid access decision")
	}
	set := "p2p_approved = " + b.ph(1)
	args := []any{boolToInt(approve)}
	if kind == model.AdminAccessRequestCabinet {
		set = "web_approved = " + b.ph(1) + ", web_denied = " + b.ph(2)
		args = append(args, boolToInt(!approve))
	}
	n := len(args)
	args = append(args, telegramID, requestedAt)
	// #nosec G202 -- column, set and condition are fixed SQL fragments; values are parameterized.
	res, err := b.db.ExecContext(ctx, "UPDATE users SET "+set+", "+column+" = '' WHERE telegram_id = "+b.ph(n+1)+
		" AND "+column+" = "+b.ph(n+2)+" AND "+pending, args...)
	if err != nil {
		return false, err
	}
	rows, err := res.RowsAffected()
	return rows == 1, err
}
