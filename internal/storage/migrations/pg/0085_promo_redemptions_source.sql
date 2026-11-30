-- Где активирован промокод: bot, miniapp, web ('' — до появления колонки или импорт).
ALTER TABLE promo_redemptions ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT '';
