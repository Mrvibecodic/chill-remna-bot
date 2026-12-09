'use strict';
// Тарифы: сводка по пользователям, компактные карточки и окно тарифа.
// Карточка показывает название со значком, цену, лимиты и кто на тарифе;
// включение — переключателем на карточке, всё остальное — в окне тарифа
// (вкладки, одна кнопка «Сохранить» на все изменённые поля, редкие действия
// в меню «⋯»).

const PLAN_STRATEGIES = ['MONTH', 'WEEK', 'MONTH_ROLLING', 'DAY', 'NO_RESET'];
const PLAN_ACCESS_MODES = [
  ['all', 'Для всех', 'Видят все'],
  ['new', 'Для новых', 'Ещё без подписки'],
  ['existing', 'Для подписчиков', 'Только с подпиской'],
  ['list', 'По списку', 'Telegram ID или почта'],
  ['link', 'По ссылке', 'Секретная ссылка'],
];
function planPath(code, tail) {
  return '/api/admin/plans/' + encodeURIComponent(code) + (tail || '');
}
function planTitle(p) {
  const name = p.Name || p.Code;
  return p.Icon ? p.Icon + ' ' + name : name;
}
// Пустая валюта тарифа — валюта сетки, её странице не видно: цена без знака.
function planPrice(plan, value) {
  return value + (plan.Currency ? ' ' + plan.Currency : '');
}
function planTerm(d) {
  return d.months ? d.months + t(' мес.') : (d.days || 0) + t(' дней');
}
function planAccessLabel(p) {
  const mode = PLAN_ACCESS_MODES.find(([value]) => value === (p.Availability || 'all'));
  return t(mode ? mode[1] : 'Для всех');
}
function planKindLabel(p) {
  return p.Kind === 'traffic' ? t('Трафик') : t('Подписка');
}
// Переключатель «в продаже» в стиле настроек.
function planSwitch(checked, label) {
  const input = h('input', {type: 'checkbox', 'aria-label': label, title: label});
  input.checked = !!checked;
  return h('label', {class: 'check plan-switch'}, input);
}

// Список.
const planView = {items: [], stats: null, filter: 'all'};
const planSummary = h('div', {class: 'plan-summary'});
const planCards = h('div', {class: 'plan-cards', 'aria-live': 'polite'});
const planQuery = h('input', {type: 'search', placeholder: t('Поиск тарифа'), 'aria-label': t('Поиск тарифа'), autocomplete: 'off'});
const planFilter = h('div', {class: 'seg', role: 'radiogroup', 'aria-label': t('Показать тарифы')});
for (const [value, label] of [['all', 'Все'], ['on', 'Включены'], ['off', 'Выключены']]) {
  const b = h('button', {type: 'button', role: 'radio', 'aria-checked': String(value === 'all'), dataset: {filter: value}},
    text('span', t(label)), h('span', {class: 'n'}));
  b.onclick = () => {
    planView.filter = value;
    for (const x of planFilter.children) x.setAttribute('aria-checked', String(x === b));
    renderPlanCards();
  };
  planFilter.append(b);
}
planQuery.oninput = () => renderPlanCards();
const plansSeq = sequence();

