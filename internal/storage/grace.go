package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"remnabot/internal/model"
)

// graceParams — колонка params: параметры учётки до грейса и выставленные им.
type graceParams struct {
	Orig    model.GraceParams `json:"orig"`
	Applied model.GraceParams `json:"applied"`
}

const graceCols = "telegram_id, paid_expire, grace_until, params, started_at, ended_at"

func scanGrace(sc interface{ Scan(...any) error }) (*model.GraceState, error) {
	var g model.GraceState
	var params string
	if err := sc.Scan(&g.TelegramID, &g.PaidExpire, &g.GraceUntil, &params, &g.StartedAt, &g.EndedAt); err != nil {
		return nil, err
	}
	var p graceParams
	if err := json.Unmarshal([]byte(params), &p); err != nil {
		return nil, err
	}
	g.Orig, g.Applied = p.Orig, p.Applied
	return &g, nil
}

func (b *base) GetGrace(ctx context.Context, telegramID int64) (*model.GraceState, error) {
	g, err := scanGrace(b.db.QueryRowContext(ctx,
		"SELECT "+graceCols+" FROM grace_users WHERE telegram_id = "+b.ph(1), telegramID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return g, err
}

// SaveGrace пишет строку грейса целиком (новый грейс заменяет прежнюю).
func (b *base) SaveGrace(ctx context.Context, g *model.GraceState) error {
	if g == nil || g.TelegramID == 0 {
		return errors.New("грейс: пустой пользователь")
	}
	params, err := json.Marshal(graceParams{Orig: g.Orig, Applied: g.Applied})
	if err != nil {
		return err
	}
	_, err = b.db.ExecContext(ctx,
		"INSERT INTO grace_users ("+graceCols+") VALUES ("+b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+", "+b.ph(4)+", "+b.ph(5)+", "+b.ph(6)+") "+
			"ON CONFLICT (telegram_id) DO UPDATE SET paid_expire = excluded.paid_expire, grace_until = excluded.grace_until, "+
			"params = excluded.params, started_at = excluded.started_at, ended_at = excluded.ended_at",
		g.TelegramID, g.PaidExpire, g.GraceUntil, string(params), g.StartedAt, g.EndedAt)
	return err
}

func (b *base) EndGrace(ctx context.Context, telegramID int64, at string) error {
	_, err := b.db.ExecContext(ctx,
		"UPDATE grace_users SET ended_at = "+b.ph(1)+" WHERE telegram_id = "+b.ph(2), at, telegramID)
	return err
}

func (b *base) DeleteGrace(ctx context.Context, telegramID int64) error {
	_, err := b.db.ExecContext(ctx, "DELETE FROM grace_users WHERE telegram_id = "+b.ph(1), telegramID)
	return err
}

func (b *base) ListGraces(ctx context.Context) ([]model.GraceState, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT "+graceCols+" FROM grace_users")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.GraceState
	for rows.Next() {
		g, err := scanGrace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

func (b *base) CountActiveGraces(ctx context.Context) (int, error) {
	var n int
	err := b.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM grace_users WHERE ended_at = ''").Scan(&n)
	return n, err
}

// PurgeEndedGraces убирает давно завершённые грейсы: их строка нужна, только
// пока панель отмечает истечение самого грейса.
func (b *base) PurgeEndedGraces(ctx context.Context, before string) error {
	_, err := b.db.ExecContext(ctx,
		"DELETE FROM grace_users WHERE ended_at <> '' AND ended_at < "+b.ph(1), before)
	return err
}

func (b *base) GraceCandidates(ctx context.Context) ([]model.User, error) {
	rows, err := b.db.QueryContext(ctx,
		"SELECT telegram_id, sub_expire_at, notify_kind FROM users "+
			"WHERE sub_expire_at <> '' AND blocked = 0 AND telegram_id <> 0 AND notify_kind <> 'trial'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.TelegramID, &u.SubExpireAt, &u.NotifyKind); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
