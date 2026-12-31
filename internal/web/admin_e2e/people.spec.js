// Пользователи и работа с ними: имена и почта вместо номеров, отборы, карточка,
// повторный вход, история браузера, счётчики заявок, рассылка, отчёт.
const {test} = require('@playwright/test');
const {MODE, start, open, expect, PLAN} = require('./harness');

test.beforeEach(() => {
  test.skip(MODE === 'old', 'только новая страница');
});

const button = (scope, name) => scope.getByRole('button', {name, exact: true}).first();
const lastDialog = api => api.dialogs[api.dialogs.length - 1] || '';
const day = n => new Date(Date.now() + n * 86400000).toISOString();
const MAIL = {id: '-900001', name: '', username: '', email: 'client@example.com'};
const ANNA = {id: '101', name: 'Анна', username: 'anna', blocked: false, subscription_expires: day(20)};
const card = extra => ({user: ANNA, created_at: '2026-09-20T09:15:01Z', whitelisted: true, p2p_approved: true, web_approved: true, web_denied: false,
  subscription_state: 'present', subscription_status: 'ACTIVE', subscription_expires: day(20), subscription_url: 'https://sub.example/abc',
  traffic_used_bytes: '53687091200', traffic_limit_bytes: '107374182400', balance: '150.50', balance_kopecks: '15050', plan: 'Премиум', referrals: 0, ...extra});
const openCard = async (page, extra, routes = {}) => {
  const api = await start(page, {routes: {'GET /api/admin/users': {json: {items: [ANNA], total: 1}}, 'GET /api/admin/users/101': {json: card(extra)},
    'GET /api/admin/users/101/payments': {json: {items: [], total: 0}}, ...routes}});
  const users = await open(page, 'users');
  await users.locator('.urow').first().click();
  await expect(page.locator('.user-detail h2')).toHaveText('Анна');
  return {api, users, detail: page.locator('.user-detail')};
};

test('клиент по почте назван почтой, а не номером — в списке, заявках, платежах и переводах', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/users': {json: {items: [{...MAIL, blocked: false, subscription_expires: ''}], total: 1}},
    'GET /api/admin/access-requests': {json: {items: [{user_id: MAIL.id, name: '', username: '', email: MAIL.email, requested_at: day(-1)}], total: 1}},
    'GET /api/admin/payments': {json: {items: [{id: '1', user: MAIL, method: 'yookassa', amount: '300 RUB', status: 'paid', created_at: '2026-12-01T10:00:00Z'}], total: 1}},
    'GET /api/admin/p2p': {json: {items: [{id: '7', user: MAIL, price: '300', months: 3, is_topup: false, created_at: day(0), receipt: 'available'}]}},
    'GET /api/admin/users/-900001': {json: card({user: {...MAIL, blocked: false, subscription_expires: ''}})},
  }});
  const users = await open(page, 'users');
  await expect(users.locator('.urow b')).toHaveText(MAIL.email);
  const requests = await open(page, 'requests');
  await expect(requests.locator('.row-main b')).toHaveText(MAIL.email);
  const payments = await open(page, 'payments');
  await expect(payments.locator('.pay-row')).toContainText('300 RUB · ЮKassa');
  await expect(payments.locator('.pay-row')).toContainText('01.12.2026');
  const p2p = await open(page, 'p2p');
  await expect(p2p.locator('.row-main').first()).toContainText('мес.: 3');
  await button(p2p, MAIL.email).click();
  await expect(page.locator('.user-detail h2')).toHaveText(MAIL.email);
  // Писать такому клиенту некуда: чата с ботом нет.
  await expect(page.locator('.user-detail').getByRole('button', {name: 'Написать'})).toHaveCount(0);
  expect(api.errors).toEqual([]);
});