async function loadPlans() {
  const current = plansSeq();
  const data = await request('/api/admin/plans');
  if (!current()) return;
  planView.items = data.items || [];
  planView.stats = data.stats || null;
  renderPlanCards();
}
function reloadPlans() {
  return loadPlans().catch(() => {
    planCards.replaceChildren(muted(t('Не удалось загрузить тарифы.')));
  });
}
function planUsers(code) {
  const s = planView.stats && planView.stats[code];
  return {users: s?.users || 0, paid: s?.paid || 0, granted: s?.granted || 0};
}
function planStatTile(kind, label, value) {
  return h('div', {class: 'plan-stat'}, h('span', {class: 'plan-stat-l'}, h('i', {class: 'pdot ' + kind}), text('span', label)), h('b', {text: String(value)}));
}
function renderPlanSummary() {
  const sum = {users: 0, paid: 0, granted: 0};
  for (const p of planView.items) {
    const u = planUsers(p.Code);
    sum.users += u.users;
    sum.paid += u.paid;
    sum.granted += u.granted;
  }
  const known = planView.stats !== null;
  const onSale = planView.items.filter(p => p.Enabled).length;
  planSummary.replaceChildren(
    planStatTile('all', t('На тарифах'), known ? sum.users : '—'),
    planStatTile('paid', t('Оплатили'), known ? sum.paid : '—'),
    planStatTile('gift', t('Выдал админ'), known ? sum.granted : '—'),
    planStatTile('off', t('В продаже'), onSale + t(' из ') + planView.items.length));
}
function renderPlanCards() {
  renderPlanSummary();
  const counts = {all: planView.items.length, on: planView.items.filter(p => p.Enabled).length};
  counts.off = counts.all - counts.on;
  for (const b of planFilter.children) b.querySelector('.n').textContent = String(counts[b.dataset.filter]);
  const query = planQuery.value.trim().toLowerCase();
  const shown = planView.items.filter(p => (planView.filter === 'all' || (planView.filter === 'on') === !!p.Enabled) &&
    (!query || planTitle(p).toLowerCase().includes(query) || p.Code.toLowerCase().includes(query)));
  planCards.replaceChildren(...shown.map(planCard));
  if (!planView.items.length) planCards.append(muted(t('Тарифов пока нет.')));
  else if (!shown.length) planCards.append(muted(t('Ничего не найдено.')));
}
// Цена на карточке: самый короткий срок в продаже и сколько сроков ещё.
function planPriceLine(p) {
  if (p.Kind === 'traffic') {
    const tr = p.Traffic || {};
    return [tr.price ? planPrice(p, tr.price) : t('Без цены'), (p.TrafficGB ? t('за ') + p.TrafficGB + t(' ГБ') : t('безлимит')),
      (tr.packs || []).length ? t('пакетов: ') + tr.packs.length : ''];
  }
  const onSale = (p.Durations || []).filter(d => d.base).sort((a, b) => (a.months * 30 || a.days || 0) - (b.months * 30 || b.days || 0));
  if (!onSale.length) return [t('Не продаётся'), '', ''];
  const more = onSale.length > 1 ? t('сроков: ') + onSale.length : '';
  return [planPrice(p, onSale[0].base), t('за ') + planTerm(onSale[0]), more];
}
function planLimits(p) {
  if (p.Kind === 'traffic') return '';
  return [p.TrafficGB ? p.TrafficGB + t(' ГБ') : t('безлимит'), p.DeviceLimit ? p.DeviceLimit + t(' устр.') : ''].filter(Boolean).join(' · ');
}
function planUsersBlock(p) {
  if (planView.stats === null) return h('div', {class: 'plan-users muted', text: t('Нет данных о пользователях.')});
  const u = planUsers(p.Code);
  if (!u.users) return h('div', {class: 'plan-users muted', text: t('Пока никого на тарифе.')});
  const other = Math.max(u.users - u.paid - u.granted, 0);
  const width = n => (n / u.users * 100).toFixed(1) + '%';
  const bar = h('div', {class: 'plan-bar', title: t('Оплатили: ') + u.paid + ', ' + t('выдал админ: ') + u.granted + (other ? ', ' + t('без сделки: ') + other : '')},
    h('i', {class: 'paid', style: {width: width(u.paid)}}), h('i', {class: 'gift', style: {width: width(u.granted)}}));
  return h('div', {class: 'plan-users'}, bar,
    h('div', {class: 'plan-nums'},
      h('span', {class: 'plan-total', title: t('Пользователей на тарифе')}, '👥 ', h('b', {text: String(u.users)})),
      h('span', {}, h('i', {class: 'pdot paid'}), u.paid + ' ' + t('платно')),
      h('span', {}, h('i', {class: 'pdot gift'}), u.granted + ' ' + t('от админа'))));
}
function planCard(p) {
  const [price, term, more] = planPriceLine(p);
  const sw = planSwitch(p.Enabled, t('В продаже'));
  const input = sw.querySelector('input');
  sw.onclick = event => event.stopPropagation();
  input.onchange = () => setPlanEnabled(p, input.checked, input);
  const limits = [planLimits(p), more].filter(Boolean).join(' · ');
  const cardEl = h('div', {class: 'plan-card' + (p.Enabled ? '' : ' off'), role: 'button', tabindex: '0', dataset: {planCode: p.Code}, 'aria-label': planTitle(p)},
    h('div', {class: 'plan-top'},
      h('div', {class: 'plan-name'}, h('b', {text: planTitle(p)}), h('span', {class: 'muted', text: planKindLabel(p) + ' · ' + planAccessLabel(p)})),
      sw),
    h('div', {class: 'plan-price'}, h('b', {text: price}), term ? h('span', {class: 'muted', text: term}) : null),
    limits ? h('div', {class: 'plan-limits muted', text: limits}) : null,
    planUsersBlock(p));
  cardEl.onclick = () => openPlanEditor(p.Code);
  cardEl.onkeydown = event => {
    if ((event.key === 'Enter' || event.key === ' ') && event.target === cardEl) {
      event.preventDefault();
      openPlanEditor(p.Code);
    }
  };
  return cardEl;
}
async function setPlanEnabled(p, enabled, input) {
  if (!enabled && !await uiConfirm(t('Выключить тариф ') + planTitle(p) + t('? Он пропадёт из витрины, подписки не изменятся.'))) {
    input.checked = true;
    return false;
  }
  input.disabled = true;
  try {
    await request(planPath(p.Code, '/enabled'), {enabled});
    await reloadPlans();
    return true;
  } catch (e) {
    input.checked = !enabled;
    uiAlert(enabled ? t('Не удалось включить тариф: у него нет срока с базовой ценой или он изменился.') : t('Не удалось выключить тариф.'));
    return false;
  } finally {
    input.disabled = false;
  }
}

const planCreate = h('button', {type: 'button', class: 'btn', 'aria-label': t('Создать тариф'), title: t('Создать тариф')}, icon('plus'), h('span', {text: t('Создать тариф')}));
planCreate.onclick = async () => {
  const kind = await uiChoose(t('Что создать?'), [['subscription', t('Подписка')], ['traffic', t('Трафик')]], 'subscription');
  if (kind === null) return;
  planCreate.disabled = true;
  try {
    await request('/api/admin/plans', {kind: kind === 'traffic' ? 'traffic' : '', source: ''});
  } catch (e) {
    uiAlert(t('Не удалось создать тариф.'));
    return;
  } finally {
    planCreate.disabled = false;
  }
  await loadPlans().catch(() => uiAlert(t('Тариф создан, но список не обновился. Обновите страницу, прежде чем создавать ещё один.')));
};

