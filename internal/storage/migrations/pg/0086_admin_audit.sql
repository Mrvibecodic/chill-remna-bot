CREATE TABLE IF NOT EXISTS admin_audit (
    id BIGINT PRIMARY KEY,
    actor_id BIGINT NOT NULL,
    source TEXT NOT NULL,
    action TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    status INTEGER NOT NULL,
    created_at TEXT NOT NULL
)