test('сеанс кончился: вход открывается поверх, набранное остаётся, раздел перечитывается', async ({page}) => {
  let alive = true;
  const guard = answer => () => (alive ? answer : {status: 401, json: {}});
  const api = await start(page, {routes: {
    'GET /api/admin/session': () => (alive ? {json: {csrf_token: 'csrf-2', expires_at: '2030-01-01T00:00:00Z'}} : {status: 401}),
    'POST /api/admin/auth/password': () => { alive = true; return {json: {}}; },
    'POST /api/admin/contacts': () => (alive ? {json: {}} : {status: 403}),
    'GET /api/admin/contacts': guard({json: {group: '@g', support: '@s'}}),
    'GET /api/admin/payments': guard({json: {items: [], total: 0}}),
  }});
  const contacts = await open(page, 'contacts');
  await expect(contacts.locator('input').first()).toHaveValue('@g');
  await contacts.locator('input').first().fill('@newgroup');
  alive = false;
  await button(contacts, 'Сохранить').click();
  const login = page.locator('dialog.relogin');
  await expect(login.getByText('Сеанс закончился.', {exact: false})).toBeVisible();
  // Escape и «Назад» окно входа не закрывают.
  await page.keyboard.press('Escape');
  await expect(login).toBeVisible();
  await login.locator('#username').fill('admin');
  await login.locator('#password').fill('secret');
  await login.locator('#signin').click();
  await expect(login).toHaveCount(0);
  await expect(contacts.locator('input').first()).toHaveValue('@newgroup');
  await button(contacts, 'Сохранить').click();
  await expect(contacts.getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/contacts').at(-1).body.group).toBe('@newgroup');

  // Не прочитался раздел — после входа он читается заново.
  alive = false;
  await page.evaluate(() => openSection('payments'));
  await expect(login).toBeVisible();
  await login.locator('#username').fill('admin');
  await login.locator('#password').fill('secret');
  await login.locator('#signin').click();
  await expect(page.locator('[data-section="payments"]').getByText('Платежей нет', {exact: true})).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('вход в другой вкладке сменил CSRF: запись повторяется с новым', async ({page}) => {
  let token = 'csrf-1';
  const api = await start(page, {routes: {
    'GET /api/admin/session': () => ({json: {csrf_token: token, expires_at: '2030-01-01T00:00:00Z'}}),
    'GET /api/admin/contacts': {json: {group: '@g', support: '@s'}},
    'POST /api/admin/contacts': c => (c.headers['x-admin-csrf'] === token ? {json: {}} : {status: 403}),
  }});
  const contacts = await open(page, 'contacts');
  await expect(contacts.locator('input').first()).toHaveValue('@g');
  token = 'csrf-9';
  await button(contacts, 'Сохранить').click();
  await expect(contacts.getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/contacts')).toHaveLength(2);
  await expect(page.locator('dialog.relogin')).toHaveCount(0);
  expect(api.errors).toEqual([]);
});

test('«Назад» ведёт по разделам и карточкам, а при открытом окне закрывает окно', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/payments': {json: {items: [{id: '1', user: ANNA, method: 'p2p', amount: '300 ₽', status: 'paid', created_at: day(-1)}], total: 1}},
    'GET /api/admin/users': {json: {items: [ANNA, {...ANNA, id: '102', name: 'Игорь'}], total: 2}},
    'GET /api/admin/users/101': {json: card()}, 'GET /api/admin/users/102': {json: card({user: {...ANNA, id: '102', name: 'Игорь'}})},
  }});
  const title = page.locator('#section-title'), detail = page.locator('.user-detail');
  const payments = await open(page, 'payments');
  await button(payments, 'Анна').click();
  await expect(detail.locator('h2')).toHaveText('Анна');
  await page.goBack();
  await expect(title).toHaveText('Платежи');

  const users = await open(page, 'users');
  await expect(detail).toBeHidden();
  await users.locator('.urow').first().click();
  await expect(detail.locator('h2')).toHaveText('Анна');
  await page.evaluate(() => openUser('102'));
  await expect(detail.locator('h2')).toHaveText('Игорь');
  // Вторая карточка заменила первую: «Назад» — сразу к списку.
  await page.goBack();
  await expect(detail).toBeHidden();
  await expect(title).toHaveText('Пользователи');
  await users.locator('.urow').first().click();
  await expect(detail).toBeVisible();
  await detail.getByRole('button', {name: 'Закрыть'}).click();
  await expect(detail).toBeHidden();
  expect(new URL(page.url()).hash).toBe('#users');

  const plans = await open(page, 'plans');
  await plans.locator(`[data-plan-code="${PLAN.Code}"]`).click();
  await expect(page.locator('dialog.plan-dlg')).toBeVisible();
  await page.goBack();
  await expect(page.locator('dialog.plan-dlg')).toHaveCount(0);
  await expect(title).toHaveText('Тарифы');
  await page.goBack();
  await expect(title).toHaveText('Пользователи');
  expect(api.errors).toEqual([]);
});

