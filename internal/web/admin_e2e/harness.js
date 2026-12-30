// Заглушка API и общие шаги для тестов кабинета.
const fs = require('fs');
const path = require('path');
const {expect} = require('@playwright/test');

const WEB = path.join(__dirname, '..');
const MODE = process.env.ADMIN_PAGE === 'old' ? 'old' : 'new';

function scriptOrder() {
  const src = fs.readFileSync(path.join(WEB, 'admin_page.go'), 'utf8');
  const list = src.match(/var adminScripts = \[\]string\{([\s\S]*?)\n\}/)[1];
  return [...list.matchAll(/"([^"]+\.js)"/g)].map(m => m[1]);
}

function pageHTML(lang = 'ru') {
  if (MODE === 'old') return fs.readFileSync(process.env.ADMIN_OLD_HTML, 'utf8');
  const dict = lang === 'en' ? fs.readFileSync(path.join(WEB, 'admin_static', 'en.json'), 'utf8') : '{}';
  const scripts = scriptOrder().map(name => `<script src="static/${name}"></script>`).join('\n');
  return fs.readFileSync(path.join(WEB, 'admin.html'), 'utf8')
    .replace('<html lang="ru"', `<html lang="${lang}"`)
    .replace('{{I18N}}', dict).replace(/\{\{VERSION\}\}/g, 'test').replace('{{SCRIPTS}}', scripts)
    .replace(/\{\{RU_CURRENT\}\}/g, lang === 'ru' ? ' aria-current="page"' : '').replace(/\{\{EN_CURRENT\}\}/g, lang === 'en' ? ' aria-current="page"' : '');
}

