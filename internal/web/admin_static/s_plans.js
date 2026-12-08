'use strict';
// Тарифы: список, включение, тексты, цены и лимиты, создание, копия, удаление.
// Остальные карточки тарифа (доступ, сквады, доп-подписка, трафик, импорт)
// добавляют свои кнопки в строку тарифа через planRowAction().

const plansCard = card('');
const planItems = h('div', {class: 'plan-grid'});
const planPricingCard = h('section', {class: 'card', hidden: true});
const planRowActions = [];
// action(code, plan) возвращает кнопку или null; order — место среди кнопок.
function planRowAction(order, action) {
  planRowActions.push({order, action});
}
const plansSeq = sequence();
async function loadPlans() {
  const current = plansSeq();
  const data = await request('/api/admin/plans');
  if (!current()) return;
  planItems.replaceChildren();
  const actions = [...planRowActions].sort((a, b) => a.order - b.order);
  for (const p of data.items || []) {
    const row = h('div', {class: 'plan-row', dataset: {planCode: p.Code}},
      h('div', {class: 'plan-head'}, h('b', {text: p.Name || p.Code}),
        h('span', {class: p.Enabled ? 'pill good' : 'pill mut', text: p.Enabled ? t('включён') : t('выключен')})),
      planSummary(p));
    const buttons = h('div', {class: 'actions'});
    for (const {action} of actions) {
      const b = action(p.Code, p, row);
      if (b) buttons.append(b);
    }
    row.append(buttons);
    planItems.append(row);
  }
  emit('plans-loaded', data.items || []);
}
// Кратко о тарифе в карточке списка: сроки с базовой ценой и лимиты.
// Пустая валюта тарифа — валюта сетки, её странице не видно: цена без знака.
function planPrice(plan, value) {
  return value + (plan.Currency ? ' ' + plan.Currency : '');
}
function planTerm(d) {
  return d.months ? d.months + t(' мес.') : (d.days || 0) + t(' дней');
}
function planSummary(p) {
  if (p.Kind === 'traffic') return h('div', {class: 'plan-meta'}, h('span', {class: 'muted', text: t('Пакет трафика')}));
  const prices = (p.Durations || []).filter(d => d.base).map(d => planTerm(d) + ' — ' + planPrice(p, d.base));
  const limits = [t('трафик: ') + (p.TrafficGB ? p.TrafficGB + t(' ГБ') : t('безлимит')), p.DeviceLimit ? t('устройств: ') + p.DeviceLimit : ''].filter(Boolean);
  return h('div', {class: 'plan-meta'}, h('span', {text: prices.length ? prices.join(' · ') : t('Сроков в продаже нет.')}), h('span', {class: 'muted', text: limits.join(' · ')}));
}
function reloadPlans() {
  return loadPlans().catch(() => { planItems.textContent = t('Не удалось загрузить тарифы.'); });
}

planRowAction(10, (code, p) => button(p.Enabled ? t('Выключить') : t('Включить'), async () => {
  if (!await uiConfirm((p.Enabled ? t('Выключить') : t('Включить')) + t(' тариф ') + (p.Name || p.Code) + '?')) return;
  try {
    await request('/api/admin/plans/' + encodeURIComponent(p.Code) + '/enabled', {enabled: !p.Enabled});
    await loadPlans();
  } catch (e) {
    uiAlert(t('Не удалось изменить тариф. Проверьте его настройки.'));
  }
}, 'btn sec sm'));

planRowAction(20, code => button(t('Изменить текст'), async () => {
  const fieldName = await uiChoose(t('Поле: name, desc, icon, addsub_name или addsub_desc'),
    ['name', 'desc', 'icon', 'addsub_name', 'addsub_desc'].map(v => [v, v]), 'name');
  if (fieldName === null) return;
  const value = await uiPrompt(t('Новое значение. Для очистки описания или значка введите -'), '');
  if (value === null) return;
  try {
    await request('/api/admin/plans/' + encodeURIComponent(code) + '/text', {field: 'plan_' + fieldName, value});
    await loadPlans();
  } catch (e) {
    uiAlert(t('Не удалось сохранить поле тарифа.'));
  }
}, 'btn sec sm'));

