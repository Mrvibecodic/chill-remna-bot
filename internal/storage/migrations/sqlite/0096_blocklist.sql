-- Список блокировок, загруженный администратором: кого не пускать в бота, даже
-- если он ещё ни разу не заходил.
CREATE TABLE IF NOT EXISTS blocklist (
    telegram_id INTEGER PRIMARY KEY,
    reason      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT ''
)