const PLAN = {Code: 'base', Name: 'Базовый', Enabled: true, Kind: '', Durations: [{months: 1, base: '100'}, {months: 3, base: '270'}], IntSquads: ['sq1'], ExtSquad: ''};
// Ответы по умолчанию. Значение — объект ответа или функция (call) => ответ.
const DEFAULTS = {
  'GET /api/admin/session': {json: {csrf_token: 'csrf-1', expires_at: '2030-01-01T00:00:00Z'}},
  'GET /api/admin/auth/csrf': {json: {csrf_token: 'csrf-pre'}},
  'GET /api/admin/config': {json: {telegram: false, name: 'Demo VPN'}},
  'GET /api/admin/users': {json: {items: [{id: '101', name: 'Анна', username: 'anna', blocked: false, subscription_expires: ''}], total: 1, page: 0}},
  'GET /api/admin/dashboard': {json: {users: 1, active_cached: 1, trial_cached: 0, panel: 'available'}},
  'GET /api/admin/analytics': {json: {today_rub: 0, days_7_rub: 0, days_30_rub: 0, total_rub: 0, payments: 0, payments_today: 0, payments_7: 0, payments_30: 0, payers: 0, users: 1, conversion: 0, popular_months: 0, popular_count: 0, methods: {}}},
  'GET /api/admin/system-status': {json: {configured: true, database: 'sqlite', panel_mode: 'remote', methods: '', panel_available: true, panel_users: 1,
    resources: {memory_used: 104857600, memory_limit: 536870912, memory_scope: 'container', cpu_percent: 3.25, cores: 2, load_avg: '0.10 0.20 0.30'}}},
  'GET /api/admin/plans': {json: {items: [PLAN]}},
  'GET /api/admin/trial/squads': {json: {internal_known: true, external_known: true, internal: {sq1: '🇳🇱 NL', sq2: '🇩🇪 DE'}, external: {}}},
  'GET /api/admin/grace': {json: {enabled: true, days: 7, traffic_gb: 5, strategy: 'NO_RESET', device_limit: 0, internal_squad: 'sq1', external_squad: '', reset_traffic_exit: true, active: 2}},
  'GET /api/admin/geocheck': {json: {enabled: true, days: 7, blocks: ['ai'], hidden: ['ai:api_openai', 'ai:gone'], exits: {ru: 'de'}, running: false, done: 0, total: 0,
    view: {modes: ['services', 'servers', 'find'], group: 'country', columns: 2, services: [{id: 'spotify', name: '🎧 Music'}, {id: 'gone', hidden: true}], names: {'ai:gone': 'x'},
      sets: [{id: 'ai', services: ['chatgpt', 'gone']}, {id: 's1', name: '🎧 Audio', services: ['spotify']}], hide_table: true,
      screens: [{id: 'find', kind: 'service', sources: [], servers: [], countries: [], pick: ['source', 'country', 'server'], show: 'both', group: 'source'},
        {id: 's1', name: '🎧 Music abroad', sources: ['spotify', 'gone'], servers: ['h1'], countries: [], pick: ['server'], show: 'both', access: 'works', group: 'source'}]},
    services: [{id: 'spotify', name: 'Spotify'}, {id: 'chatgpt', name: 'ChatGPT'}, {id: 'claude', name: 'Claude'}],
    sources: [{id: 'spotify', name: 'Spotify', checks: true}, {id: 'chatgpt', name: 'ChatGPT', checks: true}, {id: 'claude', name: 'Claude', checks: true}, {id: 'steam', name: 'Steam'},
      {id: 'geoip:maxmind', name: 'MaxMind', base: true}, {id: 'country:consensus', name: 'Server country', base: true}],
    hosts: [{id: 'h1', name: '🇩🇪 DE'}, {id: 'h2', name: '🇳🇱 NL'}], countries: [{id: 'de', name: '🇩🇪 Germany'}, {id: 'nl', name: '🇳🇱 Netherlands'}],
    set_names: {ai: '🤖 AI set'}, standard_screens: [
      {id: 'find', name: '🔎 Server finder', kind: 'service', sources: [], servers: [], countries: [], pick: ['source', 'country', 'server'], show: 'both', group: 'source'},
      {id: 'bases', name: '🗺 Databases', kind: 'base', sources: [], servers: [], countries: [], pick: ['server'], show: 'country', group: 'server'}],
    catalog: [{id: 'country', title: '🗺 Country', items: [{id: 'consensus', name: 'Server country'}]}, {id: 'ai', title: '🤖 AI', items: [{id: 'claude_access', name: 'Claude'}, {id: 'api_openai', name: 'OpenAI API'}]}],
    nodes: [{id: 'de', name: 'de-1', flag: '🇩🇪', connected: true, needed: true, inbounds: [{id: 'main', name: 'VLESS'}], checked_at: '2026-12-25T10:00:00Z'},
      {id: 'nl', name: 'nl-1', flag: '🇳🇱', connected: true, needed: true, inbounds: [{id: 'main', name: 'VLESS'}], error: 'timeout'},
      {id: 'ru', name: 'bridge', connected: true, needed: false, inbounds: [{id: 'a', name: 'RU-DE'}, {id: 'b', name: 'RU-NL'}]}]}},
  'GET /api/admin/geocheck/reputation': {json: {nodes: [{uuid: 'de', name: 'de-1', points: [{checked_at: '2026-12-25T10:00:00Z', ip: '192.0.2.1', type: 'Hosting', risk: 12, level: 'low', flags: [], changes: []}]}]}},
  'POST /api/admin/geocheck/find': {json: {id: 'find', icon: '🔎', name: 'Server finder', checked: 'Checked today',
    picks: [{dim: 'source', title: 'Service', any: 'any', value: '', options: [{key: 'k1', name: 'Spotify'}, {key: 'k2', name: 'Claude'}]}],
    groups: [{title: 'Spotify', rows: [{name: 'DE <1>', text: 'works', tone: 'ok', country: {flag: '🇩🇪', code: 'de', name: 'Germany'}}]}]}},
  'GET /api/admin/geocheck/texts': {json: {items: [{key: 'btn.geocheck', where: 'Button', text: '🌍 Services', default: '🌍 Services', vars: [], custom: false}], total: 1, language: 'ru'}},
  'GET /api/admin/geocheck/preview': {json: {button: '🌍 Services', style: 'primary', page: {modes: ['services', 'servers', 'find'], screens: [{id: 'find', icon: '🔎', name: 'Server finder'}],
    sets: [{id: 'set:ai', icon: '🤖', name: 'AI set', count: '1 / 2', advice: 'Switch to: DE', groups: []}],
    texts: {title: 'Services and countries', hint_services: 'hint 1', hint_servers: 'hint 2', tab_services: 'By service', tab_servers: 'By server', none: 'none', service_empty: 'nowhere'},
    services: [{id: 'spotify', icon: '🎧', name: 'Music', count: '1 / 2', groups: [{country: {flag: '🇩🇪', code: 'de', name: 'Germany'}, rows: [{name: 'DE <1>', text: 'works', tone: 'ok'}]},
      {title: 'Unavailable', tone: 'bad', rows: [{name: 'RU', text: 'unavailable', tone: 'bad', country: {flag: '🇷🇺', code: 'ru', name: 'Russia'}}]}]}],
    servers: [{id: 'de', names: ['DE <1>'], marks: '🤖', checked: '', blocks: [{id: 'ai', title: 'AI', rows: [{name: 'Claude', text: 'works', tone: 'ok'}]}]}]}}},
  'GET /api/admin/trial': {json: {enabled: true, days: 3, traffic_gb: 0, device_limit: 0, reset_unused_pct: 0, reset_unused_max: 0, strategy: '', internal_squads: [], external_squad_uuid: ''}},
  'GET /api/admin/legal': {json: {terms: {text: 'Условия', url: ''}, privacy: {text: 'Политика', url: ''}, in_menu: true, gate_buy: true, gate_start: false, on_pay: false}},
  'GET /api/admin/texts': {json: {items: [{key: 'menu.title', where: 'Главное меню', text: 'Привет', default: 'Привет', vars: [], custom: false}], total: 1, language: 'ru'}},
  'GET /api/admin/access-requests': {json: {items: [], total: 0}},
  'GET /api/admin/p2p': {json: {items: []}},
  'GET /api/admin/pending-counts': {json: {cabinet: 0, p2p_access: 0, p2p: 0}},
  'GET /api/admin/analytics/period': {json: {revenue_rub: 0, payments: 0, payers: 0, new_clients: 0, repeat: 0, registered: 0, days: [], plans: [], invalid_dates: 0,
    previous: {revenue_rub: 0, payments: 0, payers: 0, new_clients: 0, repeat: 0, registered: 0}}},
  'GET /api/admin/invites': {json: {items: [], bot_username: 'bot'}},
  'GET /api/admin/panel': {json: {url: 'https://old.example', token_set: true, api_key_set: false, cookie_set: false, local: false}},
  'GET /api/admin/backup': {json: {hours: 0, password_set: true, chat_id: '0', bot_set: false, last_at: ''}},
  'GET /api/admin/broadcast': {json: {running: false, finished: false}},
  'GET /api/admin/whitelist': {json: {users: [], ids: [], total: 0}},
  'GET /api/admin/blocklist': {json: {count: 0}},
  'GET /api/admin/payments': {json: {items: [], total: 0}},
  'GET /api/admin/access-mode': {json: {mode: 'invite', ref_access: false, referral_enabled: true}},
  'GET /api/admin/panel-log': {json: {available: true, items: []}},
  'GET /api/admin/audit': {json: {items: [], total: 0}},
  'GET /api/admin/torrent/reports': {json: {items: [], total: 0}},
  'GET /api/admin/torrent/counts': {json: {total: 0, last_30_days: 0}},
  'GET /api/admin/emojis': {json: {items: []}},
  'GET /api/admin/banners': {json: {items: []}},
  'GET /api/admin/menu-buttons': {json: {items: [], max: 12, top: false}},
  'GET /api/admin/welcome': {json: {text: 'Привет', entities: [], text_revision: 'r1', image_url: ''}},
  'GET /api/admin/tribute/links': {json: {items: []}},
  'GET /api/admin/pay-access': {json: {items: []}},
  'GET /api/admin/addsub': {json: {enabled: false, traffic_gb: 0, name: '', description: '', squads: []}},
  'GET /api/admin/wallet': {json: {held_kopecks: '0', holders: 0, topup: true, hide_forecast: false}},
  'GET /api/admin/database': {json: {kind: 'sqlite'}},
};

