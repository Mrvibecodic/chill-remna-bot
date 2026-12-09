# Браузерные тесты кабинета администратора

Страница и скрипты берутся из `internal/web`, API подменяется заглушкой (`harness.js`).

```bash
cd internal/web/admin_e2e
npm install
npx playwright install chromium   # или CHROME_PATH=/путь/к/chrome
npx playwright test
```

- `smoke.spec.js` — каждый раздел открывается без ошибок скриптов, на английском нет русского текста интерфейса.
- `helpers.spec.js` — общие помощники на живых разделах: отправка файлов и скачивание, итог сохранения в карточке, листание, способы оплаты, кнопки меню, карточка пользователя.
- `scenarios.spec.js` — сценарии исправлений этапов 1–5 (CSRF, запоздалые ответы, блокировка сохранения до загрузки, решения со сверкой, пустые числа, токен при смене панели и т. д.).

Сценарии проходят и на прежней странице: `ADMIN_PAGE=old ADMIN_OLD_HTML=/путь/к/старому/admin.html npx playwright test scenarios.spec.js --project=desktop`.
