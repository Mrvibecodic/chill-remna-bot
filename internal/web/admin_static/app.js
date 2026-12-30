'use strict';
// Оболочка кабинета: вход, меню разделов, переходы, тема, мобильная навигация.
// Подключается последним, после файлов разделов.

const ADMIN_GROUPS = [['overview', ''], ['users', 'Пользователи'], ['sales', 'Продажи'], ['marketing', 'Маркетинг'], ['appearance', 'Интерфейс'], ['system', 'Система']];
const BOTTOM_NAV = [['overview', 'Обзор'], ['users', 'Люди'], ['requests', 'Заявки'], ['payments', 'Платежи']];
let adminCurrentSection = '';
const sectionPanes = new Map();
const navLinks = new Map();
const badges = new Map();

function setBadge(id, count) {
  badges.set(id, count);
  for (const link of navLinks.get(id) || []) {
    let badge = link.querySelector('.cnt');
    if (!count) {
      badge?.remove();
      continue;
    }
    if (!badge) {
      badge = h('span', {class: 'cnt'});
      link.append(badge);
    }
    badge.textContent = count > 99 ? '99+' : String(count);
  }
}
on('pending', counts => {
  setBadge('requests', counts.cabinet + counts.p2p_access);
  setBadge('p2p', counts.p2p);
});

// Заявки приходят, пока кабинет открыт: счётчики обновляются сами, пока
// вкладка на виду.
const PENDING_POLL = 30000;
let pendingPolling = false;
async function pollPending() {
  if (pendingPolling || adminSession !== 'open' || document.hidden) return;
  pendingPolling = true;
  try {
    setPending(await request('/api/admin/pending-counts', undefined, {background: true}));
  } catch (_) { /* следующий опрос через полминуты */ } finally {
    pendingPolling = false;
  }
}
setInterval(pollPending, PENDING_POLL);
document.addEventListener('visibilitychange', pollPending);

// Название сервиса из оформления клиентских страниц: шапка меню, страница
// входа и заголовок вкладки. Пустое название — без подписи.
let adminBrand = '';
function applyBrand(name) {
  adminBrand = String(name || '').trim();
  for (const brand of document.querySelectorAll('.brand')) {
    brand.hidden = !adminBrand;
    brand.querySelector('.brand-name').textContent = adminBrand;
    // Буква логотипа — первая буква или цифра: название может начинаться
    // с флага или эмодзи из нескольких символов.
    brand.querySelector('.logo').textContent = (adminBrand.match(/[\p{L}\p{N}]/u)?.[0] || '•').toUpperCase();
  }
  updateDocumentTitle();
}
function updateDocumentTitle() {
  const s = adminSectionByID.get(adminCurrentSection);
  const tail = adminBrand || t('Административный кабинет');
  document.title = s && !el('app').hidden ? t(s.title) + ' · ' + tail : tail;
}
on('brand', applyBrand);

function closeDrawer() {
  document.body.classList.remove('drawer-open');
  el('burger').setAttribute('aria-expanded', 'false');
}
// Адрес в строке браузера: каждый раздел и карточка пользователя — запись
// истории, поэтому «Назад» ведёт к прошлому экрану, а не из кабинета.
let shownAddress = null;
function setAddress(hash, state = null, replace = false) {
  if (location.hash !== hash) {
    if (replace) history.replaceState(history.state, '', hash);
    else history.pushState(state, '', hash);
  }
  shownAddress = {hash, state: history.state};
}
// Уход с адреса карточки: если её открыли из кабинета — шаг назад, а если по
// ссылке — адрес списка.
let leaving = false;
function leaveAddress(fallback) {
  if (history.state?.card) {
    leaving = true;
    history.back();
  } else setAddress(fallback, null, true);
}
function currentAddress() {
  const [id, param = ''] = location.hash.slice(1).split('/');
  return {id, param};
}

