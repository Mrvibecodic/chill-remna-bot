// Сценарии исправлений этапов 1–5 на уровне страницы. Проходят и на прежней
// странице (ADMIN_PAGE=old ADMIN_OLD_HTML=…), и на новой.
const {test} = require('@playwright/test');
const {MODE, setup, start, open, expect, PLAN} = require('./harness');

test.beforeEach(({}, info) => {
  test.skip(MODE === 'old' && info.project.name !== 'desktop', 'прежняя страница проверяется на ПК');
});

const button = (scope, name) => scope.getByRole('button', {name, exact: true}).first();
const lastDialog = api => api.dialogs[api.dialogs.length - 1] || '';

test('вход по паролю, затем запросы несут CSRF сессии', async ({page}) => {
  let signedIn = false;
  const api = await start(page, {routes: {
    'GET /api/admin/session': () => (signedIn ? {json: {csrf_token: 'csrf-1'}} : {status: 401, json: {}}),
    'POST /api/admin/auth/password': () => { signedIn = true; return {json: {}}; },
  }});
  await page.locator('#username').fill('admin');
  await page.locator('#password').fill('secret');
  await page.locator('#signin').click();
  await expect.poll(() => api.posts('/api/admin/auth/password').length).toBe(1);
  expect(api.posts('/api/admin/auth/password')[0].body).toEqual({login: 'admin', password: 'secret'});
  expect(api.posts('/api/admin/auth/password')[0].headers['x-admin-csrf']).toBe('csrf-pre');
  const legal = await open(page, 'legal');
  await expect(legal.locator('textarea').first()).toHaveValue('Условия');
  await button(legal, 'Сохранить документы').click();
  await expect.poll(() => api.posts('/api/admin/legal').length).toBe(1);
  expect(api.posts('/api/admin/legal')[0].headers['x-admin-csrf']).toBe('csrf-1');
});

const TG_ONLY = {json: {telegram: true, password: false, client_id: 123456}};
const TG_SCRIPT = 'https://oauth.telegram.org/js/telegram-login.js';
const tgScript = page => page.route(TG_SCRIPT, route => route.fulfill({contentType: 'text/javascript',
  body: `window.Telegram = {Login: {auth: (o, done) => done({id_token: 'a.b.c'})}};`}));

test('вход по паролю выключен: на странице одна основная кнопка Telegram', async ({page}) => {
  test.skip(MODE === 'old', 'только новая страница');
  let signedIn = false;
  const api = await setup(page, {routes: {
    'GET /api/admin/session': () => (signedIn ? {json: {csrf_token: 'csrf-1', expires_at: '2030-01-01T00:00:00Z'}} : {status: 401, json: {}}),
    'GET /api/admin/config': TG_ONLY,
    'POST /api/admin/auth/telegram': () => { signedIn = true; return {json: {}}; },
  }});
  await tgScript(page);
  await page.goto('/admin/');
  const telegram = button(page, 'Войти через Telegram');
  await expect(telegram).toBeVisible();
  await expect(telegram).not.toHaveClass(/\bsec\b/);
  for (const id of ['#username', '#password', '#signin']) await expect(page.locator(id)).toBeHidden();
  await expect(page.locator('#login h1')).toHaveCount(0);
  await telegram.click();
  await expect(page.locator('#app')).toBeVisible();
  expect(api.posts('/api/admin/auth/telegram')[0].body.id_token).toBe('a.b.c');
  expect(api.errors).toEqual([]);
});