planRowAction(30, code => button(t('Цены и лимиты'), () => openPlanPricing(code).catch(() => uiAlert(t('Не удалось загрузить тариф.'))), 'btn sec sm'));

planRowAction(40, (code, p, row) => {
  const duplicate = button(t('Копировать'), null, 'btn sec sm');
  duplicate.onclick = async () => {
    duplicate.disabled = true;
    try {
      await request('/api/admin/plans', {kind: '', source: code});
    } catch (e) {
      uiAlert(t('Не удалось скопировать тариф.'));
      duplicate.disabled = false;
      return;
    }
    await loadPlans().catch(() => {
      duplicate.disabled = false;
      uiAlert(t('Тариф скопирован, но список не обновился. Обновите страницу, прежде чем копировать ещё раз.'));
    });
  };
  return duplicate;
});

planRowAction(99, code => button(t('Удалить'), async () => {
  try {
    const pre = await request('/api/admin/plans/' + encodeURIComponent(code) + '/delete-preview');
    if (!await uiConfirm(t('Удалить тариф ') + pre.name + t('? Активных подписчиков: ') + pre.active_users + t('. Допущенных: ') + pre.allowed_users +
      t('. Продление и автосписание по нему могут перестать работать.'), {ok: t('Удалить'), danger: true})) return;
    await request('/api/admin/plans/' + encodeURIComponent(code) + '/delete', {confirm: true, version: pre.version});
    await loadPlans();
  } catch (e) {
    uiAlert(t('Не удалось удалить тариф: он изменился после подтверждения или это базовый тариф. Обновите список и повторите.'));
    await loadPlans().catch(() => {});
  }
}, 'btn sec sm danger-text'));

const newPlan = button(t('Создать тариф'), null, 'btn');
newPlan.onclick = async () => {
  const kind = await uiChoose(t('Тип: subscription или traffic'), [['subscription', t('Подписка')], ['traffic', t('Пакет трафика')]], 'subscription');
  if (kind === null) return;
  newPlan.disabled = true;
  try {
    await request('/api/admin/plans', {kind: kind === 'traffic' ? 'traffic' : '', source: ''});
  } catch (e) {
    uiAlert(t('Не удалось создать тариф.'));
    return;
  } finally {
    newPlan.disabled = false;
  }
  await loadPlans().catch(() => uiAlert(t('Тариф создан, но список не обновился. Обновите страницу, прежде чем создавать ещё один.')));
};
const plansToolbar = h('div', {class: 'card-head'}, text('h2', t('Тарифы')), newPlan);
plansCard.append(plansToolbar, planItems);