function showSection(id, focus = false) {
  const s = adminSectionByID.get(id);
  const reopen = adminCurrentSection === s.id;
  adminCurrentSection = s.id;
  for (const [key, pane] of sectionPanes) pane.hidden = key !== s.id;
  for (const [key, links] of navLinks) for (const link of links) {
    if (key === s.id) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  const more = el('bottom-more');
  if (more) more.classList.toggle('on', !BOTTOM_NAV.some(([key]) => key === s.id));
  const title = el('section-title');
  title.textContent = t(s.title);
  updateDocumentTitle();
  closeDrawer();
  if (!reopen) window.scrollTo({top: 0});
  if (focus) title.focus({preventScroll: true});
  loadSection(s, s.reloadOnOpen && s.loaded);
}
// Переход в раздел. param — часть адреса после «/»: отбор или карточка
// в «Пользователях».
function openSection(id, focus = true, param = '') {
  const s = adminSectionByID.get(id) || adminSectionByID.get('overview');
  setAddress('#' + s.id + (param ? '/' + param : ''));
  s.route?.(param);
  showSection(s.id, focus);
}
window.addEventListener('hashchange', () => {
  const back = leaving;
  leaving = false;
  const {id, param} = currentAddress();
  if (!adminSession || !adminSectionByID.has(id)) return;
  // «Назад» при открытом окне или меню закрывает их, а не раздел под ними.
  const dialogs = document.querySelectorAll('dialog[open]');
  const drawer = document.body.classList.contains('drawer-open');
  if (!back && shownAddress && (dialogs.length || drawer)) {
    setAddress(shownAddress.hash, shownAddress.state);
    if (dialogs.length) dialogs[dialogs.length - 1].dispatchEvent(new Event('cancel', {cancelable: true}));
    else closeDrawer();
    return;
  }
  openSection(id, false, param);
});

const SECTION_ORDER = ['overview', 'users', 'requests', 'access', 'invites', 'whitelist', 'blocklist',
  'payments', 'p2p', 'analytics', 'plans', 'trial', 'grace', 'addsub', 'gateways', 'pay-access', 'wallet', 'tax',
  'promos', 'broadcast', 'referral', 'reminders',
  'web-style', 'texts', 'welcome', 'menu-buttons', 'banners', 'emoji', 'contacts', 'devices', 'geocheck', 'legal', 'preview',
  'panel', 'webhook', 'panel-log', 'audit', 'updates', 'backup', 'database', 'mail', 'client-apps', 'rsimport', 'torrent'];
function sectionRank(s) {
  const i = SECTION_ORDER.indexOf(s.id);
  return i < 0 ? SECTION_ORDER.length : i;
}
// Поиск по меню: по названию раздела и подписям его карточек, полей и
// переключателей — «логотип» находит «Оформление».
function buildNavSearch(nav) {
  const words = new Map();
  for (const s of adminSections) {
    const labels = s.cards.flatMap(part => [...part.querySelectorAll('h2, h3, .field-label, .check > span, summary')]);
    words.set(s.id, [t(s.title), ...labels.map(label => label.textContent)].join(' ').toLowerCase());
  }
  const input = h('input', {type: 'search', placeholder: t('Найти раздел'), 'aria-label': t('Найти раздел'), autocomplete: 'off'});
  const nothing = muted(t('Ничего не найдено.'));
  nothing.hidden = true;
  const find = () => {
    const query = input.value.trim().toLowerCase();
    let found = 0;
    for (const item of nav.children) {
      if (item.classList.contains('grp')) {
        item.hidden = query !== '';
        continue;
      }
      const match = words.get(item.dataset.section).includes(query);
      item.hidden = !match;
      if (match) found++;
    }
    nothing.hidden = found > 0;
  };
  const clear = () => {
    input.value = '';
    find();
  };
  input.oninput = find;
  input.onkeydown = event => {
    if (event.key === 'Enter') nav.querySelector('a:not([hidden])')?.click();
    else if (event.key === 'Escape' && input.value) {
      event.stopPropagation();
      clear();
    }
  };
  nav.addEventListener('click', clear);
  nav.before(h('label', {class: 'search nav-search'}, icon('search'), input));
  nav.after(nothing);
}

function buildNavigation() {
  const nav = el('nav');
  for (const [group, label] of ADMIN_GROUPS) {
    const items = adminSections.filter(s => s.group === group).sort((a, b) => sectionRank(a) - sectionRank(b));
    if (!items.length) continue;
    if (label) nav.append(h('div', {class: 'grp', text: t(label)}));
    for (const s of items) {
      const link = h('a', {class: 'nav', href: '#' + s.id, dataset: {section: s.id}}, icon(s.icon), h('span', {text: t(s.title)}));
      link.onclick = event => {
        event.preventDefault();
        openSection(s.id);
      };
      navLinks.set(s.id, [link]);
      nav.append(link);
    }
  }
  buildNavSearch(nav);
  const bottom = el('bottom');
  for (const [id, label] of BOTTOM_NAV) {
    const s = adminSectionByID.get(id);
    if (!s) continue;
    const link = h('a', {href: '#' + id}, icon(s.icon), h('span', {text: t(label)}));
    link.onclick = event => {
      event.preventDefault();
      openSection(id);
    };
    navLinks.get(id).push(link);
    bottom.append(link);
  }
  const more = h('button', {type: 'button', id: 'bottom-more', 'aria-controls': 'side'}, icon('menu'), h('span', {text: t('Ещё')}));
  more.onclick = () => {
    document.body.classList.add('drawer-open');
    el('burger').setAttribute('aria-expanded', 'true');
  };
  bottom.append(more);
  const content = el('content');
  for (const s of adminSections) {
    const pane = h('section', {class: 'pane', 'aria-label': t(s.title), hidden: true, dataset: {section: s.id}}, ...s.cards);
    sectionPanes.set(s.id, pane);
    content.append(pane);
  }
}

// Тема: системная, светлая или тёмная; выбор хранится в браузере.
const THEMES = ['auto', 'light', 'dark'];
function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  const label = {auto: t('Тема: как в системе'), light: t('Тема: светлая'), dark: t('Тема: тёмная')}[theme];
  const b = el('theme');
  if (b) {
    b.title = label;
    b.setAttribute('aria-label', label);
    b.replaceChildren(icon(theme === 'dark' ? 'moon' : theme === 'light' ? 'sun' : 'eye'));
  }
}
function storedTheme() {
  try {
    const v = localStorage.getItem('admin-theme');
    return THEMES.includes(v) ? v : 'auto';
  } catch (_) {
    return 'auto';
  }
}
applyTheme(storedTheme());