// Окно тарифа. Вкладки строятся при первом открытии и живут до закрытия
// окна, так что правки на разных вкладках сохраняются одной кнопкой.
// Вкладка — {el, dirty(), check(), save()}: check() проверяет поля до
// записи (false — не сохранять ничего), save() возвращает список
// несохранённого.
let planEditor = null;
function openPlanEditor(code, tab = 'main') {
  const p = planView.items.find(item => item.Code === code);
  if (!p) return;
  if (planEditor) planEditor.dialog.remove();
  const dialog = h('dialog', {class: 'plan-dlg', 'aria-modal': 'true', 'aria-labelledby': 'plan-dlg-title'});
  planEditor = {code, plan: p, tab, dialog, tabs: new Map(), saving: false};
  dialog.addEventListener('cancel', event => { event.preventDefault(); closePlanEditor(); });
  dialog.addEventListener('click', event => { if (event.target === dialog) closePlanEditor(); });
  dialog.addEventListener('close', () => { if (planEditor?.dialog === dialog) planEditor = null; dialog.remove(); });
  document.body.append(dialog);
  renderPlanEditor('');
  dialog.showModal();
}
function planEditorDirty() {
  return !!planEditor && !planEditor.stale && [...planEditor.tabs.values()].some(x => x.dirty());
}
async function closePlanEditor() {
  if (!planEditor) return;
  const {dialog} = planEditor;
  if (planEditorDirty() && !await uiConfirm(t('Изменения не сохранены. Закрыть окно?'), {ok: t('Закрыть'), danger: true})) return;
  if (dialog.open) dialog.close();
}
function planEditorTabs(p) {
  return p.Kind === 'traffic'
    ? [['main', 'Основное', planMainTab], ['traffic', 'Трафик и пакеты', planTrafficTab], ['access', 'Доступ', planAccessTab], ['squads', 'Сквады', planSquadsTab], ['addsub', 'Доп-подписка', planAddSubTab]]
    : [['main', 'Основное', planMainTab], ['prices', 'Цены', planPricesTab], ['access', 'Доступ', planAccessTab], ['squads', 'Сквады', planSquadsTab], ['addsub', 'Доп-подписка', planAddSubTab]];
}
function renderPlanEditor(message) {
  const ed = planEditor, p = ed.plan;
  ed.tabs.clear();
  const u = planUsers(p.Code);
  const enabled = planSwitch(p.Enabled, t('В продаже'));
  const enabledInput = enabled.querySelector('input');
  enabledInput.onchange = async () => {
    // Окно не перестраивается: несохранённые правки остаются.
    if (await setPlanEnabled(p, enabledInput.checked, enabledInput) && planEditor) {
      planEditor.plan = planView.items.find(item => item.Code === planEditor.code) || planEditor.plan;
    }
  };
  const head = h('div', {class: 'plan-dlg-head'},
    h('div', {class: 'plan-dlg-title'}, h('h2', {id: 'plan-dlg-title', text: planTitle(p)}),
      h('div', {class: 'plan-pills'}, h('span', {class: 'pill acc', text: planKindLabel(p)}), h('span', {class: 'pill', text: planAccessLabel(p)}),
        h('span', {class: 'pill', text: t('код: ') + p.Code}))),
    enabled, closeButton(() => closePlanEditor()));
  const stats = planView.stats === null ? null : h('div', {class: 'plan-chips'},
    h('span', {class: 'plan-chip'}, '👥 ', h('b', {text: String(u.users)}), ' ' + t('на тарифе')),
    h('span', {class: 'plan-chip'}, h('i', {class: 'pdot paid'}), u.paid + ' ' + t('оплатили')),
    h('span', {class: 'plan-chip'}, h('i', {class: 'pdot gift'}), u.granted + ' ' + t('выдал админ')));
  const tabBar = h('div', {class: 'tabs', role: 'tablist'});
  const body = h('div', {class: 'plan-dlg-body'});
  const status = h('p', {role: 'status', class: 'plan-dlg-status', text: message});
  const save = h('button', {type: 'button', class: 'btn', text: t('Сохранить')});
  save.onclick = () => savePlanEditor();
  Object.assign(ed, {stale: false, save, status, body});
  const foot = h('div', {class: 'plan-dlg-foot'}, planMoreMenu(p), status, save);
  const list = planEditorTabs(p);
  if (!list.some(([id]) => id === ed.tab)) ed.tab = 'main';
  const show = id => {
    ed.tab = id;
    for (const b of tabBar.children) b.setAttribute('aria-selected', String(b.dataset.tab === id));
    let pane = ed.tabs.get(id);
    if (!pane) {
      const [, , build] = list.find(([key]) => key === id);
      pane = build(p);
      ed.tabs.set(id, pane);
      body.append(pane.el);
    }
    for (const [key, x] of ed.tabs) x.el.hidden = key !== id;
    body.scrollTop = 0;
  };
  for (const [id, label] of list) {
    tabBar.append(h('button', {type: 'button', role: 'tab', class: 'tab', text: t(label), dataset: {tab: id}, onclick: () => show(id)}));
  }
  ed.dialog.replaceChildren(head, stats, tabBar, body, foot);
  show(ed.tab);
}
// Окно строится заново только по свежему списку. Без него окно помечается
// устаревшим и «Сохранить» блокируется: правки сравнивались бы с прежними
// значениями, и повтор отправил бы записанное ещё раз (новый пакет — вторым
// пакетом).
async function reloadPlanEditor(ed, message) {
  try {
    await loadPlans();
  } catch (_) {
    if (planEditor !== ed) return;
    ed.stale = true;
    ed.save.disabled = true;
    ed.status.textContent = (message ? message + ' ' : '') + t('Список не обновился. Обновите страницу.');
    return;
  }
  if (planEditor === ed) refreshPlanEditor(message);
}
function refreshPlanEditor(message) {
  if (!planEditor) return;
  const fresh = planView.items.find(item => item.Code === planEditor.code);
  if (!fresh) {
    planEditor.dialog.close();
    return;
  }
  planEditor.plan = fresh;
  renderPlanEditor(message);
}
async function savePlanEditor() {
  const ed = planEditor;
  if (!ed || ed.saving || ed.stale) return;
  const {save, status, body} = ed;
  const dirty = [...ed.tabs.values()].filter(x => x.dirty());
  if (!dirty.length) {
    status.textContent = t('Изменений нет.');
    return;
  }
  ed.saving = true;
  save.disabled = true;
  status.textContent = '';
  const failed = [];
  try {
    for (const pane of dirty) if (pane.check && !await pane.check()) return;
    status.textContent = t('Сохранение…');
    // Правки во время записи пропали бы при перестройке окна.
    body.inert = true;
    for (const pane of dirty) failed.push(...await pane.save());
  } finally {
    ed.saving = false;
    save.disabled = false;
    body.inert = false;
  }
  await reloadPlanEditor(ed, failed.length ? t('Не сохранено: ') + failed.join('; ') + '.' : t('Сохранено.'));
}
// Поля вкладки: исходное значение запоминается, изменённые уходят по одному.
function planTrack(input, initial) {
  input.value = initial;
  input.dataset.initial = initial;
  return input;
}
// Нечисловой ввод в числовом поле — тоже изменение: значение у него пустое.
function planChanged(input) {
  return !input.disabled && (input.validity.badInput || input.value.trim() !== (input.dataset.initial || '').trim());
}
// Числовое поле, в которое что-то введено: браузер отдаёт пустое значение и
// для пустого поля, и для нечислового ввода, а пустое здесь значит «как у
// тарифа» — нечисловой ввод не должен молча превращаться в него.
function planNumberEntered(input) {
  return input.value.trim() !== '' || input.validity.badInput;
}
async function planSend(problems, label, path, body) {
  try {
    const r = await request(path, body);
    if (r && r.partial) throw Error('partial');
  } catch (_) {
    problems.push(label);
  }
}

