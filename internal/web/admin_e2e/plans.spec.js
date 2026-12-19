// Раздел «Тарифы»: карточки со счётчиками пользователей и окно тарифа, где
// одна кнопка сохраняет только изменённые поля.
const {test} = require('@playwright/test');
const {MODE, start, open, expect, PLAN} = require('./harness');

test.beforeEach(() => {
  test.skip(MODE === 'old', 'раздел есть только на новой странице');
});

const VIP = {Code: 'vip', Name: 'VIP', Icon: '💎', Enabled: false, Kind: '', Currency: '₽', TrafficGB: 0, DeviceLimit: 5, Strategy: 'NO_RESET',
  Durations: [{months: 1, base: '349'}, {months: 12, base: '3290', p2p: '3000'}], IntSquads: [], ExtSquad: '', Availability: 'link'};
const ROUTES = {
  'GET /api/admin/plans': {json: {items: [PLAN, VIP], stats: {base: {users: 10, paid: 7, granted: 2}, vip: {users: 4, paid: 1, granted: 3}}}},
};

test('карточки: значок в названии, цена, счётчики и сводка', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  const vip = plans.locator('[data-plan-code="vip"]');
  await expect(vip).toContainText('💎 VIP');
  await expect(vip).toContainText('349 ₽');
  await expect(vip).toContainText('По ссылке');
  await expect(vip).toContainText('1 платно');
  await expect(vip).toContainText('3 от админа');
  await expect(plans.locator('.plan-summary')).toContainText('14');
  await expect(plans.locator('.plan-summary')).toContainText('1 из 2');
  // Фильтр и поиск.
  await plans.getByRole('radio', {name: /Выключены/}).click();
  await expect(plans.locator('.plan-card')).toHaveCount(1);
  await plans.getByRole('radio', {name: /Все/}).click();
  await plans.getByLabel('Поиск тарифа').fill('баз');
  await expect(plans.locator('.plan-card')).toHaveCount(1);
  await expect(plans.locator('[data-plan-code="base"]')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('сбой счётчиков не мешает списку', async ({page}) => {
  const api = await start(page, {routes: {'GET /api/admin/plans': {json: {items: [PLAN]}}}});
  const plans = await open(page, 'plans');
  await expect(plans.locator('[data-plan-code="base"]')).toContainText('Нет данных о пользователях.');
  await expect(plans.locator('.plan-summary')).toContainText('—');
  expect(api.errors).toEqual([]);
});

test('переключатель на карточке включает тариф без открытия окна', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"] .plan-switch').click();
  await expect.poll(() => api.posts('/api/admin/plans/vip/enabled').length).toBe(1);
  expect(api.posts('/api/admin/plans/vip/enabled')[0].body).toEqual({enabled: true});
  await expect(page.locator('dialog.plan-dlg')).toHaveCount(0);
});

test('окно тарифа сохраняет только изменённые поля всех вкладок', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await expect(dlg.getByRole('heading', {name: '💎 VIP'})).toBeVisible();
  await dlg.getByLabel('Название', {exact: true}).fill('VIP+');
  await dlg.getByRole('tab', {name: 'Цены'}).click();
  // 12 мес.: новая цена перевода; 1 мес. снимается с продажи; 3 мес. ставится.
  const year = dlg.locator('.plan-period').nth(3);
  await year.getByLabel('Перевод').fill('2900');
  await dlg.locator('.plan-period').nth(0).locator('.plan-switch').click();
  const quarter = dlg.locator('.plan-period').nth(1);
  await quarter.locator('.plan-switch').click();
  await quarter.getByLabel('Базовая цена').fill('990');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dlg.getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/plans/vip/text').map(c => c.body)).toEqual([{field: 'plan_name', value: 'VIP+'}]);
  expect(api.posts('/api/admin/plans/vip/pricing').map(c => c.body)).toEqual([
    {field: 'base', months: 1, value: ''},
    {field: 'base', months: 3, value: '990'},
    {field: 'p2p', months: 12, value: '2900'},
  ]);
  expect(api.errors).toEqual([]);
});

