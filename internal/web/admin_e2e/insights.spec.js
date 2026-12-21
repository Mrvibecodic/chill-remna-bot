// Сведения сверх настроек: обзор, список и карточка пользователя, отборы
// платежей и аудита, отчёт, итоги грейса, приглашения, заявки, рассылка.
const {test} = require('@playwright/test');
const {MODE, start, open, expect} = require('./harness');

test.beforeEach(() => {
  test.skip(MODE === 'old', 'только новая страница');
});

const button = (scope, name) => scope.getByRole('button', {name, exact: true}).first();
const day = n => new Date(Date.now() + n * 86400000).toISOString();
const ANNA = {id: '101', name: 'Анна', username: 'anna', blocked: false, subscription_expires: day(20), plan: 'Премиум', balance: '150.50'};
const BORIS = {id: '202', name: 'Борис', username: 'boris', email: ''};

test('обзор: сигналы, истекающие по именам, новые, ресурсы словами', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/dashboard': {json: {users: 10, active_cached: 4, trial_cached: 1, expiring: 1, panel: 'available', new_today: 2, new_7: 5,
      expiring_soon: [{user: BORIS, expires: day(1)}], autopay_failed: 1, pay_errors_24h: 3, backup_hours: 6, backup_last_at: day(-2), update_available: true}},
  }});
  const overview = await open(page, 'overview');
  await expect(overview.locator('.kpi-users')).toContainText('новых: сегодня 2, за 7 дней 5');
  const attention = overview.locator('.attn');
  for (const line of ['Ошибки платежей', 'За сутки: 3', 'Автоплатежи не прошли', 'Бэкап давно не делался', 'Доступно обновление']) await expect(attention).toContainText(line);
  await expect(attention.locator('.soon-row')).toContainText('Борис');
  const system = overview.locator('.sys');
  await expect(system).toContainText('SQLite');
  await expect(system).toContainText('Удалённая');
  await expect(system).toContainText('Память контейнера');
  await expect(system).toContainText('100 МБ из 512 МБ');
  await expect(system).toContainText('3.3%');
  await expect(system).not.toContainText('🧠');
  await button(attention, 'Борис').click();
  await expect.poll(() => api.gets('/api/admin/users/202').length).toBe(1);
  expect(api.errors).toEqual([]);
});

test('список: тариф и баланс в строке, отбор по тарифу и порядок уходят запросом, выгрузка — тем же отбором', async ({page}) => {
  const api = await start(page, {routes: {'GET /api/admin/users': {json: {items: [ANNA], total: 1}},
    'POST /api/admin/users/export': {json: {}}}});
  const users = await open(page, 'users');
  await expect(users.locator('.urow').first()).toContainText('Премиум');
  await expect(users.locator('.urow').first()).toContainText('баланс 150,50 ₽');
  await users.getByRole('combobox', {name: 'Тариф'}).selectOption('base');
  await users.getByRole('combobox', {name: 'Порядок'}).selectOption('expires');
  await expect.poll(() => api.gets('/api/admin/users').at(-1)?.query).toMatchObject({plan: 'base', sort: 'expires'});
  await button(users, 'Скачать CSV').click();
  await expect.poll(() => api.posts('/api/admin/users/export').length).toBe(1);
  expect(api.posts('/api/admin/users/export')[0].query).toMatchObject({plan: 'base', sort: 'expires'});
  expect(api.errors).toEqual([]);
});

