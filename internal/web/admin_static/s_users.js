'use strict';
// Пользователи: список с поиском, поиск в панели, карточка пользователя.
// Части карточки объявлены в s_usercard.js через userCardPart().

const usersQuery = h('input', {type: 'search', placeholder: t('Имя, @username, почта или ID'), 'aria-label': t('Поиск пользователя'), autocomplete: 'off'});
// Отборы — те же группы, что на «Обзоре»: числа оттуда ведут сюда.
const USER_FILTERS = [['', 'Все'], ['active', 'С подпиской'], ['trial', 'Пробный период'], ['expiring', 'Истекает за 3 дня'], ['expired', 'Истекла'],
  ['none', 'Без подписки'], ['grace', 'В грейсе'], ['blocked', 'Заблокированы'], ['pending', 'Ждут доступа']];
const usersFilter = h('select', {'aria-label': t('Состояние подписки')}, ...USER_FILTERS.map(([value, label]) => option(value, t(label))));
// Тариф (действующая подписка на нём) и порядок списка.
const usersPlan = h('select', {'aria-label': t('Тариф')}, option('', t('Любой тариф')));
const usersSort = h('select', {'aria-label': t('Порядок')}, option('', t('По умолчанию')), option('new', t('Сначала новые')),
  option('expires', t('Сначала кто раньше кончается')), option('balance', t('Сначала с балансом')));
const usersExport = button(t('Скачать CSV'), null, 'btn sec');
const usersExportStatus = statusLine();
const usersList = h('div', {class: 'ulist', 'aria-live': 'polite'});
const usersPages = pager(() => reloadUsers());
const usersListCard = h('section', {class: 'card users-list'},
  h('form', {class: 'toolbar', onsubmit: event => { event.preventDefault(); usersPages.page = 0; reloadUsers(); }},
    h('label', {class: 'search'}, icon('search'), usersQuery),
    h('button', {class: 'btn', type: 'submit', text: t('Найти')}), usersFilter),
  h('div', {class: 'toolbar users-more'}, usersPlan, usersSort, usersExport),
  usersExportStatus,
  usersList,
  usersPages.el);
// Отбор и порядок — частью запроса списка и выгрузки.
const usersSelection = () => 'query=' + encodeURIComponent(usersQuery.value) + (usersFilter.value ? '&filter=' + usersFilter.value : '') +
  (usersPlan.value ? '&plan=' + encodeURIComponent(usersPlan.value) : '') + (usersSort.value ? '&sort=' + usersSort.value : '');
for (const select of [usersPlan, usersSort]) {
  select.onchange = () => {
    usersPages.page = 0;
    reloadUsers();
  };
}
usersExport.onclick = async () => {
  usersExport.disabled = true;
  usersExportStatus.textContent = t('Подготовка файла…');
  try {
    const response = await downloadPost('/api/admin/users/export?' + usersSelection(), 'users.csv');
    const rows = Number(response.headers.get('X-Log-Rows')), total = Number(response.headers.get('X-Log-Total'));
    usersExportStatus.textContent = rows < total ? t('В файл выгружено ') + rows + t(' записей из ') + total + '.' : t('Выгружено пользователей: ') + rows + '.';
  } catch (_) {
    usersExportStatus.textContent = t('Не удалось выгрузить список.');
  } finally {
    usersExport.disabled = false;
  }
};
// Тарифы для отбора: список подгружается вместе с разделом.
async function loadUserPlans() {
  try {
    const data = await request('/api/admin/plans');
    const keep = usersPlan.value;
    usersPlan.replaceChildren(option('', t('Любой тариф')), ...(data.items || []).map(p => option(p.Code, p.Name || p.Code)));
    usersPlan.value = keep;
  } catch (_) { /* без тарифов отбор просто пуст */ }
}
const userDetail = h('section', {class: 'card user-detail', hidden: true});
const usersSplit = h('div', {class: 'users-split'}, usersListCard, userDetail);

let usersSelected = '';
const usersSeq = sequence();