// Карточка «Цены и лимиты» открывается под списком.
function planPanelHeader(panel, title) {
  const close = h('button', {type: 'button', class: 'ib', 'aria-label': t('Закрыть'), title: t('Закрыть'), onclick: () => { panel.hidden = true; }}, icon('close'));
  return h('div', {class: 'ch'}, text('h2', title), h('div', {class: 'sp'}), close);
}
async function openPlanPricing(code) {
  const {items} = await request('/api/admin/plans');
  const plan = items.find(item => item.Code === code);
  if (!plan) throw Error('plan missing');
  planPricingCard.replaceChildren(planPanelHeader(planPricingCard, t('Цены и лимиты: ') + (plan.Name || code)));
  planPricingCard.hidden = false;
  const general = h('div', {class: 'row-forms'});
  planPricingCard.append(general);
  const url = '/api/admin/plans/' + encodeURIComponent(code) + '/pricing';
  function addField(container, label, fieldKey, value, options = {}) {
    const {months = 0, hint = '', choices, numeric = false} = options;
    const input = h(choices ? 'select' : 'input');
    if (choices) {
      for (const choice of choices) input.append(option(choice, choice));
    } else if (numeric) {
      Object.assign(input, {type: 'number', min: '0', step: '1', required: true, inputMode: 'numeric'});
    } else {
      input.maxLength = 256;
    }
    input.value = String(value ?? '');
    const save = h('button', {class: 'btn sec', type: 'submit', text: t('Сохранить')});
    const status = h('span', {role: 'status', class: 'muted'});
    const form = h('form', {class: 'field-row'}, field(label, input, hint), save, status);
    container.append(form);
    form.onsubmit = async event => {
      event.preventDefault();
      save.disabled = input.disabled = true;
      status.textContent = '';
      try {
        await request(url, {field: fieldKey, months, value: input.value.trim()});
        status.textContent = t('Сохранено.');
      } catch (_) {
        status.textContent = t('Не удалось сохранить. Проверьте значение.');
      } finally {
        save.disabled = input.disabled = false;
      }
    };
  }
  addField(general, t('Валюта'), 'currency', plan.Currency, {hint: t('Пустое поле — валюта по умолчанию.')});
  addField(general, t('Лимит устройств тарифа'), 'device_limit', plan.DeviceLimit || 0, {numeric: true, hint: t('0 — настройка панели.')});
  if (plan.Kind !== 'traffic') {
    if (code === 'base') planPricingCard.insertBefore(quickBasePlanForm(plan), general);
    addField(general, t('Сброс трафика'), 'strategy', plan.Strategy, {choices: ['MONTH', 'WEEK', 'MONTH_ROLLING', 'DAY', 'NO_RESET']});
    addField(general, t('Трафик тарифа на период сброса, ГБ'), 'plan_traffic', plan.TrafficGB || 0, {numeric: true, hint: t('0 — безлимит. Его берут сроки без своего лимита.')});
    const periods = h('div', {class: 'period-grid'});
    planPricingCard.append(h('h3', {class: 'periods-title', text: t('Сроки')}), periods);
    for (const months of [1, 3, 6, 12]) {
      const duration = (plan.Durations || []).find(item => item.months === months) || {};
      const group = h('details', {class: 'group'}, text('summary', months + t(' мес.') + (duration.base ? ' · ' + planPrice(plan, duration.base) : '')));
      const inherit = {months, numeric: true, hint: t('0 — наследовать настройку тарифа.')};
      addField(group, t('Базовая цена'), 'base', duration.base, {months, hint: t('Пустая цена снимает период с продажи.')});
      addField(group, t('Цена перевода'), 'p2p', duration.p2p, {months, hint: t('Пустая цена — базовая цена.')});
      addField(group, t('Цена ЮKassa'), 'yk', duration.yookassa, {months, hint: t('Пустая цена — базовая цена.')});
      addField(group, t('Цена Stars'), 'stars', duration.stars || 0, {months, numeric: true, hint: t('0 выключает оплату Stars для этого периода.')});
      addField(group, t('Трафик, ГБ'), 'traffic', duration.traffic_gb ?? '-', {months, hint: t('«-» — как у тарифа, 0 — безлимит.')});
      addField(group, t('Лимит устройств'), 'devices', duration.device_limit || 0, inherit);
      periods.append(group);
    }
  }
  planPricingCard.scrollIntoView({behavior: 'smooth', block: 'start'});
}

