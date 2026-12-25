package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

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

// SaveGeoReport записывает удачную проверку ноды.
func (b *base) SaveGeoReport(ctx context.Context, r *model.GeoReport) error {
	if r == nil || r.NodeUUID == "" {
		return errors.New("геочек: пустая нода")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = b.db.ExecContext(ctx,
		"INSERT INTO geo_reports (node_uuid, checked_at, tried_at, error, data, detail) VALUES ("+
			b.ph(1)+", "+b.ph(2)+", "+b.ph(3)+", '', "+b.ph(4)+", "+b.ph(5)+") "+
			"ON CONFLICT (node_uuid) DO UPDATE SET checked_at = excluded.checked_at, tried_at = excluded.tried_at, error = '', data = excluded.data, detail = excluded.detail",
		r.NodeUUID, r.CheckedAt, r.CheckedAt, string(data), string(r.Detail))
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

// DeleteGeoReport убирает отчёт ноды, которой в панели больше нет.
func (b *base) DeleteGeoReport(ctx context.Context, nodeUUID string) error {
	_, err := b.db.ExecContext(ctx, "DELETE FROM geo_reports WHERE node_uuid = "+b.ph(1), nodeUUID)
	return err
}

// ListGeoWatch — сервисы, об изменениях которых просит сообщать человек.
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

// SetGeoWatch включает или выключает уведомления о сервисе.
func (b *base) SetGeoWatch(ctx context.Context, tgID int64, service string, on bool) error {
	query := "DELETE FROM geo_watch WHERE telegram_id = " + b.ph(1) + " AND service = " + b.ph(2)
	if on {
		query = "INSERT INTO geo_watch (telegram_id, service) VALUES (" + b.ph(1) + ", " + b.ph(2) + ") ON CONFLICT DO NOTHING"
	}
	_, err := b.db.ExecContext(ctx, query, tgID, service)
	return err
}

// GeoWatchers — все, кто следит за сервисами: пользователь → сервисы.
func (b *base) GeoWatchers(ctx context.Context) (map[int64][]string, error) {
	rows, err := b.db.QueryContext(ctx, "SELECT telegram_id, service FROM geo_watch ORDER BY telegram_id, service")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var tgID int64
		var service string
		if err := rows.Scan(&tgID, &service); err != nil {
			return nil, err
		}
		out[tgID] = append(out[tgID], service)
	}
	return out, rows.Err()
}
