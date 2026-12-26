-- История проверок геочека: точка на каждую удачную проверку ноды. data —
-- адрес, репутация и что изменилось с прошлой проверки; sent — об изменениях
-- уже сообщено тем, кто за ними следит.
CREATE TABLE IF NOT EXISTS geo_history (
    node_uuid TEXT NOT NULL,
    checked_at TEXT NOT NULL,
    data TEXT NOT NULL DEFAULT '{}',
    sent INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (node_uuid, checked_at)
)