function quickBasePlanForm(plan) {
  const form = h('form', {class: 'form'});
  const status = statusLine();
  const box = h('details', {class: 'group'}, text('summary', t('Быстрая настройка базового тарифа')), form, status);
  const period = h('select');
  for (const months of [1, 3, 6, 12]) period.append(option(String(months), months + t(' мес.')));
  const price = h('input', {inputMode: 'decimal', maxLength: 32});
  const traffic = h('input', {type: 'number', min: '0', step: '1', required: true, max: '1000000', inputMode: 'numeric'});
  const devices = h('input', {type: 'number', min: '0', step: '1', required: true, inputMode: 'numeric'});
  const save = h('button', {class: 'btn', type: 'submit', text: t('Сохранить и перейти к сквадам')});
  form.append(field(t('Период'), period), field(t('Базовая цена'), price, t('Пустая цена снимает период с продажи.')),
    field(t('Трафик, ГБ'), traffic, t('0 — безлимит.')), field(t('Лимит устройств'), devices, t('0 — наследовать настройку тарифа.')), save);
  function fillPeriod() {
    const duration = (plan.Durations || []).find(item => item.months === Number(period.value));
    price.value = duration?.base || '';
    traffic.value = String(duration?.traffic_gb ?? plan.TrafficGB ?? 0);
    devices.value = String(duration?.device_limit ?? 0);
    status.textContent = '';
  }
  period.onchange = fillPeriod;
  fillPeriod();
  form.onsubmit = async event => {
    event.preventDefault();
    const months = Number(period.value);
    const controls = [period, price, traffic, devices, save];
    controls.forEach(control => { control.disabled = true; });
    try {
      await request('/api/admin/plans/base/quick', {months, price: price.value.trim(), traffic_gb: traffic.valueAsNumber, device_limit: devices.valueAsNumber});
      status.textContent = t('Сохранено.');
      const isCurrent = () => box.isConnected && !planPricingCard.hidden;
      if (!isCurrent()) return;
      try {
        const opened = await openPlanSquads('base', months, isCurrent);
        if (opened && isCurrent()) planPricingCard.hidden = true;
      } catch (_) {
        status.textContent = t('Настройки сохранены. Не удалось открыть сквады.');
      }
    } catch (_) {
      status.textContent = t('Не удалось сохранить. Проверьте значения.');
    } finally {
      controls.forEach(control => { control.disabled = false; });
    }
  };
  return box;
}

// Порядок тарифов.
planRowAction(50, (code, p, row) => {
  const box = h('span', {class: 'move'});
  for (const [delta, label, glyph] of [[-1, 'Вверх', '↑'], [1, 'Вниз', '↓']]) {
    const b = h('button', {type: 'button', class: 'btn sec sm', title: t(label), 'aria-label': t(label), text: glyph});
    b.onclick = async () => {
      b.disabled = true;
      try {
        await request('/api/admin/plans/' + encodeURIComponent(code) + '/move', {delta});
        await loadPlans();
      } catch (e) {
        uiAlert(t('Не удалось изменить порядок. Обновите список: порядок мог измениться частично.'));
        await loadPlans().catch(() => {});
      }
    };
    box.append(b);
  }
  return box;
});
on('plans-loaded', () => {
  const rows = [...planItems.querySelectorAll('.plan-row')];
  rows.forEach((row, idx) => {
    const [up, down] = row.querySelectorAll('.move button');
    if (up) up.disabled = idx === 0;
    if (down) down.disabled = idx === rows.length - 1;
  });
});

