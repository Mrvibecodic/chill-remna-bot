// Общие помощники страницы на живых разделах: отправка файлов и скачивание
// через apiFetch, сохранение с итогом в карточке, листание, таблица способов
// оплаты, части карточки пользователя.
const {test} = require('@playwright/test');
const {MODE, start, open, expect} = require('./harness');

test.beforeEach(() => {
  test.skip(MODE === 'old', 'только новая страница');
});

const button = (scope, name) => scope.getByRole('button', {name, exact: true}).first();
const PNG = {name: 'a.png', mimeType: 'image/png', buffer: Buffer.from('89504e470d0a1a0a', 'hex')};

test('логотип и баннер загружаются файлом с CSRF', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/web-ui': {json: {design: 'classic', theme: 'auto', name: 'Demo VPN', accent: '', logo_url: '', logo_dark_url: ''}},
    'GET /api/admin/banners': {json: {items: [{key: 'buy_subscription', label: 'Покупка'}]}},
  }});
  const style = await open(page, 'web-style');
  await style.getByLabel('Загрузить обычный логотип').setInputFiles(PNG);
  await button(style, 'Загрузить').click();
  await expect(style.getByText('Изображение сохранено.')).toBeVisible();
  const logo = api.posts('/api/admin/web-ui/logo/light');
  expect(logo).toHaveLength(1);
  expect(logo[0].headers['content-type']).toBe('application/octet-stream');
  expect(logo[0].headers['x-admin-csrf']).toBe('csrf-1');

  const banners = await open(page, 'banners');
  await banners.getByLabel('Новое изображение: Покупка').setInputFiles(PNG);
  await button(banners, 'Загрузить').click();
  await expect(banners.getByText('Изображение сохранено.')).toBeVisible();
  expect(api.posts('/api/admin/banners/buy_subscription/image')).toHaveLength(1);
  expect(api.errors).toEqual([]);
});

test('кнопки меню: список рисуется, правка отправляет только изменения', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/menu-buttons': {json: {items: [{id: 'b1', text: 'Канал', url: 'https://t.me/x', kind: 'url', audience: '', style: ''}], max: 12, top: false}},
  }});
  const menu = await open(page, 'menu-buttons');
  const item = menu.locator('details', {hasText: '1. Канал'});
  await item.locator('summary').click();
  await item.getByLabel('Подпись', {exact: true}).fill('Новости');
  await button(item, 'Сохранить').click();
  await expect.poll(() => api.posts('/api/admin/menu-buttons').length).toBe(1);
  expect(api.posts('/api/admin/menu-buttons')[0].body).toEqual({action: 'edit', id: 'b1', change: {text: 'Новости'}});
  expect(api.errors).toEqual([]);
});

test('скачивание резервной копии — POST с CSRF без тела', async ({page}) => {
  const api = await start(page, {routes: {'POST /api/admin/backup/download': {json: {}}}});
  const backup = await open(page, 'backup');
  await button(backup, 'Скачать зашифрованную копию').click();
  await expect(backup.getByText('Копия создана.', {exact: false})).toBeVisible();
  const call = api.posts('/api/admin/backup/download')[0];
  expect(call.headers['x-admin-csrf']).toBe('csrf-1');
  expect(call.headers['content-type']).toBeUndefined();
  expect(api.errors).toEqual([]);
});

test('импорт тарифа и дамп Remnashop уходят своим типом', async ({page}) => {
  const api = await start(page, {routes: {
    'POST /api/admin/plans/import/preview': {json: {name: 'VIP', code: 'vip', kind: '', access_count: 0, overwrite: false, nonce: 'n'}},
    'POST /api/admin/rsimport/preview': {json: {users: 1, total_users: 1, plans: [], nonce: 'r'}},
  }});
  const plans = await open(page, 'plans');
  await plans.getByText('Импорт тарифа').click();
  await plans.getByLabel('Файл тарифа (JSON)').setInputFiles({name: 'p.json', mimeType: 'application/json', buffer: Buffer.from('{"code":"vip"}')});
  await button(plans, 'Проверить файл').click();
  await expect(button(plans, 'Применить импорт')).toBeVisible();
  const preview = api.posts('/api/admin/plans/import/preview')[0];
  expect(preview.headers['content-type']).toBe('application/json');
  expect(preview.body).toEqual({code: 'vip'});

  const rs = await open(page, 'rsimport');
  await rs.getByLabel('Дамп Remnashop').setInputFiles({name: 'd.sql', mimeType: 'application/sql', buffer: Buffer.from('dump')});
  await button(rs, 'Проверить дамп').click();
  await expect(button(rs, 'Запустить импорт')).toBeVisible();
  expect(api.posts('/api/admin/rsimport/preview')[0].headers['content-type']).toBe('application/octet-stream');
  expect(api.errors).toEqual([]);
});