test('возврат к карточке из другого раздела перечитывает её, начатое сообщение остаётся', async ({page}) => {
  let balance = '150.50';
  const {api, detail} = await openCard(page, {}, {'GET /api/admin/users/101': () => ({json: card({balance})})});
  await expect(detail).toContainText('150,50 ₽');
  await open(page, 'plans');
  balance = '200.50';
  await page.goBack();
  await expect(detail).toContainText('200,50 ₽');

  await button(detail, 'Написать').click();
  await detail.getByLabel('Сообщение от бота').fill('Добрый день');
  await open(page, 'plans');
  await page.goBack();
  await expect(detail.getByLabel('Сообщение от бота')).toHaveValue('Добрый день');
  expect(api.errors).toEqual([]);
});

test('карточка открывается по ссылке, закрытие ведёт к списку', async ({page}) => {
  const {setup} = require('./harness');
  const api = await setup(page, {routes: {'GET /api/admin/users/101': {json: card()}}});
  await page.goto('/admin/#users/101');
  await expect(page.locator('.user-detail h2')).toHaveText('Анна');
  await page.locator('.user-detail').getByRole('button', {name: 'Закрыть'}).click();
  await expect(page.locator('.user-detail')).toBeHidden();
  expect(new URL(page.url()).hash).toBe('#users');
  expect(api.errors).toEqual([]);
});

test('число на обзоре открывает список с тем же отбором', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/dashboard': {json: {users: 9, active_cached: 4, trial_cached: 1, expiring: 2, no_sub: 3, blocked: 1, pending: 1, access_closed: true, grace: 1, grace_enabled: true, panel: 'available'}},
    'GET /api/admin/users': c => ({json: {items: c.query.filter === 'expiring' ? [{...ANNA, subscription_expires: day(1)}] : [], total: c.query.filter === 'expiring' ? 1 : 0}}),
  }});
  await page.getByRole('link', {name: /истекают за 3 дня/}).click();
  const users = page.locator('[data-section="users"].pane');
  await expect(users.locator('.urow')).toContainText('Истекает');
  await expect(users.getByLabel('Состояние подписки')).toHaveValue('expiring');
  await users.getByLabel('Состояние подписки').selectOption('grace');
  await expect(users.getByText('Пользователи не найдены')).toBeVisible();
  expect(new URL(page.url()).hash).toBe('#users/grace');
  await page.goBack();
  await expect(users.getByLabel('Состояние подписки')).toHaveValue('expiring');
  await page.goBack();
  await expect(page.locator('#section-title')).toHaveText('Обзор');
  expect(api.gets('/api/admin/users').map(c => c.query.filter || '')).toEqual(['expiring', 'grace', 'expiring']);
  expect(api.errors).toEqual([]);
});

test('карточка: тариф, автоплатёж, грейс, пригласивший — словами', async ({page}) => {
  const {api, detail} = await openCard(page, {
    user: {...ANNA, grace_until: '2026-12-25T10:00:00Z'}, paid_until: '2026-12-18T10:00:00Z', referrer: {id: '7', name: 'Пётр', username: 'petr'}, referrals: 3,
    autopay: {enabled: true, method: 'yookassa', title: 'МИР *1234', months: 1, amount: '300 RUB', fails: 1, last_error: 'нет денег'},
  });
  const kv = detail.locator('.kv').first();
  for (const line of ['Премиум', 'Активна', 'Грейс до', '18.12.2026', 'включён · ЮKassa · МИР *1234 · 300 RUB за 1 мес. · неудачных попыток: 1', 'Пётр', '150,50 ₽']) await expect(kv).toContainText(line);
  await expect(detail.getByText('Последний автоплатёж не прошёл: нет денег')).toBeVisible();
  await expect(detail.getByText('50 ГБ из 100 ГБ')).toBeVisible();
  await expect(detail.locator('.dh .pill')).toHaveText('Грейс');
  await expect(detail).not.toContainText('ACTIVE');
  expect(api.errors).toEqual([]);
});