test('ошибка одного поля видна в окне, остальные сохраняются', async ({page}) => {
  const api = await start(page, {routes: {...ROUTES,
    'POST /api/admin/plans/vip/pricing': call => (call.body.field === 'device_limit' ? {status: 400} : {json: {ok: true}}),
  }});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByLabel('Валюта').fill('USD');
  await dlg.getByLabel('Лимит устройств').fill('7');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dlg.getByRole('status')).toHaveText('Не сохранено: лимит устройств.');
  expect(api.posts('/api/admin/plans/vip/pricing').map(c => c.body.field)).toEqual(['currency', 'device_limit']);
});

test('закрытие окна с несохранёнными правками спрашивает подтверждение', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByLabel('Название', {exact: true}).fill('Другое');
  api.answers.push(false);
  await dlg.getByRole('button', {name: 'Закрыть'}).click();
  await expect.poll(() => api.dialogs.length).toBe(1);
  await expect(dlg).toBeVisible();
  await dlg.getByRole('button', {name: 'Закрыть'}).click();
  await expect(dlg).toHaveCount(0);
  expect(api.posts('/api/admin/plans/vip/text')).toHaveLength(0);
});

test('сквады срока и режим доступа уходят кнопкой окна', async ({page}) => {
  const api = await start(page, {routes: {...ROUTES,
    'GET /api/admin/plans/vip/access': {json: {mode: 'link', link: 'https://t.me/bot?start=plan_k', items: []}},
  }});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('tab', {name: 'Доступ'}).click();
  await expect(dlg.getByLabel('Ссылка на тариф')).toHaveValue('https://t.me/bot?start=plan_k');
  await dlg.getByRole('radio', {name: /Для всех/}).click();
  await dlg.getByRole('tab', {name: 'Сквады'}).click();
  await dlg.getByLabel('Срок', {exact: true}).selectOption('12');
  await dlg.getByText('🇩🇪 DE').click();
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dlg.getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/plans/vip/access').map(c => c.body)).toEqual([{mode: 'all', confirm: false}]);
  expect(api.posts('/api/admin/plans/vip/squads').map(c => c.body)).toEqual([{months: 12, internal: ['sq2'], external: ''}]);
});

test('трафик-тариф: пакеты меняются, добавляются и удаляются при сохранении', async ({page}) => {
  const traffic = {Code: 'gb', Name: 'Трафик', Enabled: true, Kind: 'traffic', TrafficGB: 50, Durations: [],
    Traffic: {price: '99', stars: 50, packs: [{id: 'p1', gb: 10, price: '99', stars: 50}, {id: 'p2', gb: 50, price: '299', stars: 150}]}};
  const api = await start(page, {routes: {'GET /api/admin/plans': {json: {items: [traffic], stats: {}}}}});
  const plans = await open(page, 'plans');
  await expect(plans.locator('[data-plan-code="gb"]')).toContainText('пакетов: 2');
  await plans.locator('[data-plan-code="gb"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('tab', {name: 'Трафик и пакеты'}).click();
  const packs = dlg.locator('.plan-pack');
  await packs.nth(0).getByLabel('Цена').fill('120');
  await packs.nth(1).getByRole('button', {name: 'Удалить пакет'}).click();
  await dlg.getByRole('button', {name: 'Добавить пакет'}).click();
  await packs.nth(2).getByLabel('ГБ').fill('100');
  await packs.nth(2).getByLabel('Цена').fill('499');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dlg.getByRole('status')).toHaveText('Сохранено.');
  expect(api.posts('/api/admin/plans/gb/traffic').map(c => c.body)).toEqual([
    {action: 'pack_price', id: 'p1', value: '120', confirm: false},
    {action: 'pack_delete', id: 'p2', value: '', confirm: true},
    {action: 'pack_add', id: '', value: '100 / 499 / 0', confirm: false},
  ]);
});