test('приветствие: ответ 409 показывает, что текст изменился', async ({page}) => {
  const api = await start(page, {routes: {'POST /api/admin/welcome': {status: 409, json: {}}}});
  const welcome = await open(page, 'welcome');
  await expect(welcome.locator('textarea')).toHaveValue('Привет');
  await button(welcome, 'Сохранить текст').click();
  await expect(welcome.getByText('Приветствие изменилось.', {exact: false})).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('тексты: предупреждение сервера переспрашивается и отправляется с подтверждением', async ({page}) => {
  let calls = 0;
  const api = await start(page, {routes: {
    'POST /api/admin/texts': () => (++calls === 1 ? {status: 409, json: {confirmation_required: true, messages: ['Нет переменной {name}']}} : {json: {ok: true}}),
  }});
  const texts = await open(page, 'texts');
  await texts.locator('textarea').first().fill('Привет без имени');
  await button(texts, 'Сохранить').click();
  await expect.poll(() => api.posts('/api/admin/texts').length).toBe(2);
  expect(api.posts('/api/admin/texts')[1].body).toMatchObject({action: 'save', confirm_warnings: true});
  expect(api.dialogs.some(d => d.includes('Нет переменной {name}'))).toBe(true);
  expect(api.errors).toEqual([]);
});

test('сохранение: итог в строке карточки, ошибка перечитывания не выдаётся за ошибку записи', async ({page}) => {
  let saved = false;
  const api = await start(page, {routes: {
    'GET /api/admin/contacts': () => (saved ? {status: 500} : {json: {group: '@g', support: '@s'}}),
    'POST /api/admin/contacts': () => { saved = true; return {json: {}}; },
    'GET /api/admin/devices': {json: {list: true}},
    'POST /api/admin/devices': {status: 400, json: {}},
  }});
  const contacts = await open(page, 'contacts');
  await expect(contacts.locator('input').first()).toHaveValue('@g');
  await button(contacts, 'Сохранить').click();
  await expect(contacts.getByRole('status')).toHaveText('Сохранено, но данные раздела не обновились. Обновите страницу.');
  await expect(button(contacts, 'Сохранить')).toBeEnabled();

  const devices = await open(page, 'devices');
  await button(devices, 'Сохранить').click();
  await expect(devices.getByRole('status')).toHaveText('Не удалось сохранить настройки устройств.');
  expect(api.errors).toEqual([]);
});

test('способы оплаты: поля из таблицы, Heleket отправляет валюту только после правки', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/gateways/yookassa': {json: {enabled: true, identifier: 'shop', return_url: 'https://r', currency: 'RUB', autopay: true, autopay_days: 3, secret_set: true, secret_hint: 'abcd'}},
    'GET /api/admin/gateways/platega': {json: {enabled: true, identifier: 'm1', return_url: 'https://p', method: 10, secret_set: false}},
    'GET /api/admin/gateways/heleket': {json: {enabled: true, identifier: 'h1', return_url: 'https://h', asset: 'USDT', subtract: 5, lifetime: 60, secret_set: false}},
    'GET /api/admin/gateways/cryptobot': {json: {enabled: false, asset: 'TON', secret_set: false}},
    'GET /api/admin/gateways/tribute': {json: {enabled: false, return_url: 'https://t', secret_set: false}},
    'GET /api/admin/yoomoney': {json: {enabled: false, receiver: '', client_id: '', return_url: '', pay_type: 'AC'}},
    'GET /api/admin/stars': {json: {enabled: false}},
  }});
  const pane = await open(page, 'gateways');
  for (const name of ['ЮKassa', 'Platega', 'Heleket']) await pane.locator('details.fold > summary', {hasText: name}).click();
  const save = name => pane.locator('details.fold', {hasText: name}).getByRole('button', {name: 'Сохранить', exact: true});
  await save('ЮKassa').click();
  await save('Platega').click();
  await save('Heleket').click();
  await expect.poll(() => api.posts('/api/admin/gateways/heleket').length).toBe(1);
  await expect(pane.locator('details.fold', {hasText: 'Heleket'}).getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/gateways/yookassa')[0].body).toEqual({enabled: true, identifier: 'shop', return_url: 'https://r', currency: 'RUB', autopay: true, autopay_days: 3});
  expect(api.posts('/api/admin/gateways/platega')[0].body).toEqual({enabled: true, identifier: 'm1', return_url: 'https://p', method: 11});
  expect(api.posts('/api/admin/gateways/heleket')[0].body).toEqual({enabled: true, identifier: 'h1', return_url: 'https://h', subtract: 5, lifetime: 60});
  await pane.locator('details.fold', {hasText: 'Platega'}).getByLabel('Метод оплаты').selectOption('Выбор на странице Platega');
  await save('Platega').click();
  await expect.poll(() => api.posts('/api/admin/gateways/platega').length).toBe(2);
  expect(api.posts('/api/admin/gateways/platega')[1].body).toMatchObject({method: -1});
  await pane.locator('details.fold', {hasText: 'Heleket'}).getByLabel('Валюта получения').fill('BTC');
  await save('Heleket').click();
  await expect.poll(() => api.posts('/api/admin/gateways/heleket').length).toBe(2);
  expect(api.posts('/api/admin/gateways/heleket')[1].body).toMatchObject({asset: 'BTC'});
  expect(api.errors).toEqual([]);
});