test('карточка: сообщение — отказ объяснён, текст не теряется', async ({page}) => {
  const answers = [{status: 400, json: {refused: 'too_long', limit: 4096}}, {status: 409, json: {unreachable: true}}, {json: {ok: true, plain: false}}];
  const {api, detail} = await openCard(page, {}, {'POST /api/admin/users/101/message': () => answers.shift()});
  await button(detail, 'Написать').click();
  const text = detail.getByLabel('Сообщение от бота');
  await text.fill('Здравствуйте, {name}!');
  await button(detail, 'Отправить').click();
  await expect(detail.getByText('Текст слишком длинный. Предел Telegram, знаков: 4096.')).toBeVisible();
  await button(detail, 'Отправить').click();
  await expect(detail.getByText('Пользователь заблокировал бота', {exact: false})).toBeVisible();
  await expect(text).toHaveValue('Здравствуйте, {name}!');
  await button(detail, 'Отправить').click();
  await expect(page.getByText('Сообщение отправлено.')).toBeVisible();
  expect(api.posts('/api/admin/users/101/message').at(-1).body).toEqual({text: 'Здравствуйте, {name}!', confirm: true});
  expect(api.errors).toEqual([]);
});

test('карточка: дни, лимиты в гигабайтах, сброс трафика, устройства, баланс', async ({page}) => {
  const {api, detail} = await openCard(page, {}, {
    'GET /api/admin/users/101/expiry': {json: {ref: 'r1', expiry: '2026-12-31T10:00:00.000Z'}},
    'POST /api/admin/users/101/extend': {json: {expiry: '2027-01-14T10:00:00Z'}},
    'GET /api/admin/users/101/traffic-limit': {json: {ref: 'r1', limit_bytes: '107374182400'}},
    'GET /api/admin/users/101/device-limit': {json: {ref: 'r1', limit: 'default'}},
    'GET /api/admin/users/101/devices': {json: {used: 1, limit: 3, items: [{model: 'iPhone 15', app: 'Happ', platform: 'iOS 18', hwid: 'a1b2…9f3c', last_seen: '2026-12-18T10:00:00Z'}]}},
  });
  await button(detail, 'Добавить дни').click();
  await detail.getByLabel('Сколько дней добавить').fill('14');
  await button(detail, 'Добавить').click();
  await expect.poll(() => api.posts('/api/admin/users/101/extend').length).toBe(1);
  expect(api.posts('/api/admin/users/101/extend')[0].body).toEqual({ref: 'r1', expected: '2026-12-31T10:00:00.000Z', days: 14, confirm: true});

  await expect(button(detail, 'Добавить')).toHaveCount(0); // карточка перечитана
  await button(detail, 'Изменить лимиты').click();
  await expect(detail.getByLabel('Трафик, ГБ (0 — безлимит)')).toHaveValue('100');
  await detail.getByLabel('Трафик, ГБ (0 — безлимит)').fill('250.5');
  await button(detail, 'Сохранить лимиты').click();
  await expect(page.getByText('Лимиты обновлены.')).toBeVisible();
  expect(api.posts('/api/admin/users/101/traffic-limit')[0].body).toEqual({ref: 'r1', expected_bytes: '107374182400', limit_bytes: '268972326912', confirm: true});
  expect(api.posts('/api/admin/users/101/device-limit')).toHaveLength(0); // не меняли — не отправляем
  await button(detail, 'Изменить лимиты').click();
  await detail.getByLabel('Устройства').selectOption('own');
  await detail.getByLabel('Сколько устройств').fill('5');
  await button(detail, 'Сохранить лимиты').click();
  await expect.poll(() => api.posts('/api/admin/users/101/device-limit').length).toBe(1);
  expect(api.posts('/api/admin/users/101/device-limit')[0].body).toEqual({ref: 'r1', expected: 'default', limit: '5', confirm: true});

  await button(detail, 'Сбросить трафик').click();
  await expect.poll(() => api.posts('/api/admin/users/101/traffic-reset').length).toBe(1);

  await button(detail, 'Показать устройства').click();
  await expect(detail.getByText('iPhone 15 · Happ')).toBeVisible();
  await expect(detail.getByText('Подключено: 1 из 3')).toBeVisible();
  await button(detail, 'Отключить все').click();
  await expect.poll(() => api.posts('/api/admin/users/101/devices/reset').length).toBe(1);

  await detail.getByRole('tab', {name: 'Платежи'}).click();
  const sum = detail.getByLabel('На сколько изменить, ₽');
  for (const bad of ['', 'сто', '0', '-200']) {
    await sum.fill(bad);
    await button(detail, 'Изменить баланс').click();
  }
  await expect(detail.getByText('На балансе меньше этой суммы.')).toBeVisible();
  expect(api.posts('/api/admin/users/101/balance')).toHaveLength(0);
  await sum.fill('-50,5');
  await button(detail, 'Изменить баланс').click();
  await expect.poll(() => api.posts('/api/admin/users/101/balance').length).toBe(1);
  expect(api.posts('/api/admin/users/101/balance')[0].body).toEqual({expected_kopecks: '15050', kopecks: '10000', confirm: true});
  expect(api.errors).toEqual([]);
});