test('после сбоя обновления списка окно не даёт сохранить второй раз', async ({page}) => {
  const traffic = {Code: 'gb', Name: 'Трафик', Enabled: true, Kind: 'traffic', TrafficGB: 50, Durations: [], Traffic: {price: '99', packs: []}};
  let saved = false;
  const api = await start(page, {routes: {
    'GET /api/admin/plans': () => (saved ? {status: 500} : {json: {items: [traffic], stats: {}}}),
    'POST /api/admin/plans/gb/traffic': () => { saved = true; return {json: {ok: true}}; },
  }});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="gb"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('tab', {name: 'Трафик и пакеты'}).click();
  await dlg.getByRole('button', {name: 'Добавить пакет'}).click();
  await dlg.locator('.plan-pack').getByLabel('ГБ').fill('10');
  // Новый пакет без цены не отправляется.
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.dialogs.length).toBe(1);
  expect(api.dialogs[0]).toContain('укажите трафик и цену');
  expect(api.posts('/api/admin/plans/gb/traffic')).toHaveLength(0);
  await dlg.locator('.plan-pack').getByLabel('Цена').fill('99');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dlg.getByRole('status')).toContainText('Обновите страницу');
  await expect(dlg.getByRole('button', {name: 'Сохранить'})).toBeDisabled();
  expect(api.posts('/api/admin/plans/gb/traffic')).toHaveLength(1);
  // Закрытие не спрашивает о «несохранённых» правках, которые уже записаны.
  await dlg.getByRole('button', {name: 'Закрыть'}).click();
  await expect(dlg).toHaveCount(0);
  expect(api.dialogs).toHaveLength(1);
});

test('Escape закрывает меню «⋯», а не окно; пункт меню срабатывает', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('button', {name: 'Ещё'}).click();
  await expect(dlg.getByRole('menu')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dlg.getByRole('menu')).toBeHidden();
  await expect(dlg).toBeVisible();
  await dlg.getByRole('button', {name: 'Ещё'}).click();
  await dlg.getByRole('menuitem', {name: 'Выше в списке'}).click();
  await expect.poll(() => api.posts('/api/admin/plans/vip/move').length).toBe(1);
  expect(api.posts('/api/admin/plans/vip/move')[0].body).toEqual({delta: -1});
});

test('нечисловой трафик доп-подписки не превращается в «как в общих»', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('tab', {name: 'Доп-подписка'}).click();
  await dlg.getByLabel('Трафик, ГБ').pressSequentially('1e');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.dialogs.length).toBe(1);
  expect(api.posts('/api/admin/plans/vip/addsub')).toHaveLength(0);
});

test('нечисловой ввод в пустом поле срока не выглядит как «изменений нет»', async ({page}) => {
  const api = await start(page, {routes: ROUTES});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('tab', {name: 'Цены'}).click();
  await dlg.locator('.plan-period').nth(0).getByLabel('Stars').pressSequentially('1e');
  await dlg.getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.dialogs.length).toBe(1);
  expect(api.dialogs[0]).toContain('Заполните числовое поле');
  expect(api.posts('/api/admin/plans/vip/pricing')).toHaveLength(0);
});

test('порядок без обновлённого списка помечает окно устаревшим', async ({page}) => {
  let moved = false;
  const api = await start(page, {routes: {...ROUTES,
    'GET /api/admin/plans': () => (moved ? {status: 500} : ROUTES['GET /api/admin/plans']),
    'POST /api/admin/plans/vip/move': () => { moved = true; return {json: {ok: true}}; },
  }});
  const plans = await open(page, 'plans');
  await plans.locator('[data-plan-code="vip"]').click();
  const dlg = page.locator('dialog.plan-dlg');
  await dlg.getByRole('button', {name: 'Ещё'}).click();
  await dlg.getByRole('menuitem', {name: 'Выше в списке'}).click();
  await expect(dlg.getByRole('status')).toHaveText('Список не обновился. Обновите страницу.');
  await expect(dlg.getByRole('button', {name: 'Сохранить'})).toBeDisabled();
  expect(api.posts('/api/admin/plans/vip/move')).toHaveLength(1);
});
