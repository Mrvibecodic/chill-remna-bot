-- Ключ прямой ссылки на тариф ('' — ключом служит код тарифа).
ALTER TABLE plans ADD COLUMN link_key TEXT NOT NULL DEFAULT '';
