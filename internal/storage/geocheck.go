package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"remnabot/internal/model"
)

// ListGeoReports — последние отчёты геочека, по одному на ноду.
func (b *base) ListGeoReports(ctx context.Context) ([]model.GeoReport, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT node_uuid, checked_at, tried_at, error, data FROM geo_reports")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.GeoReport
	for rows.Next() {
		var r model.GeoReport
		var data string
		if err := rows.Scan(&r.NodeUUID, &r.CheckedAt, &r.TriedAt, &r.Error, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// geoHistoryDays — сколько хранить историю проверок.
const geoHistoryDays = 180

// SaveGeoReport записывает удачную проверку ноды и точки её истории. Точка,
// которая уже есть, не меняется.
func (b *base) SaveGeoReport(ctx context.Context, r *model.GeoReport, points ...model.GeoPoint) error {
	if r == nil || r.NodeUUID == "" {
		return errors.New("геочек: пустая нода")
	}
	at, err := time.Parse(time.RFC3339, r.CheckedAt)
	if err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO geo_reports (node_uuid, checked_at, tried_at, error, data, detail) VALUES ("+
			b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+", '', "+b.ph(4)+", "+b.ph(5)+") "+
			"ON CONFLICT (node_uuid) DO UPDATE SET checked_at = excluded.checked_at, tried_at = excluded.tried_at, error = '', data = excluded.data, detail = excluded.detail",
		r.NodeUUID, r.CheckedAt, r.CheckedAt, string(data), string(r.Detail)); err != nil {
		return err
	}
	for _, p := range points {
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO geo_history (node_uuid, checked_at, data) VALUES ("+
			b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+") ON CONFLICT DO NOTHING", p.NodeUUID, p.CheckedAt, string(data)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM geo_history WHERE checked_at < "+b.ph(1),
		at.UTC().AddDate(0, 0, -geoHistoryDays).Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// ListGeoPoints — история проверок: до limit последних точек на ноду, от новых к
// старым.
func (b *base) ListGeoPoints(ctx context.Context, limit int) (map[string][]model.GeoPoint, error) {
	list, err := b.geoPoints(ctx, "SELECT node_uuid, checked_at, data FROM ("+
		"SELECT node_uuid, checked_at, data, ROW_NUMBER() OVER (PARTITION BY node_uuid ORDER BY checked_at DESC) AS n FROM geo_history"+
		") AS h WHERE n <= "+b.ph(1)+" ORDER BY checked_at DESC", limit)
	out := map[string][]model.GeoPoint{}
	for _, p := range list {
		out[p.NodeUUID] = append(out[p.NodeUUID], p)
	}
	return out, err
}

// UnsentGeoPoints — проверки, об изменениях в которых ещё не сообщено, от старых
// к новым.
func (b *base) UnsentGeoPoints(ctx context.Context) ([]model.GeoPoint, error) {
	return b.geoPoints(ctx, "SELECT node_uuid, checked_at, data FROM geo_history WHERE sent = 0 ORDER BY checked_at")
}

func (b *base) geoPoints(ctx context.Context, query string, args ...any) ([]model.GeoPoint, error) {
	rows, err := b.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.GeoPoint
	for rows.Next() {
		var p model.GeoPoint
		var data string
		if err := rows.Scan(&p.NodeUUID, &p.CheckedAt, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkGeoSent отмечает, что об изменениях до проверки upTo сообщено всем.
func (b *base) MarkGeoSent(ctx context.Context, upTo string) error {
	_, err := b.db.ExecContext(ctx, "UPDATE geo_history SET sent = 1 WHERE sent = 0 AND checked_at <= "+b.ph(1), upTo)
	return err
}

// SetGeoSeen — то же для одного человека: остальным ещё не сообщено. Отмеченное
// им после upTo не трогается.
func (b *base) SetGeoSeen(ctx context.Context, tgID int64, upTo string) error {
	_, err := b.db.ExecContext(ctx, "UPDATE geo_watch SET seen_at = "+b.ph(1)+" WHERE telegram_id = "+b.ph(2)+" AND seen_at < "+b.ph(3), upTo, tgID, upTo)
	return err
}

// SaveGeoFailure записывает неудачную попытку; прежний отчёт остаётся.
func (b *base) SaveGeoFailure(ctx context.Context, nodeUUID, at, reason string) error {
	_, err := b.db.ExecContext(ctx,
		"INSERT INTO geo_reports (node_uuid, tried_at, error) VALUES ("+b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+") "+
			"ON CONFLICT (node_uuid) DO UPDATE SET tried_at = excluded.tried_at, error = excluded.error",
		nodeUUID, at, reason)
	return err
}

// GeoReportDetail — полный отчёт ноды; пусто — его нет. В общем списке он не
// читается: это десятки килобайт на ноду, а нужен он одному окну веб-админки.
func (b *base) GeoReportDetail(ctx context.Context, nodeUUID string) (json.RawMessage, error) {
	var detail string
	err := b.db.QueryRowContext(ctx, "SELECT detail FROM geo_reports WHERE node_uuid = "+b.ph(1), nodeUUID).Scan(&detail)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return json.RawMessage(detail), err
}

// DeleteGeoReport убирает отчёт и историю ноды, которой в панели больше нет.
func (b *base) DeleteGeoReport(ctx context.Context, nodeUUID string) error {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM geo_reports WHERE node_uuid = "+b.ph(1), nodeUUID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM geo_history WHERE node_uuid = "+b.ph(1), nodeUUID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListGeoWatch — источники, об изменениях которых просит сообщать человек.
func (b *base) ListGeoWatch(ctx context.Context, tgID int64) ([]string, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT service FROM geo_watch WHERE telegram_id = "+b.ph(1)+" ORDER BY service", tgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var service string
		if err := rows.Scan(&service); err != nil {
			return nil, err
		}
		out = append(out, service)
	}
	return out, rows.Err()
}

// SetGeoWatch включает или выключает уведомления об источнике. at — сейчас: о
// том, что изменилось раньше, не сообщается.
func (b *base) SetGeoWatch(ctx context.Context, tgID int64, source string, on bool, at string) error {
	if !on {
		_, err := b.db.ExecContext(ctx, "DELETE FROM geo_watch WHERE telegram_id = "+b.ph(1)+" AND service = "+b.ph(2), tgID, source)
		return err
	}
	_, err := b.db.ExecContext(ctx, "INSERT INTO geo_watch (telegram_id, service, seen_at) VALUES ("+b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+") ON CONFLICT DO NOTHING", tgID, source, at)
	return err
}

// GeoWatchers — все, кто за чем-нибудь следит: человек → источник → до какой
// проверки о нём уже сообщили.
func (b *base) GeoWatchers(ctx context.Context) (map[int64]map[string]string, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT telegram_id, service, seen_at FROM geo_watch")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]string{}
	for rows.Next() {
		var tgID int64
		var source, seen string
		if err := rows.Scan(&tgID, &source, &seen); err != nil {
			return nil, err
		}
		if out[tgID] == nil {
			out[tgID] = map[string]string{}
		}
		out[tgID][source] = seen
	}
	return out, rows.Err()
}
