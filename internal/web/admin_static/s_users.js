'use strict';
// Пользователи: список с поиском, поиск в панели, карточка пользователя.
// Части карточки объявляются в других файлах через userCardPart().

const usersQuery = h('input', {type: 'search', placeholder: t('Имя, @username или ID'), 'aria-label': t('Поиск пользователя'), autocomplete: 'off'});
const usersList = h('div', {class: 'ulist', 'aria-live': 'polite'});
const usersPrev = button(t('Назад'), null, 'btn sec sm');
const usersNext = button(t('Вперёд'), null, 'btn sec sm');
const usersPageLabel = h('span');
const usersListCard = card('',
  h('form', {class: 'toolbar', onsubmit: event => { event.preventDefault(); usersPage = 0; reloadUsers(); }},
    h('label', {class: 'search'}, icon('search'), usersQuery),
    h('button', {class: 'btn', type: 'submit', text: t('Найти')})),
  usersList,
  h('div', {class: 'pager'}, usersPageLabel, h('div', {class: 'pager-buttons'}, usersPrev, usersNext)));
usersListCard.classList.add('users-list');
const userDetail = h('section', {class: 'card user-detail', hidden: true});
const usersSplit = h('div', {class: 'users-split'}, usersListCard, userDetail);

let usersPage = 0, usersTotal = 0, usersSelected = '';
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
  const current = usersSeq(), query = usersQuery.value, page = usersPage;
  let r;
  try {
    r = await request('/api/admin/users?query=' + encodeURIComponent(query) + '&page=' + page);
  } catch (error) {
    if (current()) throw error;
    return;
  }
  if (!current()) return;
  usersTotal = r.total;
  usersList.replaceChildren();
  for (const u of r.items) usersList.append(userRow(u));
  if (!r.items.length) usersList.append(muted(t('Пользователи не найдены')));
  usersPageLabel.textContent = t('Страница ') + (page + 1) + t(' · всего ') + usersTotal;
  usersPrev.disabled = page === 0;
  usersNext.disabled = (page + 1) * 20 >= usersTotal;
  if (query.trim() && usersTotal === 0 && page === 0) await searchPanelUser(current, query.trim());
}
function reloadUsers() {
  return loadUsers().catch(() => { usersList.textContent = t('Ошибка загрузки.'); });
}
usersPrev.onclick = () => { if (usersPage > 0) { usersPage--; reloadUsers(); } };
usersNext.onclick = () => { if ((usersPage + 1) * 20 < usersTotal) { usersPage++; reloadUsers(); } };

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
  const status = text('p', t('Поиск в панели…'));
  status.className = 'muted';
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
  const close = h('button', {type: 'button', class: 'ib', 'aria-label': t('Закрыть'), title: t('Закрыть'), onclick: () => closeUserCard(detail, true)}, icon('close'));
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

// Сводка: срок, баланс, трафик, ссылка на подписку.
userCardPart('sub', 0, (id, area, data) => {
  const subscription = data.subscription_state === 'unavailable' ? t('панель недоступна')
    : data.subscription_state === 'missing' ? t('не найдена')
      : data.subscription_status + ' · ' + data.subscription_expires;
  const kv = h('dl', {class: 'kv'});
  const add = (label, value) => kv.append(h('dt', {text: label}), h('dd', {text: value}));
  add(t('ID'), data.user.id);
  add(t('Создан'), data.created_at || '—');
  add(t('Доступ к боту'), data.user.blocked ? t('заблокирован') : t('разрешён'));
  add(t('Подписка'), subscription);
  if (data.balance !== undefined) add(t('Баланс'), data.balance + ' ₽');
  if (data.ref_earned !== undefined) add(t('Заработано на рефералах'), data.ref_earned + ' ₽');
  area.append(kv);
  if (data.subscription_state === 'present' && data.traffic_used_bytes !== undefined) {
    const gib = value => (Number(value) / 1073741824).toFixed(2);
    const limit = BigInt(data.traffic_limit_bytes);
    const used = Number(data.traffic_used_bytes);
    const share = limit === 0n ? 0 : Math.min(100, used / Number(limit) * 100);
    area.append(h('div', {class: 'traffic'},
      h('div', {class: 'traffic-head'}, h('span', {text: t('Трафик текущего периода')}),
        h('b', {text: gib(data.traffic_used_bytes) + t(' ГБ из ') + (limit === 0n ? t('безлимита') : gib(limit) + ' ГБ')})),
      limit === 0n ? null : h('div', {class: 'meter'}, h('i', {style: {width: share.toFixed(1) + '%'}})),
      data.traffic_next_reset ? muted(t('следующий сброс: ') + data.traffic_next_reset) : null));
  }
  if (data.subscription_url) {
    try {
      const url = new URL(data.subscription_url);
      if (url.protocol === 'https:' || url.protocol === 'http:') {
        area.append(h('a', {class: 'btn sec', href: url.href, target: '_blank', rel: 'noopener noreferrer', text: t('Открыть подписку')}));
      }
    } catch (_) {}
  }
});

