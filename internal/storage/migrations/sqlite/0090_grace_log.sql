-- Чем кончился грейс: для итогов в веб-админке. Строка на каждый
-- законченный грейс; outcome — granted (выдан срок: покупка, бонус,
-- выдача админом), changed (срок изменён в панели), expired (грейс истёк),
-- gone (учётки в панели больше нет).
CREATE TABLE IF NOT EXISTS grace_log (
    telegram_id INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT NOT NULL,
    outcome TEXT NOT NULL,
    PRIMARY KEY (telegram_id, started_at)
)
