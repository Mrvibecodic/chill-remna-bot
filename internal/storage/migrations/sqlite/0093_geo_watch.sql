-- «Мои сервисы»: о каких сервисах геочека человек просит сообщать.
CREATE TABLE IF NOT EXISTS geo_watch (
    telegram_id INTEGER NOT NULL,
    service TEXT NOT NULL,
    PRIMARY KEY (telegram_id, service)
)