// Блокировка и белый список, ручные платежи.
const whitelistPartialMessage = 'Изменения применены частично. Проверьте текущий белый список.';
userCardPart('access', 0, (id, area, data, detail) => {
  const block = h('div', {class: 'sub'}, text('h3', t('Блокировка')));
  const choose = h('div', {class: 'seg', role: 'radiogroup', 'aria-label': t('Область блокировки')});
  let target = 'both';
  for (const [value, label] of [['bot', 'Бот'], ['sub', 'Подписка'], ['both', 'Бот и подписка']]) {
    const b = h('button', {type: 'button', role: 'radio', text: t(label), 'aria-checked': String(value === target)});
    b.onclick = () => {
      target = value;
      for (const x of choose.children) x.setAttribute('aria-checked', String(x === b));
    };
    choose.append(b);
  }
  const act = blocked => async () => {
    if (!await uiConfirm((blocked ? t('Заблокировать') : t('Разблокировать')) + t(' пользователя ') + id + '?', {ok: blocked ? t('Заблокировать') : t('Разблокировать'), danger: blocked})) return;
    blockButton.disabled = unblockButton.disabled = true;
    try {
      const r = await request('/api/admin/users/' + encodeURIComponent(id) + '/access', {target, blocked});
      if (r.result.addon_error) uiAlert(t('Доп-подписка в панели не изменена. Повторите операцию.'));
      else if (r.partial || (!r.result.bot_applied && !r.result.subscription_applied)) uiAlert(t('Операция выполнена частично или не выполнена. Проверьте состояние пользователя.'));
      else toast(t('Готово'));
    } catch (e) {
      uiAlert(t('Не удалось выполнить операцию. Проверьте состояние пользователя.'));
    } finally {
      blockButton.disabled = unblockButton.disabled = false;
    }
    reloadUsers();
    refreshUserCard(id, detail).catch(() => {});
  };
  const blockButton = button(t('Заблокировать'), act(true), 'btn sec danger-text');
  const unblockButton = button(t('Разблокировать'), act(false), 'btn sec');
  block.append(choose, h('div', {class: 'actions'}, blockButton, unblockButton));
  area.append(block);
  const flags = h('div', {class: 'sub'});
  for (const [flag, label, state] of [['whitelist', 'Белый список', data.whitelisted], ['p2p', 'Ручные платежи', data.p2p_approved]]) {
    const toggle = button(state ? t('Выключить') : t('Включить'), null, 'btn sec sm');
    toggle.onclick = async () => {
      toggle.disabled = true;
      try {
        const result = await request('/api/admin/users/' + encodeURIComponent(id) + '/' + flag, {enabled: !state});
        if (result.partial && detail === activeUserCard) uiAlert(t(whitelistPartialMessage));
        await refreshUserCard(id, detail);
      } catch (_) {
        if (detail === activeUserCard) uiAlert(t('Не удалось изменить настройку.'));
      } finally {
        toggle.disabled = false;
      }
    };
    flags.append(h('div', {class: 'row'}, h('span', {text: t(label) + ': ' + (state ? t('да') : t('нет'))}), toggle));
  }
  area.append(flags);
});

