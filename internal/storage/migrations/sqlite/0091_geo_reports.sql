-- Геочек нод: последний отчёт на ноду. checked_at — когда отчёт получен
-- (пусто — удачной проверки ещё не было), tried_at и error — последняя попытка
-- и её сбой.
CREATE TABLE IF NOT EXISTS geo_reports (
    node_uuid TEXT NOT NULL PRIMARY KEY,
    checked_at TEXT NOT NULL DEFAULT '',
    tried_at TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    data TEXT NOT NULL DEFAULT '{}'
)
