// Раздел «Геочек»: каждая карточка сохраняет свою часть, выход моста задаётся
// по инбаундам, ход проверки обновляется сам.
const fs = require('fs');
const path = require('path');
const {test} = require('@playwright/test');
const {MODE, start, open, expect} = require('./harness');

test.skip(MODE === 'old', 'только новая страница');

test('карточки сохраняются по отдельности', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const save = title => pane.locator('.card', {has: page.locator('h2', {hasText: title})}).getByRole('button', {name: 'Сохранить'});
  const last = () => api.posts('/api/admin/geocheck').at(-1).body;
  const view = {modes: ['services', 'servers'], group: 'country', columns: 2, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}], names: {'ai:gone': 'x'},
    sets: [{id: 'ai', services: ['chatgpt', 'gone']}, {id: 's1', name: '🎧 Audio', services: ['spotify']}], hide_table: true};
  const base = {enabled: true, days: 7, blocks: ['ai'], hidden: ['ai:api_openai', 'ai:gone'], exits: {ru: 'de'}, view};

  // Несохранённый период чужая карточка не пишет.
  await pane.getByLabel('Проверять раз в, дней').fill('3');
  await pane.getByRole('checkbox', {name: '🗺 Country'}).check();
  await pane.getByRole('button', {name: 'Вверх: 🗺 Country'}).click();
  await pane.getByText('Строк: 1 / 2').click();
  const blocks = pane.locator('.card', {has: page.locator('h2', {hasText: 'Что показывать'})});
  await blocks.getByRole('checkbox', {name: 'Claude'}).uncheck();
  await blocks.getByLabel('Своё название: Claude').fill('  Клод  ');
  await expect(pane.getByText('Строк: 0 / 2')).toBeVisible();
  await save('Что показывать').click();
  await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(1);
  expect(last()).toEqual({...base, blocks: ['country', 'ai'], hidden: ['ai:gone', 'ai:claude_access', 'ai:api_openai'], view: {...view, names: {'ai:gone': 'x', 'ai:claude_access': 'Клод'}}});
  await expect(pane.getByLabel('Проверять раз в, дней')).toHaveValue('3');

  await expect(pane.getByLabel('Чей результат показывать').nth(2)).toHaveValue('de');
  await pane.getByLabel('Инбаунд RU-NL').selectOption('nl');
  await save('Ноды').click();
  await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(2);
  expect(last()).toEqual({...base, exits: {ru: 'de', 'ru/b': 'nl'}});

  await save('Геочек').click();
  await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(3);
  expect(last()).toEqual({...base, days: 3});
  expect(api.errors).toEqual([]);
});

test('вид, кнопка и сервисы', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const card = title => pane.locator('.card', {has: page.locator('h2', {hasText: title})});
  const save = title => card(title).getByRole('button', {name: 'Сохранить'}).click();
  const posted = async n => {
    await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(n);
    return api.posts('/api/admin/geocheck').at(-1).body.view;
  };
  await pane.getByLabel('Открывать первым').selectOption('servers');
  await pane.getByLabel('Серверы сервиса').selectOption('state');
  await pane.getByLabel('Сервисов в ряду (бот)').selectOption('3');
  await pane.getByLabel('Показывать серверы, где сервис недоступен').uncheck();
  await save('Вид для пользователя');
  expect(await posted(1)).toMatchObject({modes: ['servers', 'services'], group: 'state', columns: 3, hide_no: true, hide_unknown: false, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}]});

  const services = pane.locator('.card', {has: page.getByRole('heading', {name: 'Сервисы', exact: true})});
  await expect(services.getByLabel('Своё название: Spotify')).toHaveValue('🎧 Music');
  await services.getByRole('button', {name: 'Вверх: Claude'}).click();
  await services.getByRole('button', {name: 'Вверх: Claude'}).click();
  await services.getByRole('checkbox', {name: 'ChatGPT'}).uncheck();
  await services.getByLabel('Своё название: Spotify').fill('');
  await services.getByRole('button', {name: 'Сохранить'}).click();
  expect((await posted(2)).services).toEqual([{id: 'claude'}, {id: 'spotify'}, {id: 'chatgpt', hidden: true}, {id: 'gone', hidden: true}]);

  await expect(pane.getByLabel('Подпись и эмодзи')).toHaveValue('🌍 Services');
  await pane.getByLabel('Подпись и эмодзи').fill('🎧 Где что работает');
  await pane.getByLabel('Премиум-иконка').fill('777');
  await pane.getByLabel('Цвет').selectOption('success');
  await save('Кнопка раздела');
  expect(await posted(3)).toMatchObject({button_icon: '777', button_style: 'success'});
  expect(api.posts('/api/admin/texts').map(c => c.body)).toEqual([{key: 'btn.geocheck', language: 'ru', action: 'save', text: '🎧 Где что работает', confirm_warnings: false}]);

  await pane.getByLabel('По сервисам: сервис → страны и серверы').uncheck();
  await pane.getByLabel('По серверам: сервер → сервисы и страны').uncheck();
  await save('Вид для пользователя');
  await expect(pane.getByText('Включите хотя бы один вид.')).toBeVisible();
  expect(api.posts('/api/admin/geocheck')).toHaveLength(3);

  const preview = card('Как у пользователя');
  await preview.getByText('🎧 Music · 1 / 2').click();
  await expect(preview.getByText('DE <1>').first()).toBeVisible();
  await expect(preview.getByText('🇷🇺 Russia · unavailable')).toBeVisible();
  await expect(card('Тексты раздела').getByText('btn.geocheck', {exact: true})).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  if (process.env.SHOT) await page.screenshot({path: '/tmp/look-' + test.info().project.name + '.png', fullPage: true});
  expect(api.errors).toEqual([]);
});