// Выдача подписки или пакета: предпросмотр условий, подтверждение, выдача.
userCardPart('sub', 90, (id, detail) => {
  const box = h('div', {class: 'sub'});
  const show = button(t('Выбрать подписку или пакет'), null, 'btn');
  const area = h('div', {'aria-live': 'polite'});
  box.append(text('h3', t('Выдача подписки')), show, area);
  detail.append(box);
  const owner = activeUserCard;
  const base = '/api/admin/users/' + encodeURIComponent(id);
  show.onclick = async () => {
    show.disabled = true;
    area.textContent = t('Загрузка…');
    try {
      const options = await request(base + '/grant-options');
      if (options.refusal) {
        area.textContent = options.refusal;
        return;
      }
      const choices = [
        ...options.plans.map(plan => ({...plan, label: plan.title})),
        ...options.packs.map(pack => ({code: pack.plan, pack: pack.id, label: t('Пакет ') + pack.gb + ' ГБ'})),
      ];
      if (!choices.length) {
        area.textContent = t('Нет доступных тарифов или пакетов.');
        return;
      }
      const plan = h('select');
      for (const [index, choice] of choices.entries()) plan.append(option(String(index), choice.label));
      const term = h('select');
      const days = h('input', {type: 'number', min: '1', max: String(options.max_days), value: '1', required: true});
      const planLabel = field(t('Тариф или пакет'), plan);
      const termLabel = field(t('Срок'), term);
      const daysLabel = field(t('Количество дней'), days);
      const previewButton = h('button', {class: 'btn', type: 'submit', text: t('Проверить условия')});
      const status = statusLine();
      const form = h('form', {class: 'form'}, planLabel, termLabel, daysLabel, previewButton, status);
      area.replaceChildren(form);
      function updateDays() {
        const enabled = !term.disabled && term.value === 'days';
        daysLabel.hidden = days.disabled = !enabled;
      }
      function updateTerms() {
        const choice = choices[Number(plan.value)];
        term.replaceChildren();
        termLabel.hidden = term.disabled = !!(choice.traffic || choice.pack);
        if (!term.disabled) {
          for (const months of choice.months || []) term.append(option(String(months), months + t(' мес.')));
          term.append(option('days', t('Свой срок в днях')));
        }
        updateDays();
      }
      plan.onchange = updateTerms;
      term.onchange = updateDays;
      updateTerms();
      form.onsubmit = async event => {
        event.preventDefault();
        const choice = choices[Number(plan.value)];
        const termValue = term.disabled ? '' : term.value;
        const payload = {
          code: choice.code,
          pack: choice.pack || '',
          months: termValue === 'days' || !termValue ? 0 : Number(termValue),
          days: termValue === 'days' ? days.valueAsNumber : 0,
        };
        const previouslyDisabled = [plan, term, days].map(control => control.disabled);
        previewButton.disabled = plan.disabled = term.disabled = days.disabled = true;
        status.textContent = t('Проверяем условия…');
        try {
          const preview = await request(base + '/grant/preview', payload);
          if (owner !== activeUserCard) return;
          const snapshot = preview.snapshot || {};
          const summary = [
            t('Тариф или пакет: ') + choice.label,
            t('Текущий срок: ') + (preview.current_expiry || t('нет')),
            t('Расчётный срок: ') + (preview.estimated_expiry || t('без срока')),
            t('Трафик: ') + (snapshot.pack_gb || snapshot.traffic_gb || t('безлимит')) + (snapshot.pack_gb || snapshot.traffic_gb ? ' ГБ' : ''),
            t('Лимит устройств: ') + (snapshot.device_limit || t('настройка панели')),
            ...(preview.warnings || []),
          ];
          if (!await uiConfirm(t('Выдать подписку или пакет пользователю ') + id + '?\n' + summary.join('\n'), {ok: t('Выдать')})) {
            status.textContent = t('Выдача отменена.');
            return;
          }
          try {
            const result = await request(base + '/grant/commit', {nonce: preview.nonce});
            const messages = [t('Выдача пользователю ') + id + t(' завершена. Срок: ') + (result.expire_at || t('см. карточку'))];
            if (result.list_state === 5) messages.push(t('Не удалось добавить пользователя в список тарифа.'));
            if (result.list_state === 4) messages.push(t('Пользователь добавлен в список тарифа.'));
            if (result.list_state === 3) messages.push(t('Нет адреса для внесения в список тарифа.'));
            if (result.client_state === 0) messages.push(t('Уведомление отправлено в Telegram.'));
            if (result.client_state === 1) messages.push(t('Не удалось уведомить пользователя.'));
            if (result.client_state === 2) messages.push(t('Аккаунт не связан с Telegram.'));
            if (result.autopay_moved) messages.push(t('Автоплатёж переведён на выданный тариф.'));
            messages.push(...(result.warnings || []));
            uiAlert(messages.join('\n'));
            await refreshUserCard(id, owner).catch(() => {});
          } catch (_) {
            status.textContent = t('Результат выдачи не подтверждён. Проверьте подписку перед повтором.');
          }
        } catch (_) {
          status.textContent = t('Не удалось проверить условия. Обновите список тарифов и состояние панели.');
        } finally {
          [plan, term, days].forEach((control, index) => { control.disabled = previouslyDisabled[index]; });
          previewButton.disabled = false;
        }
      };
    } catch (_) {
      area.textContent = t('Не удалось загрузить доступные тарифы.');
    } finally {
      show.disabled = false;
    }
  };
});

