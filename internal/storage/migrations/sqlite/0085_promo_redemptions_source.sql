-- Где активирован промокод: bot, miniapp, web ('' — до появления колонки или импорт).
ALTER TABLE promo_redemptions ADD COLUMN source TEXT NOT NULL DEFAULT '';