function planMainTab(p) {
  const traffic = p.Kind === 'traffic';
  const emoji = planTrack(h('input', {class: 'plan-emoji', 'aria-label': t('Значок'), title: t('Значок: эмодзи перед названием'), autocomplete: 'off'}), p.Icon || '');
  const name = planTrack(h('input', {maxLength: 64, 'aria-label': t('Название'), required: true}), p.Name || '');
  const desc = planTrack(h('textarea', {maxLength: 300, rows: 2}), p.Description || '');
  const currency = planTrack(h('input', {maxLength: 16, placeholder: t('Как в сетке цен')}), p.Currency || '');
  const devices = planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'}), String(p.DeviceLimit || 0));
  const gb = planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'}), String(p.TrafficGB || 0));
  const strategy = h('select');
  for (const s of PLAN_STRATEGIES) strategy.append(option(s, s));
  planTrack(strategy, p.Strategy || 'MONTH');
  const inputs = [emoji, name, desc, currency, devices].concat(traffic ? [] : [gb, strategy]);
  const view = h('div', {class: 'plan-tab grid2'},
    h('div', {class: 'field full'}, h('span', {class: 'field-label', text: t('Название')}), h('div', {class: 'plan-name-row'}, emoji, name),
      h('small', {class: 'muted', text: t('Эмодзи слева показывается перед названием в боте и здесь.')})),
    h('div', {class: 'full'}, field(t('Описание'), desc)),
    field(t('Валюта'), currency, t('Пусто — валюта по умолчанию.')),
    field(t('Лимит устройств'), devices, t('0 — настройка панели.')),
    traffic ? null : field(t('Трафик на период сброса, ГБ'), gb, t('0 — безлимит. Его берут сроки без своего лимита.')),
    traffic ? null : field(t('Сброс трафика'), strategy));
  return {
    el: view,
    dirty: () => inputs.some(planChanged),
    check() {
      if (!name.value.trim() || name.value.trim() === '-') {
        name.focus();
        uiAlert(t('Введите название тарифа.'));
        return false;
      }
      return filledNumbers(...[devices].concat(traffic ? [] : [gb]).filter(planChanged));
    },
    async save() {
      const problems = [];
      const textField = (input, key, label) => planChanged(input) &&
        planSend(problems, label, planPath(p.Code, '/text'), {field: key, value: input.value.trim() || '-'});
      const pricing = (input, key, label) => planChanged(input) &&
        planSend(problems, label, planPath(p.Code, '/pricing'), {field: key, months: 0, value: input.value.trim()});
      await textField(name, 'plan_name', t('название'));
      await textField(emoji, 'plan_icon', t('значок'));
      await textField(desc, 'plan_desc', t('описание'));
      await pricing(currency, 'currency', t('валюта'));
      await pricing(devices, 'device_limit', t('лимит устройств'));
      if (!traffic) {
        await pricing(gb, 'plan_traffic', t('трафик тарифа'));
        await pricing(strategy, 'strategy', t('сброс трафика'));
      }
      return problems;
    },
  };
}

// Сроки 1, 3, 6 и 12 месяцев. Выключенный срок — без базовой цены.
function planPricesTab(p) {
  const rows = [];
  const view = h('div', {class: 'plan-tab'}, muted(t('Пустые цены перевода и ЮKassa берут базовую. Трафик и устройства срока пустые — как у тарифа.')));
  for (const months of [1, 3, 6, 12]) {
    const d = (p.Durations || []).find(item => item.months === months) || {};
    const onSale = !!d.base;
    const sw = planSwitch(onSale, months + t(' мес.') + ' — ' + t('в продаже'));
    const enabled = sw.querySelector('input');
    const num = () => h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'});
    const inputs = {
      base: planTrack(h('input', {inputMode: 'decimal', maxLength: 32}), d.base || ''),
      p2p: planTrack(h('input', {inputMode: 'decimal', maxLength: 32, placeholder: t('базовая')}), d.p2p || ''),
      yk: planTrack(h('input', {inputMode: 'decimal', maxLength: 32, placeholder: t('базовая')}), d.yookassa || ''),
      stars: planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric', placeholder: t('выкл.')}), d.stars ? String(d.stars) : ''),
      traffic: planTrack(h('input', {inputMode: 'numeric', maxLength: 10, placeholder: '—'}), d.traffic_gb === undefined || d.traffic_gb === null ? '' : String(d.traffic_gb)),
      devices: planTrack(Object.assign(num(), {placeholder: '—'}), d.device_limit ? String(d.device_limit) : ''),
    };
    const labels = {base: t('Базовая цена'), p2p: t('Перевод'), yk: t('ЮKassa'), stars: t('Stars'), traffic: t('Трафик, ГБ'), devices: t('Устройства')};
    const note = h('span', {class: 'muted'});
    const box = h('div', {class: 'plan-period'},
      h('div', {class: 'plan-period-head'}, h('b', {text: months + t(' мес.')}), note, sw),
      h('div', {class: 'plan-period-fields'}, ...Object.entries(inputs).map(([key, input]) => field(labels[key], input))));
    const sync = () => {
      box.classList.toggle('off', !enabled.checked);
      for (const input of Object.values(inputs)) input.disabled = !enabled.checked;
      note.textContent = enabled.checked ? (inputs.base.value.trim() ? planPrice(p, inputs.base.value.trim()) : '') : t('не продаётся');
    };
    enabled.onchange = () => {
      sync();
      if (enabled.checked) inputs.base.focus();
    };
    inputs.base.oninput = sync;
    sync();
    view.append(box);
    rows.push({months, onSale, enabled, inputs, labels});
  }
  return {
    el: view,
    dirty: () => rows.some(r => r.enabled.checked !== r.onSale || (r.enabled.checked && Object.values(r.inputs).some(planChanged))),
    check() {
      for (const r of rows) {
        if (r.enabled.checked && !r.inputs.base.value.trim()) {
          r.inputs.base.focus();
          uiAlert(r.months + t(' мес.') + ': ' + t('укажите базовую цену или снимите срок с продажи.'));
          return false;
        }
        if (r.enabled.checked && !filledNumbers(...[r.inputs.stars, r.inputs.devices].filter(planNumberEntered))) return false;
      }
      return true;
    },
    async save() {
      const problems = [];
      for (const r of rows) {
        const send = (key, value) => planSend(problems, r.months + t(' мес.') + ' — ' + r.labels[key].toLowerCase(), planPath(p.Code, '/pricing'), {field: key, months: r.months, value});
        if (!r.enabled.checked) {
          if (r.onSale) await send('base', '');
          continue;
        }
        // Базовая цена первой: она выставляет срок на продажу.
        for (const key of ['base', 'p2p', 'yk', 'stars', 'traffic', 'devices']) {
          const input = r.inputs[key];
          if (!planChanged(input) && r.onSale) continue;
          if (!r.onSale && input.value.trim() === '' && key !== 'base') continue;
          const value = input.value.trim();
          await send(key, value === '' ? {stars: '0', traffic: '-', devices: '0'}[key] || '' : value);
        }
      }
      return problems;
    },
  };
}