test('вход по паролю выключен, а Telegram недоступен: страница объясняет, что делать', async ({page}) => {
  test.skip(MODE === 'old', 'только новая страница');
  let config = TG_ONLY;
  const api = await setup(page, {routes: {'GET /api/admin/session': {status: 401, json: {}}, 'GET /api/admin/config': () => config}});
  const note = page.getByText('Вход через Telegram недоступен. Вход по паролю можно включить в боте.');
  // Скрипт Telegram не загрузился (заглушка его не отдаёт).
  await page.goto('/admin/');
  await expect(note).toBeVisible();
  // В боте вернули прежний способ входа.
  config = {json: {telegram: true, password: false, client_id: 0, bot_username: 'bot'}};
  await page.reload();
  await expect(note).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('пароль выключили при открытой админке: окно повторного входа уже без полей', async ({page}) => {
  test.skip(MODE === 'old', 'только новая страница');
  let alive = false;
  let config = {json: {telegram: true, password: true, client_id: 123456}};
  const api = await setup(page, {routes: {
    'GET /api/admin/session': () => (alive ? {json: {csrf_token: 'csrf-1', expires_at: '2030-01-01T00:00:00Z'}} : {status: 401, json: {}}),
    'GET /api/admin/config': () => config,
    'GET /api/admin/payments': () => (alive ? {json: {items: [], total: 0}} : {status: 401, json: {}}),
    'POST /api/admin/auth/password': () => { alive = true; return {json: {}}; },
  }});
  await tgScript(page);
  await page.goto('/admin/');
  await expect(button(page, 'Войти через Telegram')).toHaveClass(/\bsec\b/);
  await page.locator('#username').fill('admin');
  await page.locator('#password').fill('secret');
  await page.locator('#signin').click();
  await expect(page.locator('#app')).toBeVisible();
  alive = false;
  config = TG_ONLY;
  await page.evaluate(() => openSection('payments'));
  const login = page.locator('dialog.relogin');
  await expect(login.getByRole('button', {name: 'Войти через Telegram'})).toHaveCount(1);
  await expect(login.locator('#password')).toBeHidden();
  expect(api.errors).toEqual([]);
});

test('этап 5: запоздалый ответ поиска не заменяет список', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/users': c => c.query.query === 'old'
      ? {delay: 900, json: {items: [{id: '1', name: 'Устаревший', blocked: false}], total: 1}}
      : {json: {items: [{id: '2', name: 'Актуальный', blocked: false}], total: 1}},
  }});
  const users = await open(page, 'users');
  const query = users.locator('input').first();
  await query.fill('old');
  await button(users, 'Найти').click();
  await query.fill('new');
  await button(users, 'Найти').click();
  await expect(users.getByText('Актуальный')).toBeVisible();
  await page.waitForTimeout(1200);
  await expect(users.getByText('Устаревший')).toHaveCount(0);
  expect(api.errors).toEqual([]);
});

test('этап 5: после сбоя загрузки документы не сохраняются', async ({page}) => {
  const api = await start(page, {routes: {'GET /api/admin/legal': {status: 500}}});
  const legal = await open(page, 'legal');
  await expect.poll(() => api.gets('/api/admin/legal').length).toBeGreaterThan(0);
  await page.waitForTimeout(200);
  await button(legal, 'Сохранить документы').click();
  await expect.poll(() => lastDialog(api)).toContain('не загрузились');
  expect(api.posts('/api/admin/legal')).toHaveLength(0);
});

test('этап 5: текст сохраняется на языке, который показан в редакторе', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/texts': {json: {items: [{key: 'menu.title', where: 'Меню', text: 'Hello', default: 'Hello', vars: [], custom: false}], total: 1, language: 'en'}},
    'POST /api/admin/texts': {json: {}},
  }});
  const texts = await open(page, 'texts');
  await texts.locator('textarea').first().fill('Hi there');
  await button(texts, 'Сохранить').click();
  await expect.poll(() => api.posts('/api/admin/texts').length).toBe(1);
  expect(api.posts('/api/admin/texts')[0].body).toMatchObject({key: 'menu.title', language: 'en', action: 'save', text: 'Hi there'});
});

