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
  const base = {enabled: true, days: 7, blocks: ['ai'], hidden: ['ai:api_openai', 'ai:gone'], exits: {ru: 'de'}};

  // Несохранённый период чужая карточка не пишет.
  await pane.getByLabel('Проверять раз в, дней').fill('3');
  await pane.getByLabel('🗺 Country').check();
  await pane.getByText('Строк: 1 / 2').click();
  await pane.getByLabel('Claude').uncheck();
  await expect(pane.getByText('Строк: 0 / 2')).toBeVisible();
  await save('Что показывать').click();
  await expect.poll(() => api.posts('/api/admin/geocheck').length).toBe(1);
  expect(last()).toEqual({...base, blocks: ['country', 'ai'], hidden: ['ai:gone', 'ai:claude_access', 'ai:api_openai']});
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