async function setup(page, {routes = {}, lang = 'ru'} = {}) {
  const calls = [];
  const dialogs = [];
  const answers = [];
  await page.route(/^https:\/\/(oauth\.)?telegram\.org\//, route => route.abort());
  await page.route('https://admin.test/**', async route => {
    const req = route.request();
    const url = new URL(req.url());
    if (url.pathname === '/admin/') return route.fulfill({contentType: 'text/html; charset=utf-8', body: pageHTML(lang)});
    if (url.pathname.startsWith('/admin/static/')) {
      const file = path.join(WEB, 'admin_static', path.basename(url.pathname));
      if (!fs.existsSync(file)) return route.fulfill({status: 404, body: ''});
      return route.fulfill({path: file, contentType: file.endsWith('.css') ? 'text/css' : file.endsWith('.woff2') ? 'font/woff2' : 'text/javascript'});
    }
    if (!url.pathname.startsWith('/api/admin/')) return route.fulfill({status: 404, body: ''});
    const method = req.method();
    let body;
    const raw = req.postData();
    if (raw && (req.headers()['content-type'] || '').includes('json')) {
      try { body = JSON.parse(raw); } catch (_) { body = raw; }
    }
    const call = {method, path: url.pathname, query: Object.fromEntries(url.searchParams), body, raw, headers: req.headers()};
    calls.push(call);
    const key = method + ' ' + url.pathname;
    let handler = routes[key] ?? DEFAULTS[key];
    if (handler === undefined) handler = method === 'GET' ? {json: {items: [], total: 0}} : {json: {}};
    const result = typeof handler === 'function' ? await handler(call) : handler;
    if (result.delay) await new Promise(r => setTimeout(r, result.delay));
    return route.fulfill({status: result.status || 200, contentType: 'application/json', body: JSON.stringify(result.json ?? {})});
  });
  // Диалоги: прежняя страница — встроенные диалоги браузера, новая — <dialog>.
  // Ответы берутся из очереди: true — подтвердить, false — отменить, строка — ввести.
  page.on('dialog', async d => {
    dialogs.push(d.message());
    const a = answers.length ? answers.shift() : true;
    if (d.type() === 'alert') return d.accept();
    if (d.type() === 'prompt') return a === false ? d.dismiss() : d.accept(typeof a === 'string' ? a : d.defaultValue());
    return a === false ? d.dismiss() : d.accept();
  });
  await page.exposeFunction('__nextAnswer', () => (answers.length ? answers.shift() : true));
  await page.exposeFunction('__dialogShown', message => { dialogs.push(message); });
  await page.addInitScript(() => {
    const answer = async dialog => {
      await window.__dialogShown(dialog.querySelector('.dlg-text')?.textContent || '');
      const a = await window.__nextAnswer();
      const choices = [...dialog.querySelectorAll('.choice')];
      const buttons = [...dialog.querySelectorAll('.dlg-actions button')];
      if (choices.length) {
        const choice = choices.find(c => c.textContent === a) || (a === false ? null : choices[0]);
        return (choice || buttons[0]).click();
      }
      const input = dialog.querySelector('input');
      if (input && typeof a === 'string') input.value = a;
      (a === false ? buttons[0] : buttons[buttons.length - 1]).click();
    };
    new MutationObserver(records => {
      for (const r of records) for (const n of r.addedNodes) if (n.matches?.('dialog.dlg')) setTimeout(() => answer(n), 0);
    }).observe(document, {childList: true, subtree: true});
  });
  const errors = [];
  page.on('pageerror', e => errors.push(String(e)));
  return {calls, dialogs, answers, errors,
    posts: p => calls.filter(c => c.method === 'POST' && c.path === p),
    gets: p => calls.filter(c => c.method === 'GET' && c.path === p)};
}

// Раздел по названию: в новой странице — пункт меню, в прежней — группа слева.
const OLD_GROUPS = {users: 'Пользователи', requests: 'Пользователи', access: 'Пользователи', invites: 'Пользователи', whitelist: 'Пользователи',
  plans: 'Продажи', p2p: 'Продажи', payments: 'Продажи', legal: 'Интерфейс', texts: 'Интерфейс', backup: 'Система', panel: 'Система'};
// Заголовки карточек прежней страницы.
const OLD_CARDS = {users: 'Пользователи бота', requests: 'Заявки на доступ', invites: 'Приглашения', plans: 'Тарифы', p2p: 'Ручные платежи на проверке',
  legal: 'Правовые документы', texts: 'Тексты бота', backup: 'Резервные копии', panel: 'Подключение к панели'};

async function open(page, id) {
  if (MODE === 'old') {
    await page.locator('#admin-sidebar button', {hasText: OLD_GROUPS[id]}).evaluate(b => b.click());
    if (id === 'requests') await page.locator('.admin-section-links button', {hasText: 'Заявки на доступ'}).first().evaluate(b => b.click());
    return page.locator('.card').filter({has: page.locator('h2', {hasText: OLD_CARDS[id]})}).first();
  }
  // Кнопка меню видна только после входа: без ожидания на телефоне клик
  // по ссылке шёл в закрытое меню.
  await page.locator('#app').waitFor({state: 'visible'});
  if (await page.locator('#burger').isVisible()) await page.locator('#burger').click();
  await page.locator(`#nav a[href="#${id}"]`).click();
  return page.locator(`section.pane[data-section="${id}"]`);
}

async function start(page, opts) {
  const api = await setup(page, opts);
  await page.goto('/admin/');
  return api;
}

module.exports = {MODE, setup, start, open, expect, PLAN};