test('карточка: главное под шапкой, активность из панели, доп-подписка, приглашённые, действия админа', async ({page}) => {
  const detailJSON = {user: ANNA, created_at: '2026-09-20T09:15:01Z', subscription_state: 'present', subscription_status: 'ACTIVE', subscription_expires: day(20),
    balance: '150.50', balance_kopecks: '15050', plan: 'Премиум', referrals: 2, invite_code: '12345', invite_at: '2026-09-20T09:15:01Z',
    terms_accepted_at: '2026-09-20T09:16:00Z', reminders_sent: [3, 1], promos: [{code: 'SALE', created_at: '2026-10-01T10:00:00Z', source: 'bot'}]};
  const api = await start(page, {routes: {
    'GET /api/admin/users': {json: {items: [ANNA], total: 1}},
    'GET /api/admin/users/101': {json: detailJSON},
    'GET /api/admin/users/101/payments': {json: {items: [], total: 0}},
    'GET /api/admin/users/101/activity': {json: {present: true, online_at: day(0), first_connected_at: '2026-09-21T10:00:00Z', last_node: 'NL-1', last_node_country: 'NL',
      lifetime_bytes: '214748364800', devices: 2, device_limit: 3, device_limit_known: true, requests: [{at: day(0), user_agent: 'Happ/3.1'}],
      addsub: {username: 'tg_101_b', status: 'ACTIVE', expire_at: day(20), url: 'https://sub.example/b', traffic_used_bytes: '1073741824', traffic_limit_bytes: '0'}}},
    'GET /api/admin/users/101/referrals': {json: {items: [{user: BORIS, created_at: '2026-11-01T10:00:00Z', paid: true}], total: 1}},
    'GET /api/admin/audit': {json: {items: [{id: '1', actor_id: '42', actor: {id: '42', name: 'Админ', username: ''}, source: 'web', action: 'POST /api/admin/users/{id}/extend', target: '101', status: 200, created_at: day(0)}], total: 1}},
  }});
  const users = await open(page, 'users');
  await users.locator('.urow').first().click();
  const detail = page.locator('.user-detail');
  const facts = detail.locator('.dh-facts');
  await expect(facts).toContainText('Премиум');
  await expect(facts).toContainText('150,50 ₽');
  await expect(facts).toContainText('2 / 3');
  await expect(detail).toContainText('Пришёл по приглашению');
  await expect(detail).toContainText('за 3, 1 дн. до конца');
  await expect(detail).toContainText('SALE');
  await detail.getByRole('tab', {name: 'Панель'}).click();
  await expect(detail).toContainText('NL-1 · NL');
  await expect(detail).toContainText('200 ГБ');
  await expect(detail).toContainText('Happ/3.1');
  await expect(detail).toContainText('Доп-подписка');
  await expect(detail).toContainText('tg_101_b');
  // Шапка и вкладка берут активность одним запросом.
  expect(api.gets('/api/admin/users/101/activity').length).toBe(1);
  await detail.getByRole('tab', {name: 'Доступ'}).click();
  await expect(detail).toContainText('Приглашённые: 2');
  await expect(detail.locator('.pill.good', {hasText: 'оплатил'})).toBeVisible();
  await button(detail, 'Показать').click();
  await expect(detail).toContainText('Админ');
  expect(api.gets('/api/admin/audit').at(-1).query).toMatchObject({user: '101'});
  expect(api.errors).toEqual([]);
});

test('платежи: вид и тариф в строке, отбор уходит запросом, этапы журнала словами', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/payments': {json: {items: [{id: '1', user: BORIS, method: 'yookassa', amount: '300 RUB', status: 'paid', created_at: '2026-12-01T10:00:00Z', kind: 'subscription', plan_name: 'Премиум'}], total: 1}},
    'GET /api/admin/payment-log': {json: {items: [{created_at: day(0), method: 'yookassa', stage: 'sign_mismatch', user_id: '202', external_id: 'x1', detail: '—'}]}},
  }});
  const payments = await open(page, 'payments');
  await expect(payments.locator('.pay-row')).toContainText('Подписка · Премиум');
  await payments.locator('summary', {hasText: 'Отбор'}).click();
  await payments.getByRole('combobox', {name: 'Статус'}).selectOption('refunded');
  await payments.getByRole('combobox', {name: 'Вид'}).selectOption('topup');
  await expect.poll(() => api.gets('/api/admin/payments').at(-1)?.query).toMatchObject({status: 'refunded', kind: 'topup'});
  await payments.getByRole('searchbox', {name: 'Запрос в журнале платежей'}).fill('202');
  await button(payments, 'Искать в журнале').click();
  await expect(payments.locator('.log-row')).toContainText('Подпись не совпала');
  expect(api.errors).toEqual([]);
});

