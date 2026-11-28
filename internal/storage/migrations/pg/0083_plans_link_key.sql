-- Ключ прямой ссылки на тариф ('' — ключом служит код тарифа).
ALTER TABLE plans ADD COLUMN IF NOT EXISTS link_key TEXT NOT NULL DEFAULT '';
