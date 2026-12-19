-- Грейс после окончания оплаченного срока: параметры учётки до грейса и
-- выставленные грейсом, чтобы вернуть прежние по его окончании.
CREATE TABLE IF NOT EXISTS grace_users (
    telegram_id INTEGER PRIMARY KEY,
    paid_expire TEXT NOT NULL,
    grace_until TEXT NOT NULL,
    params TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT NOT NULL DEFAULT ''
)