section({id: 'users', group: 'users', title: 'Пользователи', icon: 'users', cards: [usersSplit], load: reloadUsers});

// Удаление пользователя.
userCardPart('access', 100, (id, area, data, detail) => {
  const box = h('div', {class: 'sub danger-zone'}, text('h3', t('Удаление пользователя')));
  const mode = h('select', {'aria-label': t('Что удалить')}, option('bot', t('Только данные бота')), option('full', t('Данные бота и подписку')));
  const b = button(t('Удалить'), null, 'btn danger');
  b.onclick = async () => {
    const full = mode.value === 'full';
    if (!await uiConfirm(t('Удалить пользователя ') + id + (full ? t(' вместе с подпиской') : t(' только из бота')) +
      t('? История платежей и заявки пользователя также будут удалены.'), {ok: t('Удалить'), danger: true})) return;
    b.disabled = true;
    try {
      const r = await request('/api/admin/users/' + encodeURIComponent(id) + '/delete', {delete_subscription: full, confirm: true});
      if (r.partial && !r.result.user_deleted) {
        uiAlert(t('Подписка в панели удалена не полностью, данные пользователя в боте не тронуты. Повторите удаление.'));
        return;
      }
      if (r.partial) uiAlert(t('Удаление выполнено частично. Проверьте состояние в боте и панели.'));
      closeUserCard(detail, true);
      await loadUsers();
    } catch (e) {
      uiAlert(t('Результат удаления неизвестен или операция не выполнена. Проверьте пользователя и панель перед повтором.'));
    } finally {
      b.disabled = false;
    }
  };
  box.append(h('div', {class: 'inline-form'}, mode, b));
  area.append(box);
});

// Доступ к пользовательскому кабинету.
userCardPart('access', 10, (id, area, d, detail) => {
  const state = d.web_approved ? t('одобрен') : d.web_denied ? t('отклонён') : t('ожидает решения');
  const box = h('div', {class: 'row'}, h('span', {text: t('Доступ к пользовательскому кабинету: ') + state}));
  const actions = h('div', {class: 'actions'});
  for (const [enabled, label] of [[true, 'Одобрить'], [false, 'Отклонить']]) {
    const b = button(t(label), null, 'btn sec sm');
    b.onclick = async () => {
      if (!await uiConfirm(t(label) + t(' доступ к кабинету для пользователя ') + id + '?', {ok: t(label)})) return;
      b.disabled = true;
      try {
        await request('/api/admin/users/' + encodeURIComponent(id) + '/cabinet', {enabled});
        await refreshUserCard(id, detail);
      } catch (e) {
        uiAlert(t('Не удалось изменить доступ к кабинету.'));
      } finally {
        b.disabled = false;
      }
    };
    actions.append(b);
  }
  box.append(actions);
  area.append(h('div', {class: 'sub'}, box));
});