test('листание: страницы пользователей и подпись белого списка', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/users': c => ({json: {items: [{id: String(100 + Number(c.query.page)), name: 'Стр' + c.query.page, blocked: false}], total: 45}}),
    'GET /api/admin/whitelist': {json: {users: [], ids: ['5'], total: 41}},
  }});
  const users = await open(page, 'users');
  await button(users, 'Вперёд').click();
  await expect(users.getByText('Стр1')).toBeVisible();
  await button(users, 'Вперёд').click();
  await expect(users.getByText('Страница 3 · всего 45')).toBeVisible();
  await expect(button(users, 'Вперёд')).toBeDisabled();
  await button(users, 'Назад').click();
  await expect(users.getByText('Стр1')).toBeVisible();
  const white = await open(page, 'whitelist');
  await expect(white.getByText('Страница 1 · зарегистрированных 41')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('карточка пользователя: все вкладки открываются, история платежей листается по 10', async ({page}) => {
  const api = await start(page, {routes: {
    'GET /api/admin/users/101': {json: {user: {id: '101', name: 'Анна', username: 'anna', blocked: false}, subscription_state: 'present', subscription_status: 'ACTIVE',
      subscription_expires: '2027-01-01', whitelisted: true, p2p_approved: false, web_approved: true}},
    'GET /api/admin/users/101/payments': c => ({json: {items: [{id: 1, amount: '100', method: 'yookassa', created_at: 'сегодня', status: 'paid'}], total: 15, page: Number(c.query.page)}}),
  }});
  const users = await open(page, 'users');
  await users.getByText('Анна').first().click();
  for (const tab of ['Доступ', 'Панель', 'Платежи']) await page.getByRole('tab', {name: tab}).click();
  const history = page.locator('.tab-pane:not([hidden])');
  await expect(history.getByText('Страница 1 · всего 15')).toBeVisible();
  await button(history, 'Вперёд').click();
  await expect(history.getByText('Страница 2 · всего 15')).toBeVisible();
  await expect(button(history, 'Вперёд')).toBeDisabled();
  expect(api.gets('/api/admin/users/101/payments').map(c => c.query.page)).toEqual(['0', '1']);
  expect(api.errors).toEqual([]);
});

test('напоминания: тексты напоминаний и грейса правятся на месте', async ({page}) => {
  let graceCalls = 0;
  const item = (key, text) => ({key, where: key, text, default: 'Стандарт', vars: ['days'], custom: false});
  const texts = {'remind.trial': item('remind.trial', 'Триал кончается'), 'remind.sub': item('remind.sub', 'Подписка кончается'),
    'grace.started': item('grace.started', 'Доступ сохранён на {days} дн.')};
  const api = await start(page, {routes: {
    // Поиск находит и лишнее — в карточку попадает только свой ключ.
    'GET /api/admin/texts': call => ({json: {items: [item('other.key', 'x'), texts[call.query.query]].filter(Boolean), total: 2, language: 'ru'}}),
    'GET /api/admin/grace': () => ({json: {enabled: ++graceCalls === 1, days: 7, traffic_gb: 0, strategy: 'NO_RESET', device_limit: 0, internal_squad: '', external_squad: '', reset_traffic_exit: false, active: 0}}),
  }});
  const pane = await open(page, 'reminders');
  await expect(pane.getByText('Грейс: включён')).toBeVisible();
  await expect(pane.locator('.text-item')).toHaveCount(3);
  await expect(pane.getByLabel('remind.trial')).toHaveValue('Триал кончается');
  await expect(pane.getByLabel('remind.sub')).toHaveValue('Подписка кончается');
  const area = pane.getByLabel('grace.started');
  await expect(area).toHaveValue('Доступ сохранён на {days} дн.');
  // Правка в соседнем тексте не пропадает, когда сохраняют другой.
  await pane.getByLabel('remind.sub').fill('Черновик');
  await area.fill('Новый текст {days}');
  await pane.locator('.text-item').nth(2).getByRole('button', {name: 'Сохранить', exact: true}).click();
  await expect.poll(() => api.posts('/api/admin/texts').length).toBe(1);
  expect(api.posts('/api/admin/texts')[0].body).toMatchObject({key: 'grace.started', language: 'ru', action: 'save', text: 'Новый текст {days}'});
  await expect.poll(() => api.calls.filter(c => c.path === '/api/admin/texts' && c.method === 'GET').length).toBe(4);
  await expect(pane.locator('.text-item')).toHaveCount(3);
  await expect(pane.getByLabel('remind.sub')).toHaveValue('Черновик');
  // Грейс выключили в его разделе — карточка в напоминаниях это видит.
  await open(page, 'grace');
  await expect(page.locator('section.pane[data-section="grace"]')).toBeVisible();
  const again = await open(page, 'reminders');
  await expect(again.getByText('Грейс: выключен')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('рефералы: топ сортируется', async ({page}) => {
  const rows = {
    invited: [{id: '11', username: 'ivan', name: 'Иван', invited: 5, paid: 1, earned: '10'}, {id: '12', username: '', name: '', invited: 2, paid: 2, earned: '150.50'}],
    paid: [{id: '12', username: '', name: '', invited: 2, paid: 2, earned: '150.50'}, {id: '11', username: 'ivan', name: 'Иван', invited: 5, paid: 1, earned: '10'}],
  };
  const api = await start(page, {routes: {
    'GET /api/admin/referral': {json: {enabled: true, bonus_kind: 'balance', bonus_value: 50, on_first_pay: true, invitee_kind: '', invitee_value: 0, percent: 10}},
    'GET /api/admin/referral/top': call => ({json: {items: rows[call.query.order] || []}}),
  }});
  const pane = await open(page, 'referral');
  const list = pane.locator('.ref-top .urow');
  await expect(list).toHaveCount(2);
  await expect(list.first()).toContainText('Иван');
  await pane.getByRole('radio', {name: 'Оплатили'}).click();
  await expect(list.first()).toContainText('12');
  await expect(list.first()).toContainText('150,50 ₽');
  expect(api.calls.filter(c => c.path === '/api/admin/referral/top').map(c => c.query.order)).toEqual(['invited', 'paid']);
  await pane.getByRole('radio', {name: 'Заработано'}).click();
  await expect(pane.getByText('Пока никто никого не пригласил.')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('напоминания: сбой перечитывания после сохранения текста не выглядит ошибкой', async ({page}) => {
  let gets = 0;
  const item = {key: 'remind.sub', where: 'remind.sub', text: 'Было', default: 'x', vars: [], custom: false};
  const api = await start(page, {routes: {
    'GET /api/admin/texts': call => (call.query.query === 'remind.sub' && ++gets > 1 ? {status: 500, json: {}} : {json: {items: call.query.query === 'remind.sub' ? [item] : [], total: 1, language: 'ru'}}),
  }});
  const pane = await open(page, 'reminders');
  const area = pane.getByLabel('remind.sub');
  await area.fill('Стало');
  const box = pane.locator('.text-item').filter({hasText: 'remind.sub'});
  await box.getByRole('button', {name: 'Сохранить', exact: true}).click();
  await expect.poll(() => api.posts('/api/admin/texts').length).toBe(1);
  await expect.poll(() => gets).toBe(2);
  await expect(area).toHaveValue('Стало');
  await expect(box.locator('[role=status]')).toHaveText('');
});
