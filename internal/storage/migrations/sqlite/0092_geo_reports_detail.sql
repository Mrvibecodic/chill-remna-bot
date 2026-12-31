-- Полный отчёт геочека для администратора; пусто — отчёт снят до этой колонки.
ALTER TABLE geo_reports ADD COLUMN detail TEXT NOT NULL DEFAULT '';
