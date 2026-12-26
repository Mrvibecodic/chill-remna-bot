// Раздел «Геочек»: каждая карточка сохраняет свою часть, выход моста задаётся
// по инбаундам, ход проверки обновляется сам.
const fs = require('fs');
const path = require('path');
const {test} = require('@playwright/test');
const {MODE, start, open, expect} = require('./harness');

// Экраны конструктора из ответа заглушки: другие карточки шлют их как есть.
const FIND = {id: 'find', kind: 'service', sources: [], servers: [], countries: [], pick: ['source', 'country', 'server'], show: 'both', group: 'source'};
const S1 = {id: 's1', name: '🎧 Music abroad', sources: ['spotify', 'gone'], servers: ['h1'], countries: [], pick: ['server'], show: 'both', access: 'works', group: 'source'};
// В ответе карточки экранов пустые поля заполнены.
const full = s => ({name: '', kind: '', access: '', ...s});
const cardOf = (page, pane, title) => pane.locator('.card', {has: page.getByRole('heading', {name: title, exact: true, level: 2})});

test.skip(MODE === 'old', 'только новая страница');

test('карточки сохраняются по отдельности', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const save = title => pane.locator('.card', {has: page.locator('h2', {hasText: title})}).getByRole('button', {name: 'Сохранить'});
  const last = () => api.posts('/api/admin/geocheck').at(-1).body;
  const view = {modes: ['services', 'servers', 'find'], group: 'country', columns: 2, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}], names: {'ai:gone': 'x'},
    sets: [{id: 'ai', services: ['chatgpt', 'gone']}, {id: 's1', name: '🎧 Audio', services: ['spotify']}], hide_table: true, screens: [FIND, S1]};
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
  await pane.getByLabel('Серверы сервиса').selectOption('state');
  await pane.getByLabel('Сервисов в ряду (бот)').selectOption('3');
  await pane.getByLabel('Показывать серверы, где сервис недоступен').uncheck();
  await save('Вид для пользователя');
  expect(await posted(1)).toMatchObject({modes: ['services', 'servers', 'find'], group: 'state', columns: 3, hide_no: true, hide_unknown: false, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}]});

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

  const preview = card('Как у пользователя');
  await preview.getByText('🎧 Music · 1 / 2').click();
  await expect(preview.getByText('DE <1>').first()).toBeVisible();
  await expect(preview.getByText('🇷🇺 Russia · unavailable')).toBeVisible();
  expect(api.posts('/api/admin/geocheck/find')).toHaveLength(0);
  await preview.getByText('🔎 Server finder').click();
  await expect(preview.getByText('🇩🇪 Germany · works')).toBeVisible();
  expect(api.posts('/api/admin/geocheck/find').map(c => c.body)).toEqual([{screen: FIND, select: {screen: 'find', server: '', source: '', country: ''}}]);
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

test('экраны: порядок, включение, удаление и стандартные', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const screens = cardOf(page, pane, 'Экраны раздела');
  const order = () => screens.locator('.geo-screens').first().locator('.geo-line').evaluateAll(rows => rows.map(row => row.dataset.mode));
  const save = screens.getByRole('button', {name: 'Сохранить'});
  const posted = async n => {
    await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(n);
    return api.posts('/api/admin/geocheck').at(-1).body;
  };
  const row = id => screens.locator('[data-mode=' + id + ']');
  await expect(row('services').getByText('открывается первым')).toBeVisible();
  await expect(row('s1').getByRole('button', {name: 'Вверх: 🎧 Music abroad'})).toBeHidden();

  await row('find').getByRole('button', {name: 'Вверх: 🔎 Server finder'}).click();
  await expect(screens.getByText('Есть несохранённые изменения.')).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(row('find').getByText('открывается первым')).toBeVisible();
  await expect(row('services').getByText('открывается первым')).toBeHidden();
  // Правки списка видны, пока другая карточка сохраняет своё.
  await cardOf(page, pane, 'Вид для пользователя').getByRole('button', {name: 'Сохранить'}).click();
  expect((await posted(1)).view.modes).toEqual(['services', 'servers', 'find']);
  expect(await order()).toEqual(['find', 'services', 'servers']);

  await row('s1').getByRole('checkbox').check();
  await expect(row('s1').getByRole('checkbox')).toBeFocused();
  await row('services').getByRole('checkbox').uncheck();
  await save.click();
  const body = await posted(2);
  expect(body.view).toMatchObject({modes: ['find', 'servers', 's1'], screens: [full(FIND), full(S1)], hide_table: true, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}], sets: [{id: 'ai'}, {id: 's1'}]});
  expect(body).toMatchObject({exits: {ru: 'de'}, hidden: ['ai:api_openai', 'ai:gone'], blocks: ['ai'], days: 7, enabled: true});
  await expect(screens.getByText('Сохранено.')).toBeVisible();

  // Последний включённый вид не выключается и не удаляется.
  await row('services').getByRole('checkbox').uncheck();
  await row('servers').getByRole('checkbox').uncheck();
  await row('find').getByRole('checkbox').click();
  await expect(row('find').getByRole('checkbox')).toBeChecked();
  await expect(screens.getByText('Хотя бы один вид должен быть включён.')).toBeVisible();
  await row('find').getByRole('button', {name: 'Удалить'}).click();
  await expect(row('find')).toBeVisible();
  await row('s1').getByRole('button', {name: 'Удалить'}).click();
  await save.click();
  expect((await posted(3)).view).toMatchObject({modes: ['find'], screens: [full(FIND)]});

  api.answers.push(false, true);
  await screens.getByRole('button', {name: 'Стандартные экраны'}).click();
  await expect.poll(() => api.dialogs.length).toBe(1);
  await screens.getByRole('button', {name: 'Стандартные экраны'}).click();
  const reset = (await posted(4)).view;
  expect(reset.modes).toEqual(['services', 'servers', 'find']);
  expect(reset.screens).toEqual([full(FIND),
    {id: 'bases', name: '', kind: 'base', sources: [], servers: [], countries: [], pick: ['server'], show: 'country', access: '', group: 'server'}]);
  expect(api.errors).toEqual([]);
});