test('подборки и подсказки', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const card = title => pane.locator('.card', {has: page.getByRole('heading', {name: title, exact: true})});
  const sets = card('Подборки');
  const posted = async n => {
    await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(n);
    return api.posts('/api/admin/geocheck').at(-1).body.view;
  };
  await expect(sets.getByLabel('Название подборки').first()).toHaveAttribute('placeholder', '🤖 AI set');
  await sets.getByText('Сервисов: 1').first().click();
  await sets.getByRole('checkbox', {name: 'Claude'}).first().check();
  await expect(sets.getByText('Сервисов: 2')).toBeVisible();
  await sets.getByRole('button', {name: 'Добавить'}).click();
  await sets.getByRole('button', {name: 'Сохранить'}).click();
  await expect(sets.getByText('Назовите подборку.')).toBeVisible();
  expect(api.posts('/api/admin/geocheck')).toHaveLength(0);
  await sets.getByLabel('Название подборки').last().fill('  🎮  Игры ');
  await sets.getByRole('checkbox', {name: 'Spotify'}).last().check();
  await sets.getByRole('button', {name: 'Вверх: 🎧 Audio'}).click();
  await sets.getByRole('button', {name: 'Сохранить'}).click();
  expect((await posted(1)).sets).toEqual([{id: 's1', name: '🎧 Audio', services: ['spotify']}, {id: 'ai', services: ['gone', 'chatgpt', 'claude']}, {id: 's2', name: '🎮 Игры', services: ['spotify']}]);

  await sets.getByRole('button', {name: 'Удалить'}).first().click();
  await sets.getByRole('button', {name: 'Сохранить'}).click();
  expect((await posted(2)).sets.map(s => s.id)).toEqual(['s1']);

  const look = card('Вид для пользователя');
  await expect(look.getByLabel('Таблица сервисов и серверов на широком экране')).not.toBeChecked();
  await look.getByLabel('Советовать, какой сервер включить').uncheck();
  await look.getByRole('button', {name: 'Сохранить'}).click();
  expect(await posted(3)).toMatchObject({hide_advice: true, hide_plans: false, hide_watch: false, hide_table: true, sets: [{id: 'ai'}, {id: 's1'}]});

  const preview = card('Как у пользователя');
  await preview.getByText('🤖 AI set · 1 / 2').click();
  await expect(preview.getByText('Switch to: DE')).toBeVisible();
  await expect(preview.getByText('DE <1> · 🤖')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  if (process.env.SHOT) await card('Подборки').screenshot({path: '/tmp/sets-' + test.info().project.name + '.png'});
  expect(api.errors).toEqual([]);
});

test('иконка кнопки не принята', async ({page}) => {
  const api = await start(page, {routes: {'POST /api/admin/geocheck': {status: 400, json: {error: 'icon_rejected'}}}});
  const pane = await open(page, 'geocheck');
  await pane.getByLabel('Премиум-иконка').fill('777');
  await pane.locator('.card', {has: page.locator('h2', {hasText: 'Кнопка раздела'})}).getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.dialogs.join()).toContain('Telegram не принял иконку');
  await expect(pane.getByText('Не удалось сохранить.')).toBeVisible();
});