// Доступность тарифа: режим, ссылка, список допущенных.
const planAccessCard = h('section', {class: 'card', hidden: true});
async function openPlanAccess(code) {
  const d = await request('/api/admin/plans/' + encodeURIComponent(code) + '/access');
  planAccessCard.replaceChildren(planPanelHeader(planAccessCard, t('Доступность тарифа ') + code));
  planAccessCard.hidden = false;
  const mode = h('select', {'aria-label': t('Режим')});
  for (const [v, label] of [['all', 'Для всех'], ['new', 'Для новых'], ['existing', 'Для действующих подписчиков'], ['list', 'По списку'], ['link', 'По ссылке']]) mode.append(option(v, t(label)));
  mode.value = d.mode;
  const modeSave = button(t('Изменить режим'), async () => {
    const leaving = d.mode === 'list' && mode.value !== 'list' && (d.items || []).length > 0;
    if (leaving && !await uiConfirm(t('Смена режима удалит список из ') + d.items.length + t(' допущенных пользователей. Продолжить?'), {danger: true})) return;
    try {
      const result = await request('/api/admin/plans/' + encodeURIComponent(code) + '/access', {mode: mode.value, confirm: leaving});
      if (result.partial) throw Error('mode cleanup incomplete');
      await openPlanAccess(code);
      await loadPlans();
    } catch (e) {
      uiAlert(t('Не удалось изменить режим. Состояние могло измениться частично; список будет обновлён.'));
      await openPlanAccess(code).catch(() => {});
    }
  }, 'btn');
  planAccessCard.append(h('div', {class: 'inline-form'}, mode, modeSave));
  if (d.link) {
    try {
      const u = new URL(d.link);
      if (u.protocol === 'https:' || u.protocol === 'http:') planAccessCard.append(h('p', {}, h('a', {href: u.href, text: d.link, target: '_blank', rel: 'noopener noreferrer'})));
    } catch (e) {}
  }
  if (d.mode === 'link') {
    const regen = button(t('Перевыпустить ссылку'), null, 'btn sec');
    regen.onclick = async () => {
      if (!await uiConfirm(t('Старая ссылка перестанет открывать тариф. Подписки и продления не меняются. Перевыпустить?'))) return;
      regen.disabled = true;
      try {
        await request('/api/admin/plans/' + encodeURIComponent(code) + '/access/link', {confirm: true});
      } catch (e) {
        uiAlert(t('Не удалось перевыпустить ссылку.'));
        regen.disabled = false;
        return;
      }
      await openPlanAccess(code).catch(() => uiAlert(t('Ссылка перевыпущена, но экран не обновился. Откройте доступность заново.')));
    };
    planAccessCard.append(h('div', {class: 'actions'}, regen));
  }
  if (d.mode === 'list') {
    const input = h('input', {placeholder: t('Telegram ID или адрес электронной почты'), 'aria-label': t('Telegram ID или адрес электронной почты')});
    const add = button(t('Добавить'), async () => {
      try {
        await request('/api/admin/plans/' + encodeURIComponent(code) + '/access', {value: input.value, enabled: true});
        await openPlanAccess(code);
      } catch (e) {
        uiAlert(t('Не удалось добавить запись. Проверьте ID или почту.'));
      }
    }, 'btn');
    planAccessCard.append(h('div', {class: 'inline-form'}, input, add));
    const list = h('div', {class: 'list'});
    for (const value of d.items || []) {
      const del = button(t('Удалить'), async () => {
        if (!await uiConfirm(t('Удалить доступ для ') + value + '?', {ok: t('Удалить'), danger: true})) return;
        try {
          await request('/api/admin/plans/' + encodeURIComponent(code) + '/access', {value, enabled: false});
          await openPlanAccess(code);
        } catch (e) {
          uiAlert(t('Не удалось удалить доступ.'));
        }
      }, 'btn sec sm');
      list.append(h('div', {class: 'row'}, h('span', {text: value}), del));
    }
    planAccessCard.append(list);
  }
  planAccessCard.scrollIntoView({behavior: 'smooth', block: 'start'});
}
planRowAction(60, code => button(t('Доступность'), () => openPlanAccess(code).catch(() => uiAlert(t('Не удалось загрузить доступность.'))), 'btn sec sm'));