// Трафик-тариф: сам трафик, цены, реферальный трафик и пакеты.
function planTrafficTab(p) {
  const tr = p.Traffic || {};
  const gb = planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'}), String(p.TrafficGB || 0));
  const price = planTrack(h('input', {inputMode: 'decimal', maxLength: 32}), tr.price || '');
  const stars = planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'}), String(tr.stars || 0));
  const refGB = planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'}), String(tr.ref_gb || 0));
  const refTo = h('select', {}, option('both', t('Обоим')), option('referrer', t('Пригласившему')), option('invitee', t('Приглашённому')));
  planTrack(refTo, tr.ref_to || 'both');
  const strategy = h('select');
  for (const s of PLAN_STRATEGIES) strategy.append(option(s, s));
  planTrack(strategy, tr.addsub_strategy || 'MONTH_ROLLING');
  const fieldsList = [['gb', gb, t('трафик')], ['price', price, t('цена')], ['stars', stars, t('цена Stars')], ['ref_gb', refGB, t('реферальный трафик')],
    ['ref_to', refTo, t('кому начислять')], ['addsub_strategy', strategy, t('сброс доп-подписки')]];
  const packs = h('div', {class: 'plan-packs'});
  const packRows = [];
  const addPackRow = pk => {
    const row = {pk, gb: planTrack(h('input', {type: 'number', min: '1', step: '1', inputMode: 'numeric', 'aria-label': t('ГБ')}), pk ? String(pk.gb) : ''),
      price: planTrack(h('input', {inputMode: 'decimal', maxLength: 32, 'aria-label': t('Цена')}), pk ? pk.price || '' : ''),
      stars: planTrack(h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric', 'aria-label': t('Stars')}), pk ? String(pk.stars || 0) : '0'),
      removed: false};
    const remove = h('button', {type: 'button', class: 'ib danger-text', 'aria-label': t('Удалить пакет'), title: t('Удалить пакет')}, icon('trash'));
    row.el = h('div', {class: 'plan-pack'}, field(t('ГБ'), row.gb), field(t('Цена'), row.price), field(t('Stars'), row.stars), remove);
    remove.onclick = () => {
      if (!row.pk) {
        row.el.remove();
        packRows.splice(packRows.indexOf(row), 1);
        return;
      }
      row.removed = !row.removed;
      row.el.classList.toggle('removed', row.removed);
      for (const input of [row.gb, row.price, row.stars]) input.disabled = row.removed;
      const label = row.removed ? t('Вернуть пакет') : t('Удалить пакет');
      remove.title = label;
      remove.setAttribute('aria-label', label);
    };
    packRows.push(row);
    packs.append(row.el);
    return row;
  };
  for (const pk of tr.packs || []) addPackRow(pk);
  const addPack = h('button', {type: 'button', class: 'btn sec sm'}, icon('plus'), h('span', {text: t('Добавить пакет')}));
  addPack.onclick = () => addPackRow(null).gb.focus();
  const view = h('div', {class: 'plan-tab'},
    h('div', {class: 'grid2'},
      field(t('Трафик тарифа, ГБ'), gb), field(t('Цена'), price), field(t('Цена Stars'), stars, t('0 — без оплаты Stars.')),
      field(t('Сброс доп-подписки'), strategy), field(t('Реферальный трафик, ГБ'), refGB, t('0 — не начислять.')), field(t('Кому начислять'), refTo)),
    h('h3', {text: t('Пакеты трафика')}), packs, h('div', {class: 'actions'}, addPack),
    muted(t('Удаление пакета выполнится при сохранении.')));
  const packDirty = r => r.removed || !r.pk || planChanged(r.gb) || planChanged(r.price) || planChanged(r.stars);
  return {
    el: view,
    dirty: () => fieldsList.some(([, input]) => planChanged(input)) || packRows.some(packDirty),
    check() {
      for (const r of packRows) {
        if (!r.pk && (!r.gb.value.trim() || !r.price.value.trim()) && !r.gb.validity.badInput) {
          (r.gb.value.trim() ? r.price : r.gb).focus();
          uiAlert(t('У нового пакета укажите трафик и цену.'));
          return false;
        }
      }
      const numbers = [gb, stars, refGB].filter(planChanged);
      for (const r of packRows) if (!r.removed && packDirty(r)) numbers.push(r.gb, r.stars);
      return filledNumbers(...numbers);
    },
    async save() {
      const problems = [];
      const edit = (label, action, id, value, confirm) => planSend(problems, label, planPath(p.Code, '/traffic'), {action, id, value, confirm});
      for (const [action, input, label] of fieldsList) if (planChanged(input)) await edit(label, action, '', input.value.trim(), false);
      for (const r of packRows) {
        const name = t('пакет ') + (r.pk ? r.pk.gb : r.gb.value.trim()) + t(' ГБ');
        if (r.removed) {
          await edit(name, 'pack_delete', r.pk.id, '', true);
        } else if (!r.pk) {
          await edit(name, 'pack_add', '', [r.gb, r.price, r.stars].map(x => x.value.trim() || '0').join(' / '), false);
        } else {
          for (const [action, input] of [['pack_gb', r.gb], ['pack_price', r.price], ['pack_stars', r.stars]]) {
            if (planChanged(input)) await edit(name, action, r.pk.id, input.value.trim(), false);
          }
        }
      }
      return problems;
    },
  };
}

// Доступность: режим сохраняется кнопкой окна; ссылка и список допущенных
// меняются сразу своими кнопками.
function planAccessTab(p) {
  const view = h('div', {class: 'plan-tab'}, muted(t('Загрузка…')));
  const state = {mode: null, saved: null, items: []};
  const modes = h('div', {class: 'plan-modes', role: 'radiogroup', 'aria-label': t('Кому доступен тариф')});
  const extra = h('div');
  const load = async () => {
    const d = await request(planPath(p.Code, '/access'));
    if (state.mode === null || state.mode === state.saved) state.mode = d.mode;
    state.saved = d.mode;
    state.items = d.items || [];
    state.link = d.link || '';
    draw();
  };
  const draw = () => {
    modes.replaceChildren(...PLAN_ACCESS_MODES.map(([value, label, hint]) => {
      const b = h('button', {type: 'button', role: 'radio', class: 'plan-mode', 'aria-checked': String(state.mode === value)}, h('b', {text: t(label)}), h('small', {text: t(hint)}));
      b.onclick = () => {
        state.mode = value;
        draw();
      };
      return b;
    }));
    extra.replaceChildren();
    if (state.mode !== state.saved) {
      extra.append(muted(t('Новый режим заработает после сохранения.')));
      return;
    }
    if (state.mode === 'link') extra.append(planLinkBox(p, state.link, load));
    if (state.mode === 'list') extra.append(planListBox(p, state.items, load));
  };
  load().then(() => view.replaceChildren(modes, extra)).catch(() => view.replaceChildren(muted(t('Не удалось загрузить доступность.'))));
  return {
    el: view,
    dirty: () => state.saved !== null && state.mode !== state.saved,
    check() {
      const leaving = state.saved === 'list' && state.mode !== 'list' && state.items.length > 0;
      return !leaving || uiConfirm(t('Смена режима удалит список из ') + state.items.length + t(' допущенных пользователей. Продолжить?'), {danger: true});
    },
    async save() {
      const leaving = state.saved === 'list' && state.mode !== 'list' && state.items.length > 0;
      const problems = [];
      await planSend(problems, t('режим доступа'), planPath(p.Code, '/access'), {mode: state.mode, confirm: leaving});
      return problems;
    },
  };
}
function planLinkBox(p, link, reload) {
  const box = h('div', {class: 'plan-box'});
  if (link) {
    const input = h('input', {readOnly: true, value: link, 'aria-label': t('Ссылка на тариф')});
    const copy = h('button', {type: 'button', class: 'btn sec', text: t('Копировать')});
    copy.onclick = async () => {
      try {
        await navigator.clipboard.writeText(link);
        toast(t('Ссылка скопирована.'));
      } catch (_) {
        input.select();
      }
    };
    box.append(field(t('Ссылка на тариф'), h('div', {class: 'plan-inline'}, input, copy)));
  }
  const regen = button(t('Перевыпустить ссылку'), null, 'btn sec');
  regen.onclick = async () => {
    if (!await uiConfirm(t('Старая ссылка перестанет открывать тариф. Подписки и продления не меняются. Перевыпустить?'))) return;
    regen.disabled = true;
    try {
      await request(planPath(p.Code, '/access/link'), {confirm: true});
    } catch (e) {
      uiAlert(t('Не удалось перевыпустить ссылку.'));
      regen.disabled = false;
      return;
    }
    await reload().catch(() => uiAlert(t('Ссылка перевыпущена, но окно не обновилось. Откройте тариф заново.')));
  };
  box.append(h('div', {class: 'actions'}, regen));
  return box;
}
function planListBox(p, items, reload) {
  const input = h('input', {placeholder: t('Telegram ID или адрес электронной почты'), 'aria-label': t('Telegram ID или адрес электронной почты')});
  const add = button(t('Добавить'), null, 'btn');
  const form = h('form', {class: 'plan-inline'}, input, add);
  form.onsubmit = async event => {
    event.preventDefault();
    if (!input.value.trim()) return;
    add.disabled = true;
    try {
      await request(planPath(p.Code, '/access'), {value: input.value.trim(), enabled: true});
      await reload();
    } catch (e) {
      uiAlert(t('Не удалось добавить запись. Проверьте ID или почту.'));
    } finally {
      add.disabled = false;
    }
  };
  add.type = 'submit';
  const list = h('div', {class: 'list'});
  for (const value of items) {
    const del = h('button', {type: 'button', class: 'ib danger-text', 'aria-label': t('Удалить доступ для ') + value, title: t('Удалить')}, icon('close'));
    del.onclick = async () => {
      if (!await uiConfirm(t('Удалить доступ для ') + value + '?', {ok: t('Удалить'), danger: true})) return;
      try {
        await request(planPath(p.Code, '/access'), {value, enabled: false});
        await reload();
      } catch (e) {
        uiAlert(t('Не удалось удалить доступ.'));
      }
    };
    list.append(h('div', {class: 'row'}, h('span', {text: value}), del));
  }
  if (!items.length) list.append(muted(t('Список пуст: тариф пока никому не виден.')));
  return h('div', {class: 'plan-box'}, form, list);
}

// Сквады тарифа целиком или отдельного срока. Список сквадов панели
// загружается один раз; выбор по срокам берётся из тарифа без запросов.
function planSquadsTab(p) {
  const view = h('div', {class: 'plan-tab'}, muted(t('Загрузка…')));
  const state = {months: 0, live: null, checks: [], select: null, initial: ''};
  const period = h('select', {'aria-label': t('Срок')});
  for (const n of p.Kind === 'traffic' ? [0] : [0, 1, 3, 6, 12]) period.append(option(String(n), n === 0 ? t('Тариф целиком') : n + t(' мес.')));
  const area = h('div');
  const snapshot = () => JSON.stringify([checkedIds(state.checks).sort(), state.select ? state.select.value : '']);
  const draw = () => {
    area.replaceChildren();
    const months = state.months;
    const d = (p.Durations || []).find(x => x.months === months) || {};
    const selected = months === 0 ? p.IntSquads || [] : d.int_squads || [];
    const ext = months === 0 ? p.ExtSquad || '' : d.ext_squad || '';
    if (months) area.append(muted(t('Пустой выбор наследует сквады тарифа.')));
    area.append(h('span', {class: 'field-label', text: t('Внутренние сквады')}));
    state.checks = squadChecks(area, state.live.internal, selected);
    state.select = squadSelect(state.live.external, ext, months ? t('Наследовать') : t('Нет'));
    area.append(field(t('Внешний сквад'), state.select));
    const gone = selected.filter(id => !(id in (state.live.internal || {})));
    if (ext && !(ext in (state.live.external || {}))) gone.push(ext);
    if (gone.length) area.append(muted(t('Удалённые в панели сквады будут сняты при сохранении: ') + gone.join(', ')));
    state.initial = snapshot();
  };
  period.onchange = async () => {
    const next = Number(period.value);
    if (snapshot() !== state.initial && !await uiConfirm(t('Выбор сквадов для прежнего срока не сохранён. Переключить срок?'))) {
      period.value = String(state.months);
      return;
    }
    state.months = next;
    draw();
  };
  request('/api/admin/trial/squads').then(live => {
    if (!live.internal_known || !live.external_known) {
      view.replaceChildren(muted(t('Список сквадов панели недоступен.')));
      return;
    }
    state.live = live;
    view.replaceChildren(p.Kind === 'traffic' ? '' : field(t('Срок'), period), area);
    draw();
  }).catch(() => view.replaceChildren(muted(t('Не удалось загрузить сквады.'))));
  return {
    el: view,
    dirty: () => state.live !== null && snapshot() !== state.initial,
    async save() {
      const problems = [];
      await planSend(problems, t('сквады'), planPath(p.Code, '/squads'), {months: state.months, internal: checkedIds(state.checks), external: state.select.value});
      return problems;
    },
  };
}

// Доп-подписка тарифа: режим, трафик, сквады и тексты в боте.
function planAddSubTab(p) {
  const mode = h('select', {}, option('', t('Как в общих настройках')), option('on', t('Включена')), option('off', t('Выключена')));
  planTrack(mode, p.AddSub || '');
  const traffic = planTrack(h('input', {type: 'number', min: '0', max: '1000000', inputMode: 'numeric', placeholder: t('как в общих')}),
    p.AddSubTrafficGB === undefined || p.AddSubTrafficGB === null ? '' : String(p.AddSubTrafficGB));
  const name = planTrack(h('input', {maxLength: 64, placeholder: t('как в общих')}), p.AddSubName || '');
  const desc = planTrack(h('textarea', {maxLength: 300, rows: 2, placeholder: t('как в общих')}), p.AddSubDesc || '');
  const squadsArea = h('div', {class: 'full'}, h('span', {class: 'field-label', text: t('Сквады доп-подписки')}));
  const squadsHint = h('small', {class: 'muted', text: t('Ничего не выбрано — общие настройки.')});
  const modeHint = h('small', {class: 'muted'});
  const state = {checks: null, initial: ''};
  const squads = () => (state.checks ? JSON.stringify(checkedIds(state.checks).sort()) : '');
  const squadsLive = request('/api/admin/trial/squads').then(live => {
    if (!live.internal_known) throw Error('unknown');
    state.checks = squadChecks(squadsArea, live.internal, p.AddSubSquads || []);
    state.initial = squads();
    squadsArea.append(squadsHint);
    const gone = (p.AddSubSquads || []).filter(id => !(id in (live.internal || {})));
    if (gone.length) squadsArea.append(muted(t('Удалённые в панели сквады будут сняты: ') + gone.join(', ')));
    return live.internal || {};
  });
  squadsLive.catch(() => squadsArea.append(muted(t('Сквады панели недоступны; сохранённый список не изменится.'))));
  // Подсказки «как в общих» показывают, что сейчас стоит в общих настройках:
  // общий переключатель — главный, без него опции нет ни у одного тарифа,
  // а «Как в общих» и «Включена» при нём работают одинаково.
  request('/api/admin/addsub').then(g => {
    const inherit = mode.options[0];
    inherit.textContent = t('Как в общих') + ' (' + (g.enabled ? t('включена') : t('выключена')) + ')';
    modeHint.textContent = g.enabled
      ? t('«Как в общих» и «Включена» работают одинаково; «Выключена» убирает опцию из тарифа.')
      : t('Общий переключатель выключен — опции нет ни у одного тарифа.');
    traffic.placeholder = t('как в общих') + ': ' + (g.traffic_gb > 0 ? g.traffic_gb + ' ' + t('ГБ') : t('безлимит'));
    if (g.name) name.placeholder = t('как в общих') + ': ' + g.name;
    if (g.description) desc.placeholder = t('как в общих') + ': ' + g.description;
    squadsLive.then(live => {
      const list = (g.squads || []).map(id => live[id] || id);
      squadsHint.textContent = t('Ничего не выбрано — как в общих') + ': ' + (list.length ? list.join(', ') : t('сквады не выбраны')) + '.';
    }).catch(() => {});
  }).catch(() => {});
  const view = h('div', {class: 'plan-tab grid2'},
    field(t('Доп-подписка'), mode, modeHint), field(t('Трафик, ГБ'), traffic, t('Пусто — как в общих, 0 — безлимит.')),
    field(t('Название в боте'), name), field(t('Описание в боте'), desc), squadsArea);
  const settingsDirty = () => planChanged(mode) || planChanged(traffic) || squads() !== state.initial;
  return {
    el: view,
    dirty: () => settingsDirty() || planChanged(name) || planChanged(desc),
    check: () => !planNumberEntered(traffic) || filledNumbers(traffic),
    async save() {
      const problems = [];
      if (settingsDirty()) {
        const q = {mode: mode.value, traffic: traffic.value.trim() === '' ? null : Number(traffic.value)};
        if (state.checks) q.squads = checkedIds(state.checks);
        await planSend(problems, t('доп-подписка'), planPath(p.Code, '/addsub'), q);
      }
      for (const [input, key, label] of [[name, 'plan_addsub_name', t('название доп-подписки')], [desc, 'plan_addsub_desc', t('описание доп-подписки')]]) {
        if (planChanged(input)) await planSend(problems, label, planPath(p.Code, '/text'), {field: key, value: input.value.trim() || '-'});
      }
      return problems;
    },
  };
}

// Меню «⋯»: копия, экспорт, порядок, удаление.
function planMoreMenu(p) {
  const index = planView.items.findIndex(item => item.Code === p.Code);
  const wrap = h('div', {class: 'plan-more'});
  const menu = h('div', {class: 'plan-menu', role: 'menu', hidden: true});
  const toggle = h('button', {type: 'button', class: 'ib', 'aria-label': t('Ещё'), title: t('Ещё'), 'aria-haspopup': 'menu', 'aria-expanded': 'false'}, icon('dots'));
  // Меню закрывается нажатием вне его. Не по потере фокуса: Safari не
  // фокусирует кнопку при нажатии, и меню пряталось бы раньше, чем дойдёт
  // нажатие на пункт.
  const outside = event => { if (!wrap.contains(event.target)) setOpen(false); };
  const setOpen = open => {
    menu.hidden = !open;
    toggle.setAttribute('aria-expanded', String(open));
    if (open) document.addEventListener('pointerdown', outside, true);
    else document.removeEventListener('pointerdown', outside, true);
  };
  toggle.onclick = event => {
    event.stopPropagation();
    setOpen(menu.hidden);
  };
  const menuItem = (label, glyph, run, cls) => {
    const b = h('button', {type: 'button', role: 'menuitem', class: cls || ''}, icon(glyph), h('span', {text: label}));
    b.onclick = async () => {
      setOpen(false);
      await run();
    };
    return b;
  };
  const guard = async () => !planEditorDirty() || uiConfirm(t('Изменения не сохранены и пропадут. Продолжить?'), {danger: true});
  const move = delta => async () => {
    if (!await guard()) return;
    try {
      await request(planPath(p.Code, '/move'), {delta});
    } catch (e) {
      uiAlert(t('Не удалось изменить порядок. Обновите список: порядок мог измениться частично.'));
    }
    if (planEditor) await reloadPlanEditor(planEditor, '');
  };
  const up = menuItem(t('Выше в списке'), 'up', move(-1));
  const down = menuItem(t('Ниже в списке'), 'down', move(1));
  up.disabled = index <= 0;
  down.disabled = index < 0 || index === planView.items.length - 1;
  const exportLink = h('a', {role: 'menuitem', href: planPath(p.Code, '/export'), download: p.Code + '.json'}, icon('download'), h('span', {text: t('Экспорт в файл')}));
  exportLink.onclick = () => setOpen(false);
  menu.append(
    menuItem(t('Копировать тариф'), 'copy', async () => {
      try {
        await request('/api/admin/plans', {kind: '', source: p.Code});
      } catch (e) {
        uiAlert(t('Не удалось скопировать тариф.'));
        return;
      }
      await loadPlans().then(() => toast(t('Копия создана выключенной.'))).catch(() => uiAlert(t('Тариф скопирован, но список не обновился. Обновите страницу, прежде чем копировать ещё раз.')));
    }),
    exportLink, h('hr'), up, down);
  if (p.Code !== 'base') {
    menu.append(h('hr'), menuItem(t('Удалить тариф'), 'trash', async () => {
      try {
        const pre = await request(planPath(p.Code, '/delete-preview'));
        if (!await uiConfirm(t('Удалить тариф ') + pre.name + t('? Активных подписчиков: ') + pre.active_users + t('. Допущенных: ') + pre.allowed_users +
          t('. Продление и автосписание по нему могут перестать работать.'), {ok: t('Удалить'), danger: true})) return;
        await request(planPath(p.Code, '/delete'), {confirm: true, version: pre.version});
      } catch (e) {
        uiAlert(t('Не удалось удалить тариф: он изменился после подтверждения или это базовый тариф. Обновите список и повторите.'));
        await loadPlans().catch(() => {});
        return;
      }
      if (planEditor && planEditor.code === p.Code) planEditor.dialog.close();
      await loadPlans().catch(() => uiAlert(t('Тариф удалён, но список не обновился. Обновите страницу.')));
    }, 'danger-text'));
  }
  wrap.append(toggle, menu);
  wrap.addEventListener('focusout', event => { if (event.relatedTarget && !wrap.contains(event.relatedTarget)) setOpen(false); });
  // Escape закрывает сначала меню, а не всё окно.
  wrap.addEventListener('keydown', event => {
    if (event.key === 'Escape' && !menu.hidden) {
      event.stopPropagation();
      event.preventDefault();
      setOpen(false);
      toggle.focus();
    }
  });
  return wrap;
}

// Импорт тарифа из файла.
const planImportFile = h('input', {type: 'file', accept: '.json,application/json'});
const planImportPreview = button(t('Проверить файл'), null, 'btn sec');
const planImportInfo = h('div');
const planImportBox = h('details', {class: 'card fold'}, text('summary', t('Импорт тарифа')),
  muted(t('Файл экспорта из меню тарифа. Существующий тариф с тем же кодом будет перезаписан.')),
  h('div', {class: 'inline-form'}, field(t('Файл тарифа (JSON)'), planImportFile), planImportPreview), planImportInfo);
planImportFile.onchange = () => planImportInfo.replaceChildren();
planImportPreview.onclick = async () => {
  const file = planImportFile.files[0];
  if (!file || file.size > 262144) {
    uiAlert(t('Выберите JSON-файл размером до 256 КБ.'));
    return;
  }
  planImportPreview.disabled = true;
  planImportInfo.replaceChildren();
  try {
    const d = await upload('/api/admin/plans/import/preview', await file.text(), 'application/json');
    if (planImportFile.files[0] !== file) return;
    planImportInfo.append(text('p', t('Тариф: ') + d.name + ' (' + d.code + '), ' + (d.kind === 'traffic' ? t('трафиковый') : t('по сроку')) + t('. Допущенных: ') + d.access_count + '. ' +
      (d.overwrite ? t('Существующий тариф будет перезаписан; его состояние и порядок сохранятся.') : t('Будет создан выключенный тариф.')) +
      (d.base ? t(' Будет обновлена базовая сетка цен.') : '')));
    const apply = button(t('Применить импорт'), null, 'btn');
    apply.onclick = async () => {
      if (planImportFile.files[0] !== file) {
        planImportInfo.textContent = t('Файл изменился после проверки. Проверьте его заново.');
        return;
      }
      if (!await uiConfirm(t('Применить импорт тарифа ') + d.name + t('? Список допущенных будет заменён.'))) return;
      apply.disabled = true;
      try {
        const result = await request('/api/admin/plans/import/commit', {nonce: d.nonce, confirm: true});
        if (result.partial) throw Error('plan import incomplete');
        planImportInfo.textContent = t('Импорт выполнен.');
        await loadPlans();
      } catch (e) {
        planImportInfo.textContent = t('Импорт не подтверждён. Проверьте тариф и список допущенных: изменение могло выполниться частично. Для повторного импорта заново проверьте файл.');
      }
    };
    planImportInfo.append(apply);
  } catch (e) {
    planImportInfo.textContent = t('Файл не прошёл проверку или тариф другого типа.');
  } finally {
    planImportPreview.disabled = false;
  }
};

const plansView = h('div', {class: 'plans'},
  planSummary,
  h('div', {class: 'toolbar plan-toolbar'}, planFilter, h('label', {class: 'search'}, icon('search'), planQuery), planCreate),
  planCards);

section({id: 'plans', group: 'sales', title: 'Тарифы', icon: 'layers', cards: [plansView, planImportBox], load: reloadPlans});
