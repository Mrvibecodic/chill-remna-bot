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
const requestCounts = {cabinet: 0, p2p: 0};
on('access-requests-count', ({kind, total}) => {
  requestCounts[kind] = total;
  setBadge('requests', requestCounts.cabinet + requestCounts.p2p);
});
on('p2p-count', count => setBadge('p2p', count));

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
function openSection(id, focus = true) {
  const s = adminSectionByID.get(id) || adminSectionByID.get('overview');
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
  if (location.hash !== '#' + s.id) history.replaceState(null, '', '#' + s.id);
  closeDrawer();
  if (!reopen) window.scrollTo({top: 0});
  if (focus) title.focus({preventScroll: true});
  if (s.reloadOnOpen && s.loaded) loadSection(s, true);
  else loadSection(s);
}
window.addEventListener('hashchange', () => {
  const id = location.hash.slice(1);
  if (id && id !== adminCurrentSection && adminSectionByID.has(id)) openSection(id, false);
});

const SECTION_ORDER = ['overview', 'users', 'requests', 'access', 'invites', 'whitelist',
  'payments', 'p2p', 'analytics', 'plans', 'trial', 'grace', 'addsub', 'gateways', 'pay-access', 'wallet', 'tax',
  'promos', 'broadcast', 'referral', 'reminders',
  'web-style', 'texts', 'welcome', 'menu-buttons', 'banners', 'emoji', 'contacts', 'devices', 'legal', 'preview',
  'panel', 'webhook', 'panel-log', 'audit', 'updates', 'backup', 'database', 'mail', 'client-apps', 'rsimport', 'torrent'];
function sectionRank(s) {
  const i = SECTION_ORDER.indexOf(s.id);
  return i < 0 ? SECTION_ORDER.length : i;
}
function buildNavigation() {
  const nav = el('nav');
  for (const [group, label] of ADMIN_GROUPS) {
    const items = adminSections.filter(s => s.group === group).sort((a, b) => sectionRank(a) - sectionRank(b));
    if (!items.length) continue;
    if (label) nav.append(h('div', {class: 'grp', text: t(label)}));
    for (const s of items) {
      const link = h('a', {class: 'nav', href: '#' + s.id}, icon(s.icon), h('span', {text: t(s.title)}));
      link.onclick = event => {
        event.preventDefault();
        openSection(s.id);
      };
      navLinks.set(s.id, [link]);
      nav.append(link);
    }
  }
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
    const pane = h('section', {class: s.narrow ? 'pane narrow' : 'pane', 'aria-label': t(s.title), hidden: true, dataset: {section: s.id}}, ...s.cards);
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

async function enter() {
  el('login').hidden = true;
  el('app').hidden = false;
  if (!sectionPanes.size) buildNavigation();
  request('/api/admin/config').then(config => applyBrand(config.name)).catch(() => {});
  const id = location.hash.slice(1);
  openSection(adminSectionByID.has(id) ? id : 'overview', false);
  request('/api/admin/session').then(session => {
    const expiry = new Date(session.expires_at);
    el('session-info').textContent = Number.isNaN(expiry.valueOf()) ? '' : t('Сессия до ') + expiry.toLocaleString(document.documentElement.lang);
  }).catch(() => {});
}

async function setupTelegram(config) {
  if (!config.telegram) return;
  const root = el('telegram');
  if (config.client_id) {
    if (!crypto.subtle) return;
    const bytes = crypto.getRandomValues(new Uint8Array(32));
    const verifier = btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
    const nonce = Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, '0')).join('');
    const script = document.createElement('script');
    script.src = 'https://oauth.telegram.org/js/telegram-login.js';
    script.onload = () => {
      const login = window.Telegram?.Login;
      if (!login || typeof login.auth !== 'function') return;
      const b = button(t('Войти через Telegram'), () => login.auth({client_id: config.client_id, scope: ['profile', 'write'], lang: document.documentElement.lang, nonce}, result => {
        if (result?.id_token) window.adminTelegram({id_token: result.id_token, verifier});
      }), 'btn sec wide');
      root.append(b);
    };
    root.append(script);
  } else if (config.bot_username) {
    const script = document.createElement('script');
    script.async = true;
    script.src = 'https://telegram.org/js/telegram-widget.js?22';
    script.setAttribute('data-telegram-login', config.bot_username);
    script.setAttribute('data-size', 'large');
    script.setAttribute('data-onauth', 'adminTelegram(user)');
    script.setAttribute('data-request-access', 'write');
    root.append(script);
  }
}
window.adminTelegram = async function(user) {
  try {
    adminCSRF = (await request('/api/admin/auth/csrf')).csrf_token;
    await request('/api/admin/auth/telegram', user);
    adminCSRF = (await request('/api/admin/session')).csrf_token;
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
      adminCSRF = (await request('/api/admin/session')).csrf_token;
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
  for (const link of document.querySelectorAll('.lang a')) link.href = link.getAttribute('href') + location.hash;
  try {
    adminCSRF = (await request('/api/admin/session')).csrf_token;
    await enter();
  } catch (e) {
    el('login').hidden = false;
    try {
      adminCSRF = (await request('/api/admin/auth/csrf')).csrf_token;
      const config = await request('/api/admin/config');
      applyBrand(config.name);
      await setupTelegram(config);
    } catch (_) {
      el('error').textContent = t('Кабинет недоступен.');
    }
  }
});