test('причина сбоя панели, пропущенные хосты и выход скрытого инбаунда', async ({page}) => {
  const api = await start(page, {routes: {'GET /api/admin/geocheck': {json: {enabled: false, days: 7, blocks: [], hidden: [], exits: {ru: 'gone', 'ru/off': 'de'}, catalog: [],
    nodes: [{id: 'ru', name: 'bridge', connected: true, needed: true, inbounds: []}], nodes_error: 'HTTP 403', unlinked: ['Германия'], running: false, done: 0, total: 0}}}});
  const pane = await open(page, 'geocheck');
  await expect(pane.getByText('Панель не отдала список нод: HTTP 403 Не показываются: Германия.')).toBeVisible();
  await expect(pane.getByLabel('Чей результат показывать')).toHaveValue('gone');
  await pane.locator('.card', {has: page.locator('h2', {hasText: 'Ноды'})}).getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(1);
  expect(api.posts('/api/admin/geocheck')[0].body.exits).toEqual({ru: 'gone', 'ru/off': 'de'});
  expect(api.errors).toEqual([]);
});

const DETAIL = {...JSON.parse(fs.readFileSync(path.join(__dirname, '../../remnawave/testdata/geocheck.json'), 'utf8')),
  findings: [{id: 'x', title: '<img src=x onerror=alert(1)>', severity: 'warn', detail: 'detail'}]};
DETAIL.connectivity.targets[0].hops = [{ttl: 1, addr: '192.0.2.1', asn: 64500, as_name: 'EXAMPLE', avg_ms: 1.2, loss: 0.4}];

for (const lang of ['ru', 'en']) {
  test('подробный отчёт и вид пользователя · ' + lang, async ({page}) => {
    const ru = lang === 'ru';
    const api = await start(page, {lang, routes: {'GET /api/admin/geocheck/nodes/de': {json: {checked_at: '2026-12-25T10:00:00Z', hosts: ['DE 1', 'Bridge'],
      user: [{title: 'AI', lines: ['✅ Claude']}], detail: DETAIL}}}});
    const pane = await open(page, 'geocheck');
    await expect(pane.getByRole('button', {name: ru ? 'Подробный отчёт' : 'Detailed report'})).toHaveCount(1);
    await pane.getByRole('button', {name: ru ? 'Подробный отчёт' : 'Detailed report'}).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toContainText('198.51.100.34');
    await expect(dialog).toContainText(ru ? 'Нидерланды' : 'Netherlands');
    await expect(dialog.getByText('<img src=x onerror=alert(1)>')).toBeVisible();
    await dialog.getByText(ru ? 'Узлов: 1' : 'Hops: 1').click();
    await expect(dialog.getByRole('cell', {name: '192.0.2.1'})).toBeVisible();
    await expect(dialog.getByRole('cell', {name: '40%'})).toBeVisible();
    if (!ru) expect(await dialog.innerText()).not.toMatch(/[А-Яа-я]/);
    const [download] = await Promise.all([page.waitForEvent('download'), dialog.getByRole('button', {name: ru ? 'Скачать JSON' : 'Download JSON'}).click()]);
    expect(download.suggestedFilename()).toBe('geocheck.json');
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    if (process.env.SHOT) await page.screenshot({path: '/tmp/rep-' + lang + '-' + test.info().project.name + '.png'});
    await dialog.getByRole('tab', {name: ru ? 'Как у пользователя' : 'As users see it'}).click();
    await expect(dialog.getByText('DE 1, Bridge')).toBeVisible();
    await expect(dialog.getByText('✅ Claude')).toBeVisible();
    await expect(dialog.getByText('198.51.100.34', {exact: true})).toBeHidden();
    await page.keyboard.press('Escape');
    await expect(dialog).toHaveCount(0);
    expect(api.errors).toEqual([]);
  });
}

test('ход проверки и сбой ноды', async ({page}) => {
  let polls = -1;
  const node = done => ({id: 'nl', name: 'nl-1', flag: '🇳🇱', connected: true, needed: true, inbounds: [], error: done ? '' : 'timeout', checked_at: done ? '2026-12-25T10:00:00Z' : ''});
  const api = await start(page, {routes: {'GET /api/admin/geocheck': () => {
    polls++;
    return {json: {enabled: true, days: 7, blocks: [], hidden: [], exits: {}, catalog: [], nodes: [node(polls > 1)], running: polls === 1, done: 0, total: 1}};
  }}});
  const pane = await open(page, 'geocheck');
  await expect(pane.getByText('Сбой проверки')).toBeVisible();
  await expect(pane.getByText('timeout')).toBeVisible();
  await pane.getByRole('button', {name: 'Проверить сейчас'}).click();
  await expect(pane.getByRole('button', {name: 'Проверка: 0 / 1'})).toBeDisabled({timeout: 8000});
  await expect(pane.getByRole('button', {name: 'Проверить сейчас'})).toBeEnabled({timeout: 8000});
  await expect(pane.getByText('Проверена', {exact: true})).toBeVisible();
  await expect(pane.getByText('timeout')).toHaveCount(0);
  expect(api.posts('/api/admin/geocheck/run')).toHaveLength(1);
  expect(api.errors).toEqual([]);
});
