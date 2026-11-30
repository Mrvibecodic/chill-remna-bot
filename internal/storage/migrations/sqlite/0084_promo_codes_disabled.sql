-- Промокод отключён админом (1): активировать нельзя, сам код и активации остаются.
ALTER TABLE promo_codes ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