test('этап 5: решение по заявке сверяется со временем заявки', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/access-requests': c => ({json: c.query.kind === 'cabinet'
      ? {items: [{user_id: '77', name: 'Пётр', requested_at: '2026-12-07T10:00:00Z'}], total: 1} : {items: [], total: 0}}),
    'POST /api/admin/access-requests/decide': {status: 409, json: {decided: true}},
  }});
  const requests = await open(page, 'requests');
  await button(requests, 'Одобрить').click();
  await expect.poll(() => api.posts('/api/admin/access-requests/decide').length).toBe(1);
  expect(api.posts('/api/admin/access-requests/decide')[0].body).toEqual({kind: 'cabinet', user_id: '77', requested_at: '2026-12-07T10:00:00Z', approve: true});
  await expect.poll(() => lastDialog(api)).toContain('уже обработали');
});

test('этап 5: пустое числовое поле приглашения не превращается в 0', async ({page}) => {
  const api = await start(page);
  const invites = await open(page, 'invites');
  await invites.getByRole('spinbutton', {name: 'Срок в днях', exact: true}).fill('');
  await button(invites, 'Создать приглашение').click();
  await expect.poll(() => lastDialog(api)).toContain('пустое поле не считается нулём');
  expect(api.posts('/api/admin/invites')).toHaveLength(0);
});

test('этап 5: сбой обновления списка после создания тарифа не выглядит ошибкой создания', async ({page}) => {
  let created = false;
  const api = await start(page, {routes: {
    'POST /api/admin/plans': () => { created = true; return {json: {}}; },
    'GET /api/admin/plans': () => (created ? {status: 500} : {json: {items: [PLAN]}}),
  }});
  const plans = await open(page, 'plans');
  await expect(plans.getByText('Базовый').first()).toBeVisible();
  await button(plans, 'Создать тариф').click();
  await expect.poll(() => lastDialog(api)).toContain('Тариф создан');
  expect(api.posts('/api/admin/plans')).toHaveLength(1);
  expect(api.posts('/api/admin/plans')[0].body).toEqual({kind: '', source: ''});
});

test('этап 3: удаление тарифа передаёт версию из предпросмотра', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/plans': {json: {items: [PLAN, {...PLAN, Code: 'vip', Name: 'VIP'}]}},
    'GET /api/admin/plans/vip/delete-preview': {json: {name: 'VIP', active_users: 2, allowed_users: 0, version: 'v-123'}},
  }});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  await page.locator('dialog.plan-dlg').getByRole('button', {name: 'Ещё'}).click();
  await page.getByRole('menuitem', {name: 'Удалить тариф'}).click();
  await expect.poll(() => api.posts('/api/admin/plans/vip/delete').length).toBe(1);
  expect(api.posts('/api/admin/plans/vip/delete')[0].body).toEqual({confirm: true, version: 'v-123'});
});

test('этап 2: подтверждение ручного платежа передаёт сумму с карточки', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/p2p': {json: {items: [{id: 'r1', price: '450', user: {id: '9', name: 'Пётр', username: ''}, created_at: 'сегодня', receipt: 'none'}]}},
    'POST /api/admin/p2p/r1/approve': {json: {}},
  }});
  const p2p = await open(page, 'p2p');
  await button(p2p, 'Подтвердить').click();
  await expect.poll(() => api.posts('/api/admin/p2p/r1/approve').length).toBe(1);
  expect(api.posts('/api/admin/p2p/r1/approve')[0].body).toEqual({confirm: true, reason: '', price: '450'});
});

test('этап 1: смена адреса панели требует токен новой панели', async ({page}) => {
  const api = await start(page, {routes: {'POST /api/admin/panel': {status: 400, json: {token_required: true}}}});
  const panel = await open(page, 'panel');
  const address = panel.getByLabel('Новый адрес панели', {exact: true});
  await address.fill('https://new.example');
  await address.locator('xpath=following::button[normalize-space()="Сохранить"][1]').click();
  await expect.poll(() => api.posts('/api/admin/panel').length).toBe(1);
  expect(api.posts('/api/admin/panel')[0].body).toEqual({field: 'url', value: 'https://new.example'});
  await expect(panel.getByText('укажите API-токен новой панели')).toBeVisible();
});