// Сквады тарифа целиком или отдельного срока.
const planSquadsCard = h('section', {class: 'card', hidden: true});
function squadChecks(container, available, selected) {
  const checks = [];
  const box = h('div', {class: 'checks'});
  for (const [id, name] of Object.entries(available || {})) {
    const c = checkbox(name, selected.includes(id));
    box.append(c.wrap);
    checks.push([id, c.input]);
  }
  container.append(box);
  return checks;
}
function squadSelect(external, value, emptyLabel) {
  const select = h('select', {}, option('', emptyLabel));
  for (const [id, name] of Object.entries(external || {})) select.append(option(id, name));
  select.value = value;
  return select;
}
let planSquadVersion = 0;
async function openPlanSquads(code, months = 0, isCurrent = () => true) {
  const version = ++planSquadVersion;
  const [plans, live] = await Promise.all([request('/api/admin/plans'), request('/api/admin/trial/squads')]);
  if (version !== planSquadVersion || !isCurrent()) return false;
  const p = plans.items.find(x => x.Code === code);
  if (!p) throw Error('plan missing');
  planSquadsCard.replaceChildren(planPanelHeader(planSquadsCard, t('Сквады тарифа ') + (p.Name || code)));
  planSquadsCard.querySelector('.ch .ib').addEventListener('click', () => { planSquadVersion++; });
  planSquadsCard.hidden = false;
  const period = h('select', {'aria-label': t('Период')});
  for (const n of [0, 1, 3, 6, 12]) period.append(option(String(n), n === 0 ? t('Тариф целиком') : n + t(' мес.')));
  period.value = String(months);
  period.onchange = () => {
    const controls = [...planSquadsCard.querySelectorAll('button,input,select')].filter(c => !c.disabled);
    for (const c of controls) c.disabled = true;
    openPlanSquads(code, Number(period.value)).catch(() => {
      if (!planSquadsCard.contains(period)) return;
      period.value = String(months);
      for (const c of controls) c.disabled = false;
      uiAlert(t('Не удалось загрузить сквады.'));
    });
  };
  planSquadsCard.append(field(t('Период'), period));
  if (!live.internal_known || !live.external_known) {
    planSquadsCard.append(muted(t('Список сквадов панели недоступен.')));
    return true;
  }
  const d = (p.Durations || []).find(x => x.months === months) || {};
  const selected = months === 0 ? p.IntSquads || [] : d.int_squads || [], ext = months === 0 ? p.ExtSquad || '' : d.ext_squad || '';
  if (months) planSquadsCard.append(muted(t('Пустой выбор наследует сквады тарифа.')));
  const checks = squadChecks(planSquadsCard, live.internal, selected);
  const select = squadSelect(live.external, ext, months ? t('Наследовать') : t('Нет'));
  planSquadsCard.append(field(t('Внешний сквад'), select));
  const gone = selected.filter(id => !(id in (live.internal || {})));
  if (ext && !(ext in (live.external || {}))) gone.push(ext);
  if (gone.length) planSquadsCard.append(muted(t('Удалённые в панели сквады будут сняты при сохранении: ') + gone.join(', ')));
  const save = button(t('Сохранить'), null, 'btn');
  save.onclick = async () => {
    save.disabled = true;
    try {
      await request('/api/admin/plans/' + encodeURIComponent(code) + '/squads', {months, internal: checks.filter(([, i]) => i.checked).map(([id]) => id), external: select.value});
      await openPlanSquads(code, months);
      toast(t('Сохранено.'));
    } catch (e) {
      uiAlert(t('Не удалось сохранить сквады. Обновите список панели.'));
      save.disabled = false;
    }
  };
  planSquadsCard.append(h('div', {class: 'actions'}, save));
  planSquadsCard.scrollIntoView({behavior: 'smooth', block: 'start'});
  return true;
}
planRowAction(70, code => button(t('Сквады'), () => openPlanSquads(code).catch(() => uiAlert(t('Не удалось загрузить сквады.'))), 'btn sec sm'));