test('новая заявка появляется сама; на телефоне заявки выше настроек', async ({page}, info) => {
  const items = [];
  const api = await start(page, {routes: {
    'GET /api/admin/p2p': () => ({json: {items: [...items]}}),
    'GET /api/admin/pending-counts': () => ({json: {cabinet: 0, p2p_access: 0, p2p: items.length}}),
    'GET /api/admin/p2p/8/receipt': {status: 500},
  }});
  const p2p = await open(page, 'p2p');
  await expect(p2p.getByText('Нет заявок на проверке.')).toBeVisible();
  items.push({id: '8', user: ANNA, price: '500', months: 0, is_topup: true, created_at: day(0), receipt: 'available'});
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(p2p.getByText('500 ₽ · пополнение баланса')).toBeVisible();
  await expect(page.locator('#nav [data-section="p2p"] .cnt')).toHaveText('1');
  // Чек, который не показать картинкой, остаётся доступен файлом.
  await button(p2p, 'Показать чек').click();
  await expect(p2p.getByText('Чек не картинка: откройте его файлом.')).toBeVisible();
  await expect(p2p.getByRole('link', {name: 'Скачать чек'})).toBeVisible();
  if (info.project.name === 'phone') {
    const [list, settings] = await Promise.all([p2p.getByText('На проверке').boundingBox(), p2p.getByText('Настройки переводов').boundingBox()]);
    expect(list.y).toBeLessThan(settings.y);
  }
  expect(api.errors).toEqual([]);
});

test('промокод создаётся формой, существующий переспрашивается', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/promos': {json: {items: [{Code: 'SALE', Kind: 'traffic_period', Value: 50, Used: 3, MaxUses: 100, ExpiresAt: day(10)}, {Code: 'OLD', Kind: 'days', Value: 7, Used: 2, MaxUses: 2, ExpiresAt: ''}]}},
  }});
  const promos = await open(page, 'promos');
  await expect(promos.getByText('SALE · +50 ГБ в каждом периоде')).toBeVisible();
  await expect(promos.locator('.row', {hasText: 'OLD'})).toContainText('использован');
  await promos.getByLabel('Код').first().fill('два слова');
  await button(promos, 'Сохранить промокод').click();
  await expect(promos.getByText('Код — без пробелов', {exact: false})).toBeVisible();
  await promos.getByLabel('Код').first().fill('sale');
  await promos.getByLabel('Что даёт').selectOption('days');
  await promos.getByLabel('Сколько').fill('14');
  api.answers.push(false);
  await button(promos, 'Сохранить промокод').click();
  await expect.poll(() => lastDialog(api)).toContain('SALE уже есть');
  expect(api.posts('/api/admin/promos')).toHaveLength(0);
  await button(promos, 'Сохранить промокод').click();
  await expect.poll(() => api.posts('/api/admin/promos').length).toBe(1);
  expect(api.posts('/api/admin/promos')[0].body).toEqual({value: 'SALE days 14 0 0'});
  expect(api.errors).toEqual([]);
});