test('этап 5: после выбора другого архива прежняя проверка не применяется', async ({page}) => {
  const api = await start(page, {routes: {
    'POST /api/admin/backup/restore/preview': {json: {created_at: '2026-12-01', app: '1.15.2', db: 'sqlite', rows: {users: 3}, nonce: 'n1'}},
  }});
  const backup = await open(page, 'backup');
  if (MODE === 'new') await backup.getByText('Восстановление из копии').click();
  const file = backup.getByLabel('Архив для восстановления');
  await file.setInputFiles({name: 'a.bak', mimeType: 'application/octet-stream', buffer: Buffer.from('first')});
  await button(backup, 'Проверить архив').click();
  await expect(button(backup, 'Восстановить базу')).toBeVisible();
  await file.setInputFiles({name: 'b.bak', mimeType: 'application/octet-stream', buffer: Buffer.from('second')});
  await expect(button(backup, 'Восстановить базу')).toHaveCount(0);
  expect(api.posts('/api/admin/backup/restore/apply')).toHaveLength(0);
});

test('обновление из кабинета: ход и итог видны без повторного входа', async ({page}) => {
  test.skip(MODE === 'old', 'только новая страница');
  test.setTimeout(45000);
  const A = 'a'.repeat(40), B = 'b'.repeat(40);
  let started = false, polls = 0;
  const api = await start(page, {routes: {
    'GET /api/admin/updates': () => {
      if (!started) return {json: {enabled: true, channel: 'stable', channel_chosen: true, current: A, running: false, last: null}};
      polls++;
      if (polls === 1) return {json: {enabled: true, channel: 'stable', channel_chosen: true, current: A, running: true, last: null}};
      if (polls === 2) return {status: 502, json: {}};
      return {json: {enabled: true, channel: 'stable', channel_chosen: true, current: B, running: false, last: {status: 'done', from: A, to: B, at: '2026-12-08T17:00:00Z'}}};
    },
    'POST /api/admin/updates/start': () => { started = true; return {json: {ok: true}}; },
    'GET /api/admin/updates/check': {json: {current: A, latest: B, up_to_date: false, changes: ['фикс']}},
  }});
  const pane = await open(page, 'updates');
  await expect(pane.getByText('aaaaaaa', {exact: true})).toBeVisible();
  await button(pane, 'Проверить обновления').click();
  await expect(pane.getByText('Доступен новый релиз.')).toBeVisible();
  await button(pane, 'Запустить обновление').click();
  await expect.poll(() => api.posts('/api/admin/updates/start').length).toBe(1);
  await expect(pane.getByText('Идёт обновление')).toBeVisible();
  await expect(button(pane, 'Запустить обновление')).toBeDisabled();
  await expect(pane.getByText('Обновление установлено.', {exact: true})).toBeVisible({timeout: 20000});
  await expect(pane.getByText('aaaaaaa → bbbbbbb')).toBeVisible();
  await expect(button(pane, 'Перезагрузить кабинет')).toBeVisible();
  await expect(button(pane, 'Запустить обновление')).toBeEnabled();
  expect(api.errors).toEqual([]);
});

test('сохранённые секреты видны точками, у длинных токенов — с концом', async ({page}) => {
  test.skip(MODE === 'old', 'только новая страница');
  const api = await start(page, {routes: {
    'GET /api/admin/panel': {json: {url: 'https://old.example', token_set: true, token_hint: 'ab12', api_key_set: false, cookie_set: true, cookie_hint: '', local: false}},
    'GET /api/admin/moynalog': {json: {enabled: false, login: 'me', password_set: true, service_name: 'VPN'}},
  }});
  const panel = await open(page, 'panel');
  const inputs = panel.locator('.field-row input[type=password]');
  await expect(inputs.nth(0)).toHaveAttribute('placeholder', '••••••••ab12');
  await expect(inputs.nth(1)).toHaveAttribute('placeholder', '');
  await expect(inputs.nth(2)).toHaveAttribute('placeholder', '••••••••');
  const tax = await open(page, 'tax');
  await expect(tax.locator('input[type=password]')).toHaveAttribute('placeholder', '••••••••');
  expect(api.errors).toEqual([]);
});