// Метка подписки в списке — по срокам, сохранённым ботом.
function subscriptionPill(u) {
  const pill = (tone, label) => h('span', {class: 'pill ' + tone, text: label});
  if (u.blocked) return pill('bad', t('Заблокирован'));
  if (u.grace_until) return pill('warn', t('Грейс'));
  if (!u.subscription_expires) return pill('mut', t('Нет подписки'));
  const date = new Date(u.subscription_expires);
  if (Number.isNaN(date.getTime())) return pill('mut', u.subscription_expires);
  const left = date.getTime() - Date.now();
  if (left <= 0) return pill('mut', t('Истекла'));
  if (left < 3 * 86400000) return pill('warn', t('Истекает'));
  return pill('good', u.trial ? t('Триал') : t('Активна'));
}
function subscriptionUntil(u) {
  const until = u.grace_until || u.subscription_expires;
  if (!until || u.blocked) return null;
  return h('span', {text: isEternal(until) ? t('бессрочно') : t('до ') + dateOnly(until)});
}
// Состояние учётки в панели словами.
function panelStatus(status) {
  return {ACTIVE: ['good', t('Активна')], LIMITED: ['warn', t('Трафик кончился')], EXPIRED: ['mut', t('Истекла')], DISABLED: ['bad', t('Отключена')]}[status] || ['good', status || t('Активна')];
}
function avatar(name) {
  const letters = String(name || '?').trim().split(/\s+/).map(part => part[0]).join('').slice(0, 2).toUpperCase();
  return h('span', {class: 'ava', 'aria-hidden': 'true', text: letters || '?'});
}

async function loadUsers() {
  const current = usersSeq(), query = usersQuery.value, filter = usersFilter.value, page = usersPages.page;
  let r;
  try {
    r = await request('/api/admin/users?' + usersSelection() + '&page=' + page);
  } catch (error) {
    if (current()) throw error;
    return;
  }
  if (!current()) return;
  usersList.replaceChildren();
  for (const u of r.items) usersList.append(userRow(u));
  if (!r.items.length) usersList.append(muted(t('Пользователи не найдены')));
  usersPages.show(page, r.total);
  if (query.trim() && !filter && !usersPlan.value && r.total === 0 && page === 0) await searchPanelUser(current, query.trim());
}
function reloadUsers() {
  return loadUsers().catch(() => { usersList.textContent = t('Ошибка загрузки.'); });
}