test('новый экран и копия', async ({page}) => {
  const api = await start(page);
  const pane = await open(page, 'geocheck');
  const screens = cardOf(page, pane, 'Экраны раздела');
  const phone = test.info().project.name === 'phone';
  await screens.getByRole('button', {name: 'Новый экран'}).click();
  const dialog = page.locator('dialog.geo-edit');
  const save = dialog.getByRole('button', {name: 'Сохранить'});
  await save.click();
  await expect.poll(() => api.dialogs.join()).toContain('Назовите экран.');
  await dialog.getByRole('button', {name: 'Страна по геобазе'}).click();
  await expect(dialog.getByRole('textbox', {name: /^Название/})).toHaveValue('🗺 Страна по геобазе');
  await expect(dialog.getByRole('status')).toBeHidden();
  // У баз проверяется только страна.
  await dialog.getByLabel('Что в ответе').selectOption('access');
  await expect(dialog.getByText('Ответ будет пустым', {exact: false})).toBeVisible();
  await dialog.getByText('Сервисы и геобазы', {exact: true}).first().click();
  await dialog.getByLabel('Сервисы и геобазы: Найти').fill('s');
  await expect(dialog.getByRole('checkbox', {name: 'ChatGPT'})).toBeHidden();
  await dialog.getByRole('group', {name: 'Сервисы'}).getByRole('checkbox', {name: 'Spotify'}).check();
  await dialog.getByRole('checkbox', {name: 'Steam'}).check();
  await expect(dialog.getByText('Не попадут в ответ, потому что у них проверяется только страна: Steam.')).toBeVisible();
  await expect(dialog.getByLabel('Если ничего не отмечено, брать')).toBeHidden();
  await dialog.getByLabel('Что в ответе').selectOption('both');
  await dialog.getByLabel('Какие серверы').selectOption('full');
  await dialog.getByLabel('Как разложить ответ').selectOption('server');
  await dialog.locator('summary', {hasText: 'Страны'}).click();
  await dialog.getByRole('checkbox', {name: '🇳🇱 Netherlands'}).check();
  await dialog.getByRole('checkbox', {name: 'Сервер', exact: true}).check();
  await dialog.getByRole('button', {name: 'Вверх: Сервер'}).click();
  await dialog.getByRole('button', {name: 'Вверх: Сервер'}).click();
  await dialog.getByRole('textbox', {name: /^Название/}).fill('  🎬  Кино ');
  const screen = {id: 's2', name: '🎬 Кино', kind: 'base', sources: ['spotify', 'steam'], servers: [], countries: ['nl'], pick: ['server', 'source'], show: 'both', access: 'full', group: 'server'};
  await expect.poll(() => api.posts('/api/admin/geocheck/find').at(-1)?.body.screen).toEqual(screen);
  if (phone) await dialog.getByRole('tab', {name: 'Предпросмотр'}).click();
  await expect(dialog.getByText('🇩🇪 Germany · works')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await save.click();
  await expect(dialog).toHaveCount(0);
  const view = api.posts('/api/admin/geocheck').at(-1).body.view;
  expect(view.modes).toEqual(['services', 'servers', 'find', 's2']);
  expect(view.screens).toEqual([full(FIND), full(S1), screen]);

  await screens.getByRole('button', {name: 'Дублировать: 🎧 Music abroad'}).click();
  await expect(dialog.getByRole('textbox', {name: /^Название/})).toHaveValue('🎧 Music abroad — копия');
  await dialog.getByLabel('Показывать пользователям').uncheck();
  await save.click();
  await expect(dialog).toHaveCount(0);
  const copy = api.posts('/api/admin/geocheck').at(-1).body.view;
  expect(copy.modes).toEqual(['services', 'servers', 'find']);
  expect(copy.screens.at(-1)).toEqual({...full(S1), id: 's2', name: '🎧 Music abroad — копия', sources: ['gone', 'spotify']});
  expect(api.errors).toEqual([]);
});

test('правка экрана: пропавший источник, несохранённое и отказ сервера', async ({page}) => {
  let refuse = true;
  const api = await start(page, {routes: {'POST /api/admin/geocheck': () => (refuse ? {status: 400} : {json: {ok: true}})}});
  const pane = await open(page, 'geocheck');
  const screens = cardOf(page, pane, 'Экраны раздела');
  const edit = screens.getByRole('button', {name: 'Изменить: 🎧 Music abroad'});
  const dialog = page.locator('dialog.geo-edit');
  await edit.click();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  expect(api.dialogs).toEqual([]);

  await edit.click();
  await expect(dialog.locator('summary', {hasText: 'Сервисы и геобазы'})).toContainText('отмечено: 2');
  await dialog.locator('summary', {hasText: 'Сервисы и геобазы'}).click();
  await dialog.getByRole('group', {name: 'Сейчас нет в списке'}).getByRole('checkbox', {name: 'gone'}).uncheck();
  api.answers.push(false);
  await page.keyboard.press('Escape');
  await expect.poll(() => api.dialogs.join()).toContain('Изменения не сохранены.');
  await expect(dialog).toBeVisible();
  await dialog.getByRole('button', {name: 'Сохранить'}).click();
  await expect.poll(() => api.dialogs.at(-1)).toBe('Не удалось сохранить.');
  await expect(dialog).toBeVisible();
  refuse = false;
  await dialog.getByRole('button', {name: 'Сохранить'}).click();
  await expect(dialog).toHaveCount(0);
  await expect(edit).toBeFocused();
  expect(api.posts('/api/admin/geocheck').at(-1).body.view).toMatchObject({modes: ['services', 'servers', 'find'], screens: [full(FIND), {...full(S1), sources: ['spotify']}]});
  expect(api.errors).toEqual([]);
});

test('живой предпросмотр: выбор и запоздалый ответ', async ({page}) => {
  const answer = (name, value = '') => ({id: 'find', name, picks: [{dim: 'server', title: 'Server', any: 'any', value, options: [{key: 'a', name: 'DE'}, {key: 'b', name: 'NL'}]}], groups: [], note: 'note ' + name});
  const api = await start(page, {routes: {'POST /api/admin/geocheck/find': ({body}) => (body.select.server === 'a' ? {json: answer('picked', 'a')}
    : body.screen.show === 'access' ? {json: answer('slow'), delay: 1500} : {json: answer(body.screen.show)})}});
  const pane = await open(page, 'geocheck');
  await cardOf(page, pane, 'Экраны раздела').getByRole('button', {name: 'Изменить: 🔎 Server finder'}).click();
  const dialog = page.locator('dialog.geo-edit');
  const tab = async name => { if (test.info().project.name === 'phone') await dialog.getByRole('tab', {name}).click(); };
  const finds = () => api.posts('/api/admin/geocheck/find');
  await tab('Предпросмотр');
  await expect(dialog.getByText('note both')).toBeVisible();
  await dialog.getByRole('combobox', {name: /^Server/}).focus();
  await dialog.getByRole('combobox', {name: /^Server/}).selectOption('a');
  await expect(dialog.getByText('note picked')).toBeVisible();
  await expect(dialog.getByRole('combobox', {name: /^Server/})).toHaveValue('a');
  await expect(dialog.getByRole('combobox', {name: /^Server/})).toBeFocused();
  await dialog.getByRole('combobox', {name: /^Server/}).selectOption('');
  await expect(dialog.getByText('note both')).toBeVisible();

  await tab('Настройки');
  const before = finds().length;
  await dialog.getByLabel('Что в ответе').selectOption('access');
  await expect.poll(() => finds().length).toBe(before + 1);
  await dialog.getByLabel('Что в ответе').selectOption('country');
  await tab('Предпросмотр');
  await expect(dialog.getByText('note country')).toBeVisible();
  await page.waitForTimeout(1800);
  await expect(dialog.getByText('note country')).toBeVisible();
  await expect(dialog.getByText('note slow')).toHaveCount(0);
  expect(api.posts('/api/admin/geocheck')).toHaveLength(0);
  expect(api.errors).toEqual([]);
});

const point = (day, risk, level, more) => ({checked_at: '2026-12-' + day + 'T10:00:00Z', ip: '192.0.2.7', type: 'Hosting', risk, level, flags: [], changes: [], ...more});
const REPUTATION = {nodes: [
  {uuid: 'calm', name: '🇳🇱 nl-1', points: [point(24, 5, 'low', {was: {ip: '192.0.2.7', type: 'Hosting', risk: 30, level: 'medium', added: [], removed: ['VPN']}}), point(17, 30, 'medium', {flags: ['VPN']})]},
  {uuid: 'high', name: '🇫🇮 fi-1', points: [point(24, 80, 'high', {flags: ['VPN', 'proxy']})]},
  {uuid: 'worse', name: '🇩🇪 de-1', points: [
    point(24, 45, 'medium', {ip: '198.51.100.9', type: 'Residential', flags: ['VPN'], was: {ip: '192.0.2.7', type: 'Hosting', risk: 12, level: 'low', added: ['VPN'], removed: []},
      changes: [{source: 'Spotify', was: '🇩🇪 Germany', now: 'unavailable'}, {source: 'MaxMind', was: '🇩🇪 Germany', now: '🇳🇱 Netherlands'}]}),
    ...Array.from({length: 12}, (_, i) => point(String(20 - i).padStart(2, '0'), 12, 'low'))]},
  {uuid: 'n7', name: 'se-1', points: [point(24, 0, ''), point(17, 0, '')]}, {uuid: 'n5', name: 'at-1', points: [point(24, 3, 'low')]}, {uuid: 'n6', name: 'pl-1', points: [point(24, 2, 'low')]},
]};

test('репутация: хуже, лучше, отбор и история', async ({page}) => {
  // Раздел выключен, а карточка есть.
  const api = await start(page, {routes: {'GET /api/admin/geocheck/reputation': {json: REPUTATION}, 'GET /api/admin/geocheck': {json: {enabled: false, days: 7, blocks: [], view: {modes: ['services']}}}}});
  const pane = await open(page, 'geocheck');
  const card = cardOf(page, pane, 'Репутация IP');
  const node = id => card.locator('[data-node=' + id + ']');
  await expect(card.locator('.sub h3')).toHaveText(['🇩🇪 de-1', '🇫🇮 fi-1', '🇳🇱 nl-1', 'at-1', 'pl-1', 'se-1']);
  for (const line of ['Риск 45 из 100 · средний', '▲ +33', 'Риск вырос на 33', 'Уровень риска: был низкий → стал средний', 'Новые отметки: VPN', 'Сменился IP: 192.0.2.7 → 198.51.100.9', 'Сменился тип адреса: Hosting → Residential']) {
    await expect(node('worse')).toContainText(line);
  }
  await expect(node('calm')).toContainText('▼ −25');
  await expect(node('calm')).toContainText('Отметки сняты: VPN');

  await card.getByRole('radio', {name: 'Стало хуже 1'}).click();
  await expect(card.locator('.sub')).toHaveCount(1);
  await expect(card.getByRole('radio', {name: 'Стало хуже 1'})).toBeFocused();
  await node('worse').getByText('История, проверок: 13').click();
  await expect(node('worse').getByRole('img', {name: 'Риск по проверкам, из 100: 12, 12'})).toBeVisible();
  await expect(node('worse').getByText('Spotify: 🇩🇪 Germany → unavailable')).toBeVisible();
  await expect(node('worse').locator('.geo-checks > li')).toHaveCount(10);
  await node('worse').getByRole('button', {name: 'Показать ещё'}).click();
  await expect(node('worse').locator('.geo-checks > li')).toHaveCount(13);
  await node('worse').locator('.geo-risk-area').hover({position: {x: 20, y: 60}});
  await expect(node('worse').locator('.chart-tip')).toContainText('12 из 100 · низкий');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await card.getByRole('radio', {name: 'Все 6'}).click();
  await expect(node('n7')).toContainText('Риск неизвестен');
  await node('n7').getByText('История, проверок: 2').click();
  await expect(node('n7').locator('.geo-risk')).toHaveCount(0);
  await node('high').getByText('История, проверок: 1').click();
  await expect(node('high').getByText('График появится после второй проверки.')).toBeVisible();
  expect(api.errors).toEqual([]);
});

test('репутация: пусто, потом данные после проверки', async ({page}) => {
  let done = false;
  const api = await start(page, {routes: {'GET /api/admin/geocheck/reputation': () => ({json: done ? REPUTATION : {nodes: []}}),
    'POST /api/admin/geocheck/run': () => { done = true; return {json: {ok: true}}; }}});
  const pane = await open(page, 'geocheck');
  const card = cardOf(page, pane, 'Репутация IP');
  await expect(card.getByText('Данных пока нет', {exact: false})).toBeVisible();
  await pane.getByRole('button', {name: 'Проверить сейчас'}).click();
  await expect(card.getByText('🇩🇪 de-1')).toBeVisible({timeout: 8000});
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
