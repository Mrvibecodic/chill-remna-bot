'use strict';
// Пользователи: список с поиском, поиск в панели, карточка пользователя.
// Части карточки объявлены в s_usercard.js через userCardPart().

const usersQuery = h('input', {type: 'search', placeholder: t('Имя, @username или ID'), 'aria-label': t('Поиск пользователя'), autocomplete: 'off'});
const usersList = h('div', {class: 'ulist', 'aria-live': 'polite'});
const usersPages = pager(() => reloadUsers());
const usersListCard = h('section', {class: 'card users-list'},
  h('form', {class: 'toolbar', onsubmit: event => { event.preventDefault(); usersPages.page = 0; reloadUsers(); }},
    h('label', {class: 'search'}, icon('search'), usersQuery),
    h('button', {class: 'btn', type: 'submit', text: t('Найти')})),
  usersList,
  usersPages.el);
const userDetail = h('section', {class: 'card user-detail', hidden: true});
const usersSplit = h('div', {class: 'users-split'}, usersListCard, userDetail);

let usersSelected = '';
const usersSeq = sequence();

function subscriptionPill(expires, blocked) {
  if (blocked) return h('span', {class: 'pill bad', text: t('Заблокирован')});
  if (!expires) return h('span', {class: 'pill mut', text: t('Нет подписки')});
  const date = new Date(expires);
  if (Number.isNaN(date.getTime())) return h('span', {class: 'pill mut', text: expires});
  const left = date.getTime() - Date.now();
  if (left <= 0) return h('span', {class: 'pill mut', text: t('Истекла')});
  if (left < 3 * 86400000) return h('span', {class: 'pill warn', text: t('Истекает')});
  return h('span', {class: 'pill good', text: t('Активна')});
}
function shortDate(value) {
  const date = new Date(value);
  if (!value || Number.isNaN(date.getTime())) return value || '—';
  return date.toLocaleDateString(document.documentElement.lang === 'en' ? 'en-GB' : 'ru-RU');
}
function avatar(name) {
  const letters = String(name || '?').trim().split(/\s+/).map(part => part[0]).join('').slice(0, 2).toUpperCase();
  return h('span', {class: 'ava', 'aria-hidden': 'true', text: letters || '?'});
}

async function loadUsers() {
  const current = usersSeq(), query = usersQuery.value, page = usersPages.page;
  let r;
  try {
    r = await request('/api/admin/users?query=' + encodeURIComponent(query) + '&page=' + page);
  } catch (error) {
    if (current()) throw error;
    return;
  }
  if (!current()) return;
  usersList.replaceChildren();
  for (const u of r.items) usersList.append(userRow(u));
  if (!r.items.length) usersList.append(muted(t('Пользователи не найдены')));
  usersPages.show(page, r.total);
  if (query.trim() && r.total === 0 && page === 0) await searchPanelUser(current, query.trim());
}
function reloadUsers() {
  return loadUsers().catch(() => { usersList.textContent = t('Ошибка загрузки.'); });
}

function userRow(u) {
  const name = u.name || u.username || u.id;
  const row = h('button', {type: 'button', class: 'urow' + (u.id === usersSelected ? ' sel' : ''), dataset: {id: u.id, blocked: String(u.blocked)}},
    avatar(name),
    h('span', {class: 'urow-main'}, h('b', {text: name}), h('span', {text: (u.username ? '@' + u.username + ' · ' : '') + u.id})),
    h('span', {class: 'urow-side'}, subscriptionPill(u.subscription_expires, u.blocked),
      u.subscription_expires && !u.blocked ? h('span', {text: t('до ') + shortDate(u.subscription_expires)}) : null));
  row.onclick = () => openUser(u.id, row).catch(() => uiAlert(t('Не удалось открыть карточку.')));
  return row;
}

async function searchPanelUser(current, query) {
  const status = muted(t('Поиск в панели…'));
  usersList.append(status);
  try {
    const p = await request('/api/admin/panel-user-search?query=' + encodeURIComponent(query));
    if (!current()) return;
    if (!p.found) {
      status.textContent = t('В панели совпадений тоже нет.');
      return;
    }
    const labels = {addon: t('дополнительная подписка'), unlinked: t('аккаунт без Telegram ID'), existing: t('есть в боте'), new: t('ещё не заходил в бот')};
    status.textContent = t('Панель: ') + p.username + ' · ' + (labels[p.kind] || p.kind) +
      (p.user_id ? t(' · Telegram ID ') + p.user_id : '') + (p.access_closed ? t(' · доступ в бот ограничен') : '');
    if (p.kind === 'existing' && p.in_bot) {
      usersList.append(button(t('Открыть карточку'), () => openUser(p.user_id).catch(() => uiAlert(t('Не удалось открыть карточку.'))), 'btn sec'));
    }
  } catch (e) {
    if (current()) status.textContent = t('Не удалось выполнить поиск в панели.');
  }
}