// Доп-подписка тарифа.
const planAddSubCard = h('section', {class: 'card', hidden: true});
async function openPlanAddSub(code) {
  const plans = await request('/api/admin/plans');
  const p = plans.items.find(x => x.Code === code);
  if (!p) throw Error('plan missing');
  planAddSubCard.replaceChildren(planPanelHeader(planAddSubCard, t('Доп-подписка · ') + (p.Name || code)));
  planAddSubCard.hidden = false;
  const mode = h('select', {}, option('', t('Как в общих настройках')), option('on', t('Включена')), option('off', t('Выключена')));
  mode.value = p.AddSub || '';
  const traffic = h('input', {type: 'number', min: '0', max: '1000000', inputMode: 'numeric'});
  traffic.value = p.AddSubTrafficGB ?? '';
  planAddSubCard.append(field(t('Режим'), mode), field(t('Трафик, ГБ (пусто — как в общих; 0 — безлимит)'), traffic));
  const squadsArea = h('div');
  planAddSubCard.append(squadsArea);
  let checks = null;
  try {
    const live = await request('/api/admin/trial/squads');
    if (live.internal_known) {
      squadsArea.append(muted(t('Сквады доп-подписки (пустой список — общие настройки)')));
      checks = squadChecks(squadsArea, live.internal, p.AddSubSquads || []);
      const gone = (p.AddSubSquads || []).filter(id => !(id in (live.internal || {})));
      if (gone.length) squadsArea.append(muted(t('Удалённые в панели сквады будут сняты: ') + gone.join(', ')));
    } else squadsArea.append(muted(t('Сквады панели недоступны; сохранённый список не изменится.')));
  } catch (e) {
    squadsArea.append(muted(t('Сквады панели недоступны; сохранённый список не изменится.')));
  }
  const save = button(t('Сохранить'), null, 'btn');
  save.onclick = async () => {
    const q = {mode: mode.value, traffic: traffic.value === '' ? null : Number(traffic.value)};
    if (checks !== null) q.squads = checks.filter(([, i]) => i.checked).map(([id]) => id);
    save.disabled = true;
    try {
      await request('/api/admin/plans/' + encodeURIComponent(code) + '/addsub', q);
      await openPlanAddSub(code);
      toast(t('Сохранено.'));
    } catch (e) {
      uiAlert(t('Не удалось сохранить доп-подписку.'));
      save.disabled = false;
    }
  };
  planAddSubCard.append(h('div', {class: 'actions'}, save));
  planAddSubCard.scrollIntoView({behavior: 'smooth', block: 'start'});
}
planRowAction(80, code => button(t('Доп-подписка'), () => openPlanAddSub(code).catch(() => uiAlert(t('Не удалось загрузить настройки.'))), 'btn sec sm'));