function userRow(u) {
  const row = h('button', {type: 'button', class: 'urow' + (u.id === usersSelected ? ' sel' : ''), dataset: {id: u.id, blocked: String(u.blocked)}},
    avatar(personName(u)),
    h('span', {class: 'urow-main'}, h('b', {text: personName(u)}), h('span', {text: [personNote(u), u.plan, Number(u.balance) ? t('баланс ') + rub(u.balance) : ''].filter(Boolean).join(' · ')})),
    h('span', {class: 'urow-side'}, subscriptionPill(u), subscriptionUntil(u)));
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

// Адрес раздела: #users, #users/<отбор> или #users/<номер> — открытая карточка.
const USER_ROUTE = /^-?\d+$/;
const usersListHash = () => '#users' + (usersFilter.value ? '/' + usersFilter.value : '');
function closeUserCard(detail, restoreFocus, {keepAddress = false} = {}) {
  if (detail !== activeUserCard) return;
  activeUserCard = null;
  const address = '#users/' + usersSelected;
  usersSelected = '';
  userDetail.hidden = true;
  userDetail.replaceChildren();
  usersSplit.classList.remove('user-open');
  for (const row of usersList.querySelectorAll('.urow.sel')) row.classList.remove('sel');
  if (restoreFocus && userCardOpener?.isConnected) userCardOpener.focus();
  // Закрытая карточка возвращает туда, откуда её открыли.
  if (!keepAddress && location.hash === address) leaveAddress(usersListHash());
}
function setUsersFilter(value) {
  if (usersFilter.value === value) return;
  usersFilter.value = value;
  usersPages.page = 0;
  if (adminSectionByID.get('users').loaded) reloadUsers();
}
usersFilter.onchange = () => {
  usersPages.page = 0;
  setAddress(usersListHash());
  if (activeUserCard) closeUserCard(activeUserCard, false, {keepAddress: true});
  reloadUsers();
};
// Переход по адресу раздела: карточка или отбор.
function routeUsers(param) {
  if (USER_ROUTE.test(param)) {
    // Возврат из другого раздела перечитывает карточку: баланс и срок могли
    // измениться. Начатое сообщение при этом не теряется.
    const back = param === usersSelected;
    if (back && (adminCurrentSection === 'users' || userDetail.querySelector('textarea')?.value.trim())) return;
    openUser(param, null).catch(() => uiAlert(t('Не удалось открыть карточку.')));
    return;
  }
  if (activeUserCard) closeUserCard(activeUserCard, false, {keepAddress: true});
  setUsersFilter(USER_FILTERS.some(([value]) => value === param) ? param : '');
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
  // Другая карточка поверх открытой заменяет её в истории: «Назад» ведёт к списку.
  setAddress('#users/' + usersSelected, {card: true}, USER_ROUTE.test(location.hash.replace('#users/', '')));
  if (adminCurrentSection !== 'users') showSection('users');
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
  const heading = text('h2', personName(data.user));
  heading.tabIndex = -1;
  const close = closeButton(() => closeUserCard(detail, true));
  const [tone, status] = panelStatus(data.subscription_status);
  const state = data.user.blocked ? h('span', {class: 'pill bad', text: t('Заблокирован')})
    : data.subscription_state === 'present' ? h('span', {class: 'pill ' + (data.user.grace_until ? 'warn' : tone), text: data.user.grace_until ? t('Грейс') : status})
      : h('span', {class: 'pill mut', text: data.subscription_state === 'unavailable' ? t('панель недоступна') : t('Нет подписки')});
  detail.append(h('div', {class: 'dh'}, close, avatar(personName(data.user)),
    h('div', {class: 'dh-main'}, heading, h('span', {class: 'mono', text: personNote(data.user)})),
    state), userFacts(id, data));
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

// Главное о пользователе под шапкой карточки: тариф, срок, баланс,
// устройства (их число приходит отдельным запросом к панели).
function userFacts(id, data) {
  const fact = (label, value) => h('span', {class: 'fact'}, h('small', {text: label}), h('b', {text: value}));
  const facts = h('div', {class: 'dh-facts'});
  const plan = data.user.trial && data.subscription_expires ? t('Пробный период') : data.plan;
  if (plan) facts.append(fact(t('Тариф'), plan));
  if (data.subscription_state === 'present' && data.subscription_expires) {
    facts.append(fact(data.user.grace_until ? t('Грейс до') : t('До'), isEternal(data.subscription_expires) ? t('бессрочно') : dateOnly(data.subscription_expires)));
  }
  facts.append(fact(t('Баланс'), rub(data.balance)));
  const devices = fact(t('Устройства'), '…');
  devices.hidden = data.subscription_state !== 'present';
  facts.append(devices);
  userActivity(id).then(a => {
    if (!a?.present || a.devices === undefined) {
      devices.hidden = true;
      return;
    }
    devices.hidden = false;
    devices.querySelector('b').textContent = a.devices + (a.device_limit_known ? ' / ' + (a.device_limit === 0 ? '∞' : a.device_limit) : '');
  }, () => { devices.hidden = true; });
  return facts;
}
// Активность из панели: один запрос на открытую карточку, его делят шапка
// и вкладка «Панель».
let userActivityCache = null;
function userActivity(id) {
  if (userActivityCache?.id !== String(id) || userActivityCache.card !== activeUserCard) {
    userActivityCache = {id: String(id), card: activeUserCard, promise: request('/api/admin/users/' + encodeURIComponent(id) + '/activity')};
  }
  return userActivityCache.promise;
}

section({id: 'users', group: 'users', title: 'Пользователи', icon: 'users', cards: [usersSplit], loads: [reloadUsers, loadUserPlans], route: routeUsers});