test('отчёт: способы оплаты в деньгах, не в рублях, клиенты, выгрузка', async ({page}) => {
  const days = Array.from({length: 30}, (_, i) => ({date: new Date(Date.now() - (29 - i) * 86400000).toISOString().slice(0, 10), revenue_rub: i === 29 ? 500 : 0, payments: i === 29 ? 2 : 0}));
  const report = {revenue_rub: 500, payments: 3, payers: 2, new_clients: 2, repeat: 1, registered: 4, days, plans: [], invalid_dates: 0,
    previous: {revenue_rub: 0, payments: 0, payers: 0, new_clients: 0, repeat: 0, registered: 0},
    methods: [{method: 'yookassa', amount_rub: 500, payments: 2}, {method: 'stars', amount_rub: 0, payments: 1}], other: [{currency: '⭐', amount: 100, payments: 1}],
    refunds: 1, refunds_rub: 100, churned: 3, source_ref: 1, source_invite: 1, source_self: 0, trials: 4, trials_paid: 1};
  const api = await start(page, {routes: {'GET /api/admin/analytics/period': {json: report}}});
  const analytics = await open(page, 'analytics');
  await expect(analytics).toContainText('Способы оплаты');
  await expect(analytics).toContainText('500 ₽ · 2');
  await expect(analytics).toContainText('Не в рублях');
  await expect(analytics).toContainText('Средний чек');
  await expect(analytics).toContainText('Не продлили');
  await expect(analytics).toContainText('1 из 4');
  await expect(analytics).toContainText('По реферальной ссылке');
  const download = page.waitForEvent('download');
  await button(analytics, 'Скачать CSV').click();
  expect((await download).suggestedFilename()).toMatch(/^report_.*\.csv$/);
  expect(api.errors).toEqual([]);
});

test('грейс: стратегии словами, число в грейсе ведёт к списку, итоги', async ({page}) => {
  const api = await start(page, {routes: {'GET /api/admin/grace': {json: {enabled: true, days: 7, traffic_gb: 5, strategy: 'MONTH_ROLLING', device_limit: 0,
    internal_squad: '', external_squad: '', reset_traffic_exit: false, active: 2,
    stats_30: {started: 5, paid: 2, renewed: 1, expired: 1}, stats_all: {started: 9, paid: 4, renewed: 1, expired: 3}}}}});
  const grace = await open(page, 'grace');
  await expect(grace.getByRole('combobox', {name: 'Стратегия сброса трафика'})).toHaveValue('MONTH_ROLLING');
  await expect(grace.locator('option:checked')).toContainText(['Каждый месяц в день подключения']);
  await expect(grace).not.toContainText('NO_RESET');
  await expect(grace).toContainText('50% закончившихся');
  await grace.getByRole('link', {name: '2'}).click();
  await expect(page).toHaveURL(/#users\/grace$/);
  expect(api.errors).toEqual([]);
});

test('приглашения: подпись «кому выдано», копирование ссылки, имена использовавших', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/invites': {json: {items: [{Code: '12345', MaxUses: 1, Used: 1, ExpiresAt: '', Revoked: false, Note: 'Саша'}, {Code: '777', MaxUses: 0, Used: 0, ExpiresAt: '', Revoked: false, Note: ''}], bot_username: 'demo_bot'}},
    'POST /api/admin/invites': {json: {invite: {Code: '999'}, link: 'https://t.me/demo_bot?start=inv_999'}},
    'GET /api/admin/invites/12345/uses': {json: {items: [{id: '202', created_at: day(-1), user: BORIS}], total: 1}},
  }});
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write']);
  const invites = await open(page, 'invites');
  await expect(invites).toContainText('12345 · Саша');
  await invites.getByRole('textbox', {name: 'Кому выдано'}).fill('Петя');
  await button(invites, 'Создать приглашение').click();
  await expect.poll(() => api.posts('/api/admin/invites')[0]?.body).toMatchObject({note: 'Петя'});
  // У использованного до конца ссылки нет, у действующего — есть.
  await expect(invites.getByRole('button', {name: 'Скопировать ссылку'})).toHaveCount(1);
  await button(invites, 'Скопировать ссылку').click();
  await expect(page.locator('#admin-toasts')).toContainText('Скопировано.');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('https://t.me/demo_bot?start=inv_777');
  api.answers.push('1');
  await invites.getByRole('button', {name: 'Использования'}).first().click();
  await expect.poll(() => api.dialogs.at(-1)).toContain('Борис (202)');
  expect(api.errors).toEqual([]);
});