// Трафиковый тариф: трафик, цены, реферальный трафик, пакеты.
const trafficCard = h('section', {class: 'card', hidden: true});
async function openTraffic(code) {
  const all = await request('/api/admin/plans');
  const p = all.items.find(x => x.Code === code);
  if (!p || p.Kind !== 'traffic') throw Error('plan missing');
  const tr = p.Traffic || {};
  trafficCard.replaceChildren(planPanelHeader(trafficCard, t('Трафик-тариф ') + (p.Name || code)));
  trafficCard.hidden = false;
  async function edit(action, id, value, confirm = false) {
    await request('/api/admin/plans/' + encodeURIComponent(code) + '/traffic', {action, id, value, confirm});
    await openTraffic(code);
  }
  const strategies = ['MONTH', 'WEEK', 'MONTH_ROLLING', 'DAY', 'NO_RESET'];
  const list = h('div', {class: 'list'});
  for (const [action, label, value, choices] of [
    ['gb', 'Трафик тарифа, ГБ', p.TrafficGB],
    ['price', 'Цена', tr.price || ''],
    ['stars', 'Цена Stars', tr.stars || 0],
    ['ref_gb', 'Реферальный трафик, ГБ', tr.ref_gb || 0],
    ['ref_to', 'Кому начислять: referrer, invitee, both', tr.ref_to || 'both', ['referrer', 'invitee', 'both']],
    ['addsub_strategy', 'Сброс доп-подписки: MONTH, WEEK, MONTH_ROLLING, DAY, NO_RESET', tr.addsub_strategy || 'MONTH_ROLLING', strategies],
  ]) {
    const b = button(t('Изменить'), async () => {
      const v = choices ? await uiChoose(t(label), choices.map(c => [c, c]), String(value)) : await uiPrompt(t(label), String(value));
      if (v === null) return;
      try {
        await edit(action, '', v);
      } catch (e) {
        uiAlert(t('Не удалось сохранить значение.'));
      }
    }, 'btn sec sm');
    list.append(h('div', {class: 'row'}, h('div', {class: 'row-main'}, h('span', {class: 'muted', text: t(label)}), h('b', {text: String(value)})), b));
  }
  trafficCard.append(list, text('h3', t('Пакеты трафика')));
  const packs = h('div', {class: 'list'});
  for (const pk of tr.packs || []) {
    const actions = h('div', {class: 'actions'});
    for (const [action, label, value] of [['pack_gb', 'Трафик', pk.gb], ['pack_price', 'Цена', pk.price || ''], ['pack_stars', 'Stars', pk.stars || 0]]) {
      actions.append(button(t(label), async () => {
        const v = await uiPrompt(t(label), String(value));
        if (v === null) return;
        try {
          await edit(action, pk.id, v);
        } catch (e) {
          uiAlert(t('Не удалось сохранить пакет.'));
        }
      }, 'btn sec sm'));
    }
    actions.append(button(t('Удалить'), async () => {
      if (!await uiConfirm(t('Удалить пакет ') + pk.gb + ' ГБ?', {ok: t('Удалить'), danger: true})) return;
      try {
        await edit('pack_delete', pk.id, '', true);
      } catch (e) {
        uiAlert(t('Не удалось удалить пакет.'));
      }
    }, 'btn sec sm danger-text'));
    packs.append(h('div', {class: 'row'}, h('b', {text: pk.gb + ' ГБ · ' + (pk.price || '—') + ' · ' + (pk.stars || 0) + ' Stars'}), actions));
  }
  const add = button(t('Добавить пакет'), async () => {
    const v = await uiPrompt(t('Трафик / цена / Stars, например: 10 / 150 / 50'), '');
    if (v === null) return;
    try {
      await edit('pack_add', '', v);
    } catch (e) {
      uiAlert(t('Не удалось добавить пакет. Проверьте данные и лимит пакетов.'));
    }
  }, 'btn');
  trafficCard.append(packs, h('div', {class: 'actions'}, add));
  trafficCard.scrollIntoView({behavior: 'smooth', block: 'start'});
}
planRowAction(85, (code, p) => p.Kind === 'traffic' ? button(t('Трафик и пакеты'), () => openTraffic(code).catch(() => uiAlert(t('Не удалось загрузить тариф.'))), 'btn sec sm') : null);

// Экспорт и импорт тарифа.
planRowAction(95, code => h('a', {class: 'btn sec sm', href: '/api/admin/plans/' + encodeURIComponent(code) + '/export', text: t('Экспорт')}));
{
  const planImportFile = h('input', {type: 'file', accept: '.json,application/json'});
  const planImportPreview = button(t('Проверить файл'), null, 'btn sec');
  const planImportInfo = h('div');
  plansCard.append(h('details', {class: 'group'}, text('summary', t('Импорт тарифа')), h('div', {class: 'inline-form'}, field(t('Файл тарифа (JSON)'), planImportFile), planImportPreview), planImportInfo));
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
      const r = await fetch('/api/admin/plans/import/preview', {
        method: 'POST', credentials: 'same-origin', cache: 'no-store',
        headers: {'Content-Type': 'application/json', 'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF},
        body: await file.text(),
      });
      if (!r.ok) throw Error('invalid file');
      const d = await r.json();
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
}

section({id: 'plans', group: 'sales', title: 'Тарифы', icon: 'layers', cards: [plansCard, planPricingCard, planAccessCard, planSquadsCard, planAddSubCard, trafficCard], load: reloadPlans});