test('рассылка: картинка, кнопка и группы уходят формой; тест — себе; отказ объяснён', async ({page}) => {
  let refuse = true;
  const api = await start(page, {routes: {
    'POST /api/admin/broadcast/test': {json: {ok: true, plain: true}},
    'POST /api/admin/broadcast/preview': () => (refuse ? {status: 400, json: {refused: 'too_long', limit: 1024}} : {json: {nonce: 'n'.repeat(32), count: 5, audience: 'В грейсе'}}),
  }});
  const pane = await open(page, 'broadcast');
  await pane.getByLabel('Текст рассылки').fill('Привет, <b>мир</b>');
  await expect(pane.getByText('11 / 4096')).toBeVisible();
  await pane.getByLabel('Картинка (необязательно)').setInputFiles({name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('89504e470d0a1a0a', 'hex')});
  await expect(pane.getByText('11 / 1024')).toBeVisible();
  await pane.getByLabel('Подпись кнопки (необязательно)').fill('Канал');
  await pane.getByLabel('Адрес кнопки').fill('@demo');
  await pane.getByText('В грейсе').click();
  await button(pane, 'Отправить себе').click();
  await expect.poll(() => lastDialog(api)).toContain('без разметки');
  const sent = api.posts('/api/admin/broadcast/test')[0];
  expect(sent.headers['content-type']).toContain('multipart/form-data');
  await button(pane, 'Предварительный просмотр').click();
  await expect.poll(() => lastDialog(api)).toContain('знаков: 1024');
  refuse = false;
  await button(pane, 'Предварительный просмотр').click();
  await expect.poll(() => api.posts('/api/admin/broadcast/start').length).toBe(1);
  expect(lastDialog(api)).toContain('Кнопка: Канал → @demo');
  expect(api.posts('/api/admin/broadcast/start')[0].body).toEqual({nonce: 'n'.repeat(32)});
  await button(pane, 'Убрать картинку').click();
  await expect(pane.getByText('11 / 4096')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('отчёт: график, сравнение, тарифы; длинный период — неделями', async ({page}) => {
  const days = n => Array.from({length: n}, (_, i) => ({date: new Date(Date.UTC(2026, 0, 1 + i)).toISOString().slice(0, 10), revenue_rub: i % 2 ? 0 : 300, payments: i % 2 ? 0 : 1}));
  const api = await start(page, {routes: {
    'GET /api/admin/analytics/period': c => {
      const n = (new Date(c.query.to) - new Date(c.query.from)) / 86400000 + 1;
      return {json: {revenue_rub: 4500, payments: 15, payers: 10, new_clients: 4, repeat: 11, registered: 20, invalid_dates: 0, days: days(n),
        plans: [{name: 'Премиум', sales: 9, amount_rub: 2700}, {name: '', sales: 1, amount_rub: 100}], previous: {revenue_rub: 3000, payments: 20, payers: 10, new_clients: 0, repeat: 0, registered: 20}}};
    },
  }});
  const pane = await open(page, 'analytics');
  await expect(pane.locator('.chart-bar')).toHaveCount(30);
  await expect(pane.locator('.tile', {hasText: 'Выручка'}).first()).toContainText('▲ 50% к прошлому периоду');
  await expect(pane.locator('.tile', {hasText: 'Оплат'}).first()).toContainText('▼ 25% к прошлому периоду');
  await expect(pane.locator('.tile', {hasText: 'Новых клиентов'})).toContainText('раньше не было');
  await expect(pane.locator('.plan-sales')).toContainText('Тариф не записан');
  await pane.locator('.chart-bar').first().dispatchEvent('pointerdown');
  await expect(pane.locator('.chart-tip')).toContainText('300 ₽');
  await pane.getByText('Таблицей').click();
  await expect(pane.locator('tbody tr')).toHaveCount(15);
  await pane.getByRole('radio', {name: '90 дней'}).click();
  await expect(pane.locator('.chart-bar')).toHaveCount(13);
  await pane.getByRole('radio', {name: 'Год'}).click();
  await expect(pane.locator('.chart-bar')).toHaveCount(53);
  await pane.getByRole('radio', {name: 'Свой период'}).click();
  await pane.getByLabel('Начало периода').fill('2026-02-10');
  await pane.getByLabel('Конец периода').fill('2026-02-01');
  await button(pane, 'Показать период').click();
  await expect(pane.getByText('Укажите корректный период.')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('поиск по меню находит раздел по подписям его настроек', async ({page}, info) => {
  const api = await start(page);
  await page.locator('#app').waitFor({state: 'visible'});
  if (info.project.name === 'phone') await page.locator('#burger').click();
  const search = page.getByLabel('Найти раздел');
  await search.fill('логотип');
  await expect(page.locator('#nav a:visible')).toHaveText(['Оформление']);
  await search.fill('ываыва');
  await expect(page.locator('#side').getByText('Ничего не найдено.')).toBeVisible();
  await search.fill('грейс');
  await search.press('Enter');
  await expect(page.locator('#section-title')).toHaveText('Грейс');
  await expect(search).toHaveValue('');
  expect(api.errors).toEqual([]);
});

test('аудит: действия словами, номер пользователя открывает карточку', async ({page}) => {
  const row = (action, target, status, source = 'web') => ({created_at: '2026-12-18T10:00:00Z', source, actor_id: '1', action, target, status});
  const api = await start(page, {routes: {
    'GET /api/admin/audit': {json: {items: [row('POST /api/admin/users/{id}/grant/commit', '101', 200), row('POST /api/admin/p2p/{id}/approve', '7', 409), row('usr:blockboth', '101', 0, 'telegram'), row('new:action', '', 200)], total: 4}},
    'GET /api/admin/users/101': {json: card()},
  }});
  const audit = await open(page, 'audit');
  const rows = audit.locator('.log-row');
  await expect(rows.nth(0)).toContainText('Пользователи: выдана подписка · 101');
  await expect(rows.nth(0)).toContainText('выполнено');
  await expect(rows.nth(1)).toContainText('Ручные платежи: платёж подтверждён · № 7');
  await expect(rows.nth(1)).toContainText('ошибка');
  await expect(rows.nth(2)).toContainText('запрошено');
  await expect(rows.nth(3)).toContainText('new:action');
  await rows.nth(0).getByRole('button', {name: '101'}).click();
  await expect(page.locator('.user-detail h2')).toHaveText('Анна');
  expect(api.errors).toEqual([]);
});

test('список блокировок: загрузка файла, уже зарегистрированные и очистка', async ({page}) => {
  let count = 0;
  const api = await start(page, {routes: {
    'GET /api/admin/blocklist': () => ({json: {count}}),
    'POST /api/admin/blocklist/import': () => {
      count = 2;
      return {json: {added: 2, known: 1, skipped: 3, registered: [ANNA]}};
    },
    'POST /api/admin/blocklist/clear': () => {
      count = 0;
      return {json: {count: 2}};
    },
  }});
  const pane = await open(page, 'blocklist');
  await expect(pane.getByText('В списке ID: 0')).toBeVisible();
  await expect(button(pane, 'Очистить список')).toBeDisabled();
  await pane.getByLabel('Файл .txt').setInputFiles({name: 'list.txt', mimeType: 'text/plain', buffer: Buffer.from('1 # Скам\n2\n')});
  await button(pane, 'Загрузить').click();
  await expect(pane.getByText('В списке ID: 2')).toBeVisible();
  await expect(pane.getByText('Добавлено: 2. Уже были в списке или заблокированы: 1. Строк без ID пропущено: 3.')).toBeVisible();
  await expect(pane.getByText('Уже пользуются ботом: 1')).toBeVisible();
  await expect(button(pane, 'Анна')).toBeVisible();
  if (process.env.SHOT) await page.screenshot({path: process.env.SHOT});
  await button(pane, 'Очистить список').click();
  await expect(pane.getByText('В списке ID: 0')).toBeVisible();
  expect(api.posts('/api/admin/blocklist/clear')[0].body).toEqual({confirm: true});
  expect(api.errors).toEqual([]);
});