// Карточка пользователя. Части карточки раскладываются по вкладкам.
const USER_TABS = [['sub', 'Подписка'], ['access', 'Доступ'], ['panel', 'Панель'], ['payments', 'Платежи']];
const userCardParts = [];
// tab: одна из USER_TABS; render(id, container, data, detail) добавляет блок.
function userCardPart(tab, order, render) {
  userCardParts.push({tab, order, render});
}
let activeUserCard = null;
let userCardOpener = null;
let userCardTab = 'sub';

function closeUserCard(detail, restoreFocus) {
  if (detail !== activeUserCard) return;
  activeUserCard = null;
  usersSelected = '';
  userDetail.hidden = true;
  userDetail.replaceChildren();
  usersSplit.classList.remove('user-open');
  for (const row of usersList.querySelectorAll('.urow.sel')) row.classList.remove('sel');
  if (restoreFocus && userCardOpener?.isConnected) userCardOpener.focus();
}
async function refreshUserCard(id, detail) {
  if (detail === activeUserCard) return openUser(id, userCardOpener);
}
async function openUser(id, opener = document.activeElement) {
  const detail = document.createElement('div');
  const keepScroll = activeUserCard && usersSelected === String(id);
  activeUserCard = detail;
  userCardOpener = opener;
  usersSelected = String(id);
  for (const row of usersList.querySelectorAll('.urow')) row.classList.toggle('sel', row.dataset.id === usersSelected);
  if (!keepScroll) {
    const loading = text('p', t('Загрузка карточки…'));
    loading.setAttribute('role', 'status');
    userDetail.replaceChildren(loading);
  }
  userDetail.hidden = false;
  usersSplit.classList.add('user-open');
  if (adminCurrentSection !== 'users') openSection('users', false);
  if (!keepScroll && window.matchMedia('(max-width: 900px)').matches) window.scrollTo({top: 0});
  try {
    const data = await request('/api/admin/users/' + encodeURIComponent(id));
    if (detail !== activeUserCard) return;
    renderUserCard(id, detail, data);
    userDetail.replaceChildren(detail);
    if (document.activeElement === opener || document.activeElement === document.body) {
      detail.querySelector('h2')?.focus({preventScroll: true});
    }
  } catch (error) {
    if (detail === activeUserCard) {
      closeUserCard(detail, true);
      throw error;
    }
  }
}
function renderUserCard(id, detail, data) {
  const name = data.user.name || data.user.username || data.user.id;
  const heading = text('h2', name);
  heading.tabIndex = -1;
  const close = closeButton(() => closeUserCard(detail, true));
  const state = data.user.blocked ? h('span', {class: 'pill bad', text: t('Заблокирован')})
    : data.subscription_state === 'present' ? h('span', {class: 'pill good', text: data.subscription_status || t('Активна')})
      : h('span', {class: 'pill mut', text: data.subscription_state === 'unavailable' ? t('панель недоступна') : t('Нет подписки')});
  detail.append(h('div', {class: 'dh'}, close, avatar(name),
    h('div', {class: 'dh-main'}, heading, h('span', {class: 'mono', text: (data.user.username ? '@' + data.user.username + ' · ' : '') + data.user.id})),
    state));
  const tabs = h('div', {class: 'tabs', role: 'tablist'});
  const panes = new Map();
  for (const [key, label] of USER_TABS) {
    const pane = h('div', {class: 'tab-pane', role: 'tabpanel', hidden: key !== userCardTab});
    const tab = h('button', {type: 'button', role: 'tab', class: 'tab', text: t(label), 'aria-selected': String(key === userCardTab)});
    tab.onclick = () => {
      userCardTab = key;
      for (const [k, p] of panes) {
        p.pane.hidden = k !== key;
        p.tab.setAttribute('aria-selected', String(k === key));
      }
    };
    panes.set(key, {pane, tab});
    tabs.append(tab);
  }
  detail.append(tabs, ...[...panes.values()].map(p => p.pane));
  for (const part of [...userCardParts].sort((a, b) => a.order - b.order)) {
    const pane = panes.get(part.tab)?.pane;
    if (pane) part.render(id, pane, data, detail);
  }
}

section({id: 'users', group: 'users', title: 'Пользователи', icon: 'users', cards: [usersSplit], load: reloadUsers});