test('заявки: кто пригласил и когда пришёл, число на вкладках; ручные платежи: реквизит и решённые', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/pending-counts': {json: {cabinet: 1, p2p_access: 0, p2p: 1}},
    'GET /api/admin/access-requests': {json: {items: [{user_id: '303', name: 'Вера', username: '', requested_at: day(-1), joined_at: '2026-12-01T10:00:00Z', referrer: BORIS}], total: 1}},
    'GET /api/admin/p2p': {json: {items: [{id: '7', user: BORIS, price: '300', currency: '₽', months: 3, plan_name: 'Премиум', card: 'Т-Банк 0000', is_topup: false, created_at: day(0), receipt: 'none'}]}},
    'GET /api/admin/p2p/history': {json: {items: [{id: '6', user: BORIS, price: '100', currency: '₽', is_topup: true, status: 'rejected', comment: 'нет оплаты', created_at: day(-2), decided_at: day(-1)}]}},
  }});
  const requests = await open(page, 'requests');
  await expect(requests.locator('.req-origin')).toContainText('пригласил Борис');
  await expect(requests.locator('.req-origin')).toContainText('в боте с 01.12.2026');
  await expect(requests.locator('.seg .cnt').first()).toHaveText('1');
  const p2p = await open(page, 'p2p');
  await expect(p2p.locator('.row-main').first()).toContainText('300 ₽ · Премиум · мес.: 3');
  await expect(p2p).toContainText('Реквизит: Т-Банк 0000');
  await button(p2p, 'Показать').click();
  await expect(p2p).toContainText('отклонена');
  await expect(p2p).toContainText('Комментарий: нет оплаты');
  expect(api.errors).toEqual([]);
});

test('аудит: имя администратора, отбор уходит запросом; журнал панели — только ошибки', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/audit': {json: {items: [{id: '1', actor_id: '42', actor: {id: '42', name: 'Админ', username: ''}, source: 'telegram', action: 'usr:blockbot', target: '101', status: 200, created_at: day(0)}], total: 1}},
    'GET /api/admin/panel-log': {json: {available: true, items: [{time: day(0), method: 'GET', path: '/api/users', status: 200, duration_ms: 12}, {time: day(0), method: 'GET', path: '/api/nodes', status: 500, duration_ms: 30}]}},
  }});
  const audit = await open(page, 'audit');
  await expect(audit.locator('.log-row')).toContainText('администратор Админ');
  await audit.getByRole('combobox', {name: 'Где сделано'}).selectOption('telegram');
  await expect.poll(() => api.gets('/api/admin/audit').at(-1)?.query).toMatchObject({source: 'telegram'});
  const log = await open(page, 'panel-log');
  await expect(log.locator('.log-row')).toHaveCount(2);
  await log.getByText('Только ошибки').click();
  await expect(log.locator('.log-row')).toHaveCount(1);
  await expect(log.locator('.log-row')).toContainText('/api/nodes');
  expect(api.errors).toEqual([]);
});

test('рассылка: ход полосой и плитками; промокод: ссылка только для латиницы, имена активаций', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/broadcast': {json: {running: true, total: 200, processed: 50, sent: 45, failed: 2, gone: 3}},
    'GET /api/admin/promos': {json: {items: [{Code: 'SALE', Kind: 'days', Value: 7, MaxUses: 0, Used: 1, ExpiresAt: '', Disabled: false},
      {Code: 'СКИДКА', Kind: 'days', Value: 7, MaxUses: 0, Used: 0, ExpiresAt: '', Disabled: false}], bot_username: 'demo_bot'}},
    'GET /api/admin/promos/uses': {json: {items: [{telegram_id: 202, created_at: day(-1), source: 'bot', user: BORIS}], total: 1}},
  }});
  const broadcast = await open(page, 'broadcast');
  await expect(broadcast.locator('.bc-progress')).toContainText('50 из 200');
  await expect(broadcast.locator('.bc-progress [role=progressbar]')).toHaveAttribute('aria-valuenow', '50');
  const promos = await open(page, 'promos');
  await expect(promos.getByRole('button', {name: 'Скопировать ссылку'})).toHaveCount(1);
  api.answers.push('1');
  await promos.getByRole('button', {name: 'Активации'}).first().click();
  await expect.poll(() => api.dialogs.at(-1)).toContain('Борис (202)');
  expect(api.errors).toEqual([]);
});