// Вход выполнен: первый — собирает кабинет; повторный, когда сеанс кончился, —
// убирает окно входа, а открытый раздел и набранное в нём остаются.
async function enter() {
  const session = await request('/api/admin/session');
  adminCSRF = session.csrf_token;
  adminSession = 'open';
  el('session-info').textContent = t('Сессия до ') + dateTime(session.expires_at);
  if (relogin) {
    closeRelogin();
    return;
  }
  el('login').hidden = true;
  el('app').hidden = false;
  if (!sectionPanes.size) buildNavigation();
  request('/api/admin/config').then(config => applyBrand(config.name)).catch(() => {});
  const {id, param} = currentAddress();
  const known = adminSectionByID.has(id);
  if (!known) setAddress('#overview', null, true);
  openSection(known ? id : 'overview', false, known ? param : '');
  pollPending();
}

// Сеанс кончился посреди работы: вход открывается окном поверх всего, даже
// других окон. read — не прочитался раздел: после входа он перечитывается.
let relogin = null;
on('session-lost', ({read}) => {
  if (relogin) {
    relogin.read ||= read;
    return;
  }
  adminSession = 'lost';
  const dialog = h('dialog', {class: 'relogin', 'aria-label': t('Вход')});
  dialog.addEventListener('cancel', event => event.preventDefault());
  relogin = {dialog, read, home: document.createComment('login')};
  loginBox.replaceWith(relogin.home);
  dialog.append(loginBox);
  document.body.append(dialog);
  showLogin(t('Сеанс закончился. Войдите снова — всё, что вы набрали, останется на месте.'));
  dialog.showModal();
  el('username').focus();
});
function closeRelogin() {
  const {dialog, read, home} = relogin;
  relogin = null;
  loginBox.hidden = true;
  home.replaceWith(loginBox);
  dialog.close();
  dialog.remove();
  toast(read ? t('Вы снова вошли.') : t('Вы снова вошли. Повторите последнее действие.'));
  const s = adminSectionByID.get(adminCurrentSection);
  if (read && s) loadSection(s, true);
  pollPending();
}

const loginBox = el('login');
// Окно входа. Способы входа меняются в боте, поэтому страница спрашивает о них
// при каждом показе, а не один раз.
async function showLogin(message = '') {
  loginBox.hidden = false;
  el('login-note').textContent = message;
  el('error').textContent = '';
  let config;
  try {
    config = await request('/api/admin/config');
  } catch (_) {
    // Пустое окно не дало бы повторить вход, когда связь вернётся.
    showPasswordLogin(true);
    el('error').textContent = t('Кабинет недоступен.');
    return;
  }
  applyBrand(config.name);
  const password = config.password !== false;
  showPasswordLogin(password);
  el('telegram').replaceChildren();
  if (config.telegram && config.client_id) telegramButton(config.client_id, password);
  else if (config.telegram && config.bot_username && password) telegramWidget(config.bot_username);
  else if (!password) telegramUnavailable();
}

function showPasswordLogin(on) {
  el('password-fields').hidden = !on;
  el('signin').hidden = !on;
  if (on && relogin) el('username').focus();
}

// Без пароля Telegram — единственный вход: пустая страница ничего бы не объяснила.
function telegramUnavailable() {
  el('error').textContent = t('Вход через Telegram недоступен. Вход по паролю можно включить в боте.');
}

// Новый способ входа. Единственная кнопка на странице — основная, рядом
// с паролем — вторая.
async function telegramButton(clientID, password) {
  const script = document.createElement('script');
  script.src = 'https://oauth.telegram.org/js/telegram-login.js';
  const loaded = new Promise(done => { script.onload = () => done(true); script.onerror = () => done(false); });
  el('telegram').append(script);
  const ok = await loaded;
  // Окно входа показали заново, пока скрипт грузился: кнопку ставит новый показ.
  if (!script.isConnected) return;
  const login = window.Telegram?.Login;
  if (!ok || typeof login?.auth !== 'function' || !crypto.subtle) {
    if (!password) telegramUnavailable();
    return;
  }
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  const verifier = btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
  if (!script.isConnected) return;
  const nonce = Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, '0')).join('');
  const options = {client_id: clientID, scope: ['profile', 'write'], lang: document.documentElement.lang, nonce};
  el('telegram').append(button(t('Войти через Telegram'), () => login.auth(options, result => {
    if (result?.id_token) window.adminTelegram({id_token: result.id_token, verifier});
  }), password ? 'btn sec wide' : 'btn wide'));
}

function telegramWidget(username) {
  const script = document.createElement('script');
  script.async = true;
  script.src = 'https://telegram.org/js/telegram-widget.js?22';
  script.setAttribute('data-telegram-login', username);
  script.setAttribute('data-size', 'large');
  script.setAttribute('data-onauth', 'adminTelegram(user)');
  script.setAttribute('data-request-access', 'write');
  el('telegram').append(script);
}
window.adminTelegram = async function(user) {
  try {
    adminCSRF = (await request('/api/admin/auth/csrf')).csrf_token;
    await request('/api/admin/auth/telegram', user);
    await enter();
  } catch (e) {
    el('error').textContent = t('Не удалось войти через Telegram.');
  }
};

document.addEventListener('DOMContentLoaded', async () => {
  translateStatic(document);
  applyTheme(storedTheme());
  el('login-form').onsubmit = async event => {
    event.preventDefault();
    el('error').textContent = '';
    const submit = el('signin');
    submit.disabled = true;
    try {
      adminCSRF = (await request('/api/admin/auth/csrf')).csrf_token;
      await request('/api/admin/auth/password', {login: el('username').value, password: el('password').value});
      el('password').value = '';
      await enter();
    } catch (e) {
      el('error').textContent = t('Не удалось войти.');
    } finally {
      submit.disabled = false;
    }
  };
  el('logout').onclick = async () => {
    try {
      await request('/api/admin/logout', {});
    } finally {
      location.reload();
    }
  };
  el('theme').onclick = () => {
    const next = THEMES[(THEMES.indexOf(document.documentElement.dataset.theme) + 1) % THEMES.length];
    try { localStorage.setItem('admin-theme', next); } catch (_) {}
    applyTheme(next);
  };
  el('burger').onclick = () => {
    const open = !document.body.classList.contains('drawer-open');
    document.body.classList.toggle('drawer-open', open);
    el('burger').setAttribute('aria-expanded', String(open));
  };
  el('scrim').onclick = closeDrawer;
  document.addEventListener('keydown', event => { if (event.key === 'Escape') closeDrawer(); });
  // Смена языка открывает тот же раздел: адрес берётся в момент нажатия.
  for (const link of document.querySelectorAll('.lang a')) {
    const base = link.getAttribute('href');
    link.addEventListener('click', () => { link.href = base + location.hash; });
  }
  try {
    await enter();
  } catch (e) {
    await showLogin();
  }
});
