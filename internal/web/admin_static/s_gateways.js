'use strict';
// Способы оплаты: ЮKassa, Crypto Bot, Platega, Heleket, Tribute.
// Секрет не показывается: пустое поле — не менять, флажок — удалить.

// Каждый способ — сворачиваемая карточка; карточки идут в две колонки
// по очереди, чтобы раскрытая не растягивала соседнюю.
const gatewayColumns = [h('div', {class: 'col'}), h('div', {class: 'col'})];
const gatewaysStatus = statusLine();
const gatewaysCard = h('div', {}, gatewaysStatus, h('div', {class: 'cols interleave'}, ...gatewayColumns));
let gatewayCount = 0;

function gatewayForm(title) {
  const switchList = switches(), grid = fields();
  const body = h('div', {class: 'form'}, switchList, grid);
  const group = h('details', {class: 'card fold'}, h('summary', {}, h('span', {text: title}), h('span', {class: 'pill mut gw-state', text: '…'})), body);
  group.style.order = String(gatewayCount);
  gatewayColumns[gatewayCount++ % 2].append(group);
  const formFields = {};
  const add = (label, key, type) => {
    if (type === 'checkbox') {
      const box = checkbox(label);
      switchList.append(box.wrap);
      formFields[key] = box.input;
      return;
    }
    const input = h('input', {type: type || 'text'});
    if (type === 'number') input.inputMode = 'numeric';
    grid.append(field(label, input));
    formFields[key] = input;
  };
  return {group, body, grid, fields: formFields, add, pill: group.querySelector('.gw-state')};
}
function gatewaySecret(form) {
  form.add(t('Новый секрет (пусто — не менять)'), 'secret', 'password');
  form.fields.secret.autocomplete = 'new-password';
  const secretState = muted('');
  const clear = checkbox(t('Удалить сохранённый секрет'));
  const save = button(t('Сохранить'), null, 'btn');
  const actions = h('div', {class: 'actions'}, save);
  form.body.append(secretState, clear.wrap, actions);
  return {secretState, clear: clear.input, save, actions};
}
function gatewayPill(form, enabled) {
  form.pill.textContent = enabled ? t('включено') : t('выключено');
  form.pill.className = 'pill gw-state ' + (enabled ? 'good' : 'mut');
}

const gatewayForms = {};
for (const [kind, title] of [['yookassa', 'ЮKassa'], ['cryptobot', 'Crypto Bot']]) {
  const form = gatewayForm(t(title));
  const {fields, add} = form;
  add(t('Включено'), 'enabled', 'checkbox');
  if (kind === 'yookassa') {
    add(t('Shop ID'), 'identifier');
    add(t('Адрес возврата'), 'return_url');
    add(t('Валюта'), 'currency');
    add(t('Автопродление'), 'autopay', 'checkbox');
    add(t('Списывать за дней до окончания'), 'autopay_days', 'number');
    fields.autopay_days.min = '0';
    fields.autopay_days.max = '14';
  } else add(t('Актив'), 'asset');
  const {secretState, clear, save} = gatewaySecret(form);
  gatewayForms[kind] = {form, fields, secretState, clear};
  needsLoad('gateway:' + kind, save);
  save.onclick = async () => {
    if (kind === 'yookassa' && !filledNumbers(fields.autopay_days)) return;
    const q = {enabled: fields.enabled.checked};
    if (kind === 'yookassa') {
      q.identifier = fields.identifier.value;
      q.return_url = fields.return_url.value;
      q.currency = fields.currency.value;
      q.autopay = fields.autopay.checked;
      q.autopay_days = Number(fields.autopay_days.value);
    } else q.asset = fields.asset.value;
    if (clear.checked) q.secret = '';
    else if (fields.secret.value) q.secret = fields.secret.value;
    if (clear.checked && !await uiConfirm(t('Удалить сохранённый секрет ') + title + '?', {ok: t('Удалить'), danger: true})) return;
    save.disabled = true;
    await saveThenReload(async () => {
      await request('/api/admin/gateways/' + kind, q);
      fields.secret.value = '';
      clear.checked = false;
    }, () => loadGateway(kind), t('Не удалось сохранить настройки. Проверьте поля.'));
    save.disabled = false;
  };
}
const loadGateway = gatedLoad(kind => 'gateway:' + kind, async kind => {
  const d = await request('/api/admin/gateways/' + kind), g = gatewayForms[kind];
  g.fields.enabled.checked = d.enabled;
  gatewayPill(g.form, d.enabled);
  g.secretState.textContent = d.secret_set ? t('Секрет сохранён') : t('Секрет не задан');
  showSecret(g.fields.secret, d.secret_set, d.secret_hint);
  if (kind === 'yookassa') {
    g.fields.identifier.value = d.identifier;
    g.fields.return_url.value = d.return_url;
    g.fields.currency.value = d.currency;
    g.fields.autopay.checked = d.autopay;
    g.fields.autopay_days.value = d.autopay_days;
  } else g.fields.asset.value = d.asset;
});

const moreGateways = {};
for (const [kind, title] of [['platega', 'Platega'], ['heleket', 'Heleket'], ['tribute', 'Tribute']]) {
  const form = gatewayForm(t(title));
  const f = form.fields, add = form.add;
  add(t('Включено'), 'enabled', 'checkbox');
  if (kind !== 'tribute') add(t('ID мерчанта'), 'identifier');
  add(kind === 'tribute' ? t('Ссылка оплаты') : t('Адрес возврата'), 'return_url');
  if (kind === 'platega') {
    f.method = h('select', {}, option('2', t('СБП')), option('11', t('Карты')));
    form.grid.append(field(t('Метод оплаты'), f.method));
  }
  if (kind === 'heleket') {
    add(t('Валюта получения'), 'asset');
    add(t('Комиссия клиента, %'), 'subtract', 'number');
    add(t('Срок счёта, минут'), 'lifetime', 'number');
  }
  const {secretState: state, clear, save, actions} = gatewaySecret(form);
  moreGateways[kind] = {form, f, state, clear, actions, asset: ''};
  needsLoad('gateway:' + kind, save);
  save.onclick = async () => {
    if (!filledNumbers(f.method, f.subtract, f.lifetime)) return;
    const q = {enabled: f.enabled.checked, return_url: f.return_url.value};
    if (f.identifier) q.identifier = f.identifier.value;
    if (f.method) q.method = Number(f.method.value);
    if (kind === 'heleket') {
      if (f.asset.value.trim() !== moreGateways[kind].asset) q.asset = f.asset.value;
      q.subtract = Number(f.subtract.value);
      q.lifetime = Number(f.lifetime.value);
    }
    if (clear.checked) q.secret = '';
    else if (f.secret.value) q.secret = f.secret.value;
    if (clear.checked && !await uiConfirm(t('Удалить сохранённый секрет ') + title + '?', {ok: t('Удалить'), danger: true})) return;
    save.disabled = true;
    await saveThenReload(async () => {
      await request('/api/admin/gateways/' + kind, q);
      f.secret.value = '';
      clear.checked = false;
    }, () => loadMoreGateway(kind), t('Не удалось сохранить настройки. Проверьте поля и подключение провайдера.'));
    save.disabled = false;
  };
}
{
  const heleketProbe = button(t('Проверить подключение Heleket'), null, 'btn sec');
  const heleketProbeStatus = statusLine();
  moreGateways.heleket.actions.append(heleketProbe);
  moreGateways.heleket.form.body.append(heleketProbeStatus);
  heleketProbe.onclick = async () => {
    heleketProbe.disabled = true;
    heleketProbeStatus.textContent = t('Проверка сохранённых настроек…');
    try {
      const d = await request('/api/admin/gateways/heleket/probe', {});
      heleketProbeStatus.textContent = t('Подключение работает. Доступных услуг: ') + d.available + (d.currencies.length ? t(' · валюты: ') + d.currencies.join(', ') : '');
    } catch (e) {
      heleketProbeStatus.textContent = t('Не удалось проверить подключение. Проверьте сохранённые реквизиты и доступность Heleket.');
    } finally {
      heleketProbe.disabled = false;
    }
  };
}
const loadMoreGateway = gatedLoad(kind => 'gateway:' + kind, async kind => {
  const d = await request('/api/admin/gateways/' + kind), g = moreGateways[kind], f = g.f;
  f.enabled.checked = d.enabled;
  gatewayPill(g.form, d.enabled);
  f.return_url.value = d.return_url;
  g.state.textContent = d.secret_set ? t('Секрет сохранён') : t('Секрет не задан');
  showSecret(f.secret, d.secret_set, d.secret_hint);
  if (f.identifier) f.identifier.value = d.identifier;
  if (f.method) f.method.value = String(d.method === 11 || d.method === 10 ? 11 : 2);
  if (f.asset) {
    f.asset.value = d.asset;
    g.asset = d.asset;
    f.subtract.value = d.subtract;
    f.lifetime.value = d.lifetime;
  }
});

section({id: 'gateways', group: 'sales', title: 'Способы оплаты', icon: 'card', cards: [gatewaysCard], load: async () => {
  const failed = (await Promise.allSettled([loadGateway('yookassa'), loadGateway('cryptobot')])).some(r => r.status === 'rejected');
  const failedMore = (await Promise.allSettled(['platega', 'heleket', 'tribute'].map(kind => loadMoreGateway(kind)))).some(r => r.status === 'rejected');
  gatewaysStatus.textContent = failed ? t('Не удалось загрузить способы оплаты.') : failedMore ? t('Не удалось загрузить некоторые способы оплаты.') : '';
}});

{
  // ЮMoney.
  const ym = gatewayForm(t('ЮMoney'));
  const ymFields = ym.fields;
  ym.add(t('Включено'), 'enabled', 'checkbox');
  ym.add(t('Номер кошелька'), 'receiver');
  ym.add(t('Client ID'), 'client_id');
  ym.add(t('Адрес возврата'), 'return_url');
  for (const [key, label] of [['notify_secret', 'Новый секрет уведомлений'], ['token', 'Новый токен'], ['client_secret', 'Новый Client Secret']]) {
    ym.add(t(label) + t(' (пусто — не менять)'), key, 'password');
    ymFields[key].autocomplete = 'new-password';
  }
  const ymType = h('select', {}, option('AC', t('Банковская карта')), option('PC', t('Кошелёк ЮMoney')));
  ym.grid.append(field(t('Способ оплаты'), ymType));
  const ymState = muted('');
  const ymSave = button(t('Сохранить'), null, 'btn');
  const ymAuth = button(t('Получить ссылку авторизации'), null, 'btn sec');
  const ymVerify = button(t('Проверить токен'), null, 'btn sec');
  const ymAuthResult = h('div');
  ym.body.append(ymState, h('div', {class: 'actions'}, ymSave, ymAuth, ymVerify), ymAuthResult);
    let ymOriginal = {};
  const loadYooMoney = gatedLoad('loadYooMoney', async () => {
    const d = await request('/api/admin/yoomoney');
    ymOriginal = d;
    ymFields.enabled.checked = d.enabled;
    gatewayPill(ym, d.enabled);
    ymFields.receiver.value = d.receiver;
    ymFields.client_id.value = d.client_id;
    ymFields.return_url.value = d.return_url;
    ymType.value = d.pay_type;
    for (const key of ['notify_secret', 'token', 'client_secret']) showSecret(ymFields[key], d[key + '_set'], d[key + '_hint']);
    ymState.textContent = t('Секрет уведомлений: ') + (d.notify_secret_set ? t('задан') : t('нет')) + t(' · токен: ') + (d.token_set ? t('задан') : t('нет')) +
      t(' · Client Secret: ') + (d.client_secret_set ? t('задан') : t('нет'));
  });
  needsLoad('loadYooMoney', ymSave);
  ymSave.onclick = async () => {
    const q = {enabled: ymFields.enabled.checked, return_url: ymFields.return_url.value, pay_type: ymType.value};
    for (const k of ['receiver', 'client_id']) if (ymFields[k].value.trim() !== ymOriginal[k]) q[k] = ymFields[k].value;
    for (const k of ['notify_secret', 'token', 'client_secret']) if (ymFields[k].value) q[k] = ymFields[k].value;
    ymSave.disabled = true;
    await saveThenReload(async () => {
      await request('/api/admin/yoomoney', q);
      for (const k of ['notify_secret', 'token', 'client_secret']) ymFields[k].value = '';
    }, loadYooMoney, t('Настройки не сохранены. Проверьте поля, токен и совпадение кошелька.'));
    ymSave.disabled = false;
  };
  ymAuth.onclick = async () => {
    try {
      const d = await request('/api/admin/yoomoney/auth-url', {});
      const u = new URL(d.value);
      if (u.protocol !== 'https:') throw Error('HTTPS required');
      ymAuthResult.replaceChildren(h('a', {href: u.href, target: '_blank', rel: 'noopener noreferrer', text: t('Открыть авторизацию ЮMoney')}));
    } catch (e) {
      ymAuthResult.textContent = t('Не удалось создать ссылку: проверьте домен, Client ID и кошелёк.');
    }
  };
  ymVerify.onclick = async () => {
    try {
      const d = await request('/api/admin/yoomoney/verify', {});
      uiAlert(t('Токен соответствует кошельку ') + d.value);
    } catch (e) {
      uiAlert(t('Не удалось проверить токен или кошелёк не совпадает.'));
    }
  };
  extendSection('gateways', null, () => loadYooMoney().catch(() => { ymState.textContent = t('Не удалось загрузить настройки.'); }));
}

{
  // Доступность способов оплаты по местам.
  const payAccessList = h('div', {class: 'subs'});
  const payAccessCard = card('', muted(t('Настройка действует на новые счета. Stars доступны только в Telegram.')), payAccessList);
  async function loadPayAccess() {
    const parts = [];
    for (const [place, label] of [['tg', 'Telegram и мини-приложение'], ['web', 'Сайт']]) {
      const list = h('div', {class: 'list'});
      parts.push(h('div', {}, text('h3', t(label)), list));
      const data = await request('/api/admin/pay-access?place=' + place);
      if (!data.items.length) list.append(muted(t('Нет включённых способов оплаты.')));
      for (const item of data.items) {
        const toggle = button(item.enabled ? t('Выключить') : t('Включить'), null, 'btn sec sm');
        toggle.onclick = async () => {
          toggle.disabled = true;
          try {
            await request('/api/admin/pay-access', {place, method: item.method, enabled: !item.enabled});
            await loadPayAccess();
          } catch (e) {
            uiAlert(t('Не удалось сохранить доступность.'));
            toggle.disabled = false;
          }
        };
        list.append(h('div', {class: 'row'}, h('div', {class: 'row-main'}, h('b', {text: item.method}),
          h('span', {class: item.enabled ? 'pill good' : 'pill mut', text: item.enabled ? t('доступен') : t('скрыт')})), toggle));
      }
    }
    payAccessList.replaceChildren(...parts);
  }
  section({id: 'pay-access', group: 'sales', title: 'Доступность оплаты', icon: 'eye', cards: [payAccessCard],
    load: () => loadPayAccess().catch(() => { payAccessList.textContent = t('Не удалось загрузить доступность оплаты.'); })});
}

{
  // Подписки Tribute и тарифы.
  const tributeLinksList = h('div', {class: 'list'});
  const tributePlan = h('select');
  const tributeSub = h('input', {inputMode: 'numeric'});
  const tributeURL = h('input', {placeholder: t('Ссылка оплаты тарифа')});
  const tributeBind = button(t('Привязать подписку'), null, 'btn');
  const tributeSetURL = button(t('Сохранить ссылку'), null, 'btn sec');
  const tributeSubsRefresh = button(t('Получить подписки Tribute'), null, 'btn sec');
  const tributeSubsSelect = h('select');
  const tributeInfo = statusLine();
  const tributeCard = group(t('Подписки Tribute и тарифы'),
    t('После отвязки прежние подписки продолжают выдавать тариф. Удаляйте привязку только если это больше не нужно.'),
    tributeLinksList, h('div', {class: 'sub'}, field(t('Тариф'), tributePlan), h('div', {class: 'inline-form'}, field(t('Выберите подписку'), tributeSubsSelect), tributeSubsRefresh),
      h('div', {class: 'inline-form'}, field(t('ID подписки Tribute'), tributeSub), tributeBind), h('div', {class: 'inline-form'}, field(t('Ссылка оплаты Tribute'), tributeURL), tributeSetURL)), tributeInfo);
  async function tributeAction(action, plan, value) {
    await request('/api/admin/tribute/links', {action, plan, value, confirm: true});
    await loadTributeLinks();
  }
  async function loadTributeLinks() {
    const [links, plans] = await Promise.all([request('/api/admin/tribute/links'), request('/api/admin/plans')]);
    tributeLinksList.replaceChildren();
    const selected = tributePlan.value;
    tributePlan.replaceChildren();
    if (!(plans.items || []).some(p => p.Code === 'base')) tributePlan.append(option('base', t('Базовый')));
    for (const p of plans.items || []) {
      if (p.Kind === 'traffic') continue;
      tributePlan.append(option(p.Code, p.Name || p.Code));
    }
    if (selected) tributePlan.value = selected;
    for (const l of links.items || []) {
      const actions = h('div', {class: 'actions'});
      if (!l.old) {
        actions.append(button(t('Отвязать'), async () => {
          if (!await uiConfirm(t('Отвязать текущую подписку? Прежние подписчики сохранят тариф.'))) return;
          try {
            await tributeAction('unbind', l.plan, '');
          } catch (e) {
            tributeInfo.textContent = t('Не удалось отвязать подписку.');
          }
        }, 'btn sec sm'));
      }
      if (l.sub_id !== '0') {
        actions.append(button(t('Забыть'), async () => {
          if (!await uiConfirm(t('Удалить привязку подписки #') + l.sub_id + t('? Её продления больше не будут обрабатываться по этой привязке.'), {danger: true})) return;
          try {
            await tributeAction('forget', l.plan, l.sub_id);
          } catch (e) {
            tributeInfo.textContent = t('Не удалось удалить привязку.');
          }
        }, 'btn sec sm danger-text'));
      }
      tributeLinksList.append(h('div', {class: 'row'}, h('span', {text: l.plan + ' · ' + (l.sub_id === '0' ? t('без ID') : '#' + l.sub_id) + ' · ' + (l.name || '') + ' · ' +
        (l.old ? t('прежняя') : t('текущая')) + (l.url ? t(' · ссылка задана') : '')}), actions));
    }
    if (!(links.items || []).length) tributeLinksList.append(muted(t('Привязок нет.')));
  }
  tributeBind.onclick = async () => {
    const id = tributeSub.value.trim();
    if (!/^[0-9]+$/.test(id) || !tributePlan.value) {
      tributeInfo.textContent = t('Выберите тариф и введите ID подписки.');
      return;
    }
    if (!await uiConfirm(t('Привязать подписку #') + id + t(' к тарифу ') + tributePlan.value + '?')) return;
    tributeBind.disabled = true;
    try {
      await tributeAction('bind', tributePlan.value, id);
      tributeInfo.textContent = t('Подписка привязана.');
    } catch (e) {
      tributeInfo.textContent = t('Не удалось привязать подписку. Проверьте тариф и существующие привязки.');
    } finally {
      tributeBind.disabled = false;
    }
  };
  tributeSetURL.onclick = async () => {
    if (!tributePlan.value) return;
    try {
      await tributeAction('url', tributePlan.value, tributeURL.value);
      tributeInfo.textContent = t('Ссылка сохранена.');
    } catch (e) {
      tributeInfo.textContent = t('Не удалось сохранить ссылку.');
    }
  };
  tributeSubsRefresh.onclick = async () => {
    tributeSubsRefresh.disabled = true;
    try {
      const d = await request('/api/admin/tribute/subscriptions');
      tributeSubsSelect.replaceChildren(option('', t('Выберите подписку')));
      for (const s of d.items || []) tributeSubsSelect.append(option(s.id, (s.name || '#' + s.id) + ' · ' + (s.periods || []).join(', ')));
      tributeInfo.textContent = (d.items || []).length ? t('Выберите подписку и подтвердите привязку.') : t('Подписок не найдено.');
    } catch (e) {
      tributeInfo.textContent = t('Не удалось получить подписки. Можно ввести ID вручную.');
    } finally {
      tributeSubsRefresh.disabled = false;
    }
  };
  tributeSubsSelect.onchange = () => { if (tributeSubsSelect.value) tributeSub.value = tributeSubsSelect.value; };

  // Telegram Stars.
  const starsEnabled = checkbox(t('Включить Telegram Stars'));
  const starsSave = button(t('Сохранить'), null, 'btn');
  const starsStatus = statusLine();
  const starsCard = group(t('Telegram Stars'), t('Цены Stars задаются в настройках сроков тарифа.'), starsEnabled.wrap, starsStatus, h('div', {class: 'actions'}, starsSave));
  const loadStars = gatedLoad('loadStars', async () => {
    const d = await request('/api/admin/stars');
    starsEnabled.input.checked = d.enabled;
  });
  needsLoad('loadStars', starsSave);
  starsSave.onclick = async () => {
    starsSave.disabled = true;
    try {
      await request('/api/admin/stars', {enabled: starsEnabled.input.checked});
    } catch (e) {
      starsStatus.textContent = t('Не удалось сохранить настройку.');
      starsSave.disabled = false;
      return;
    }
    try {
      await loadStars();
      starsStatus.textContent = t('Настройка сохранена.');
    } catch (_) {
      starsStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      starsSave.disabled = false;
    }
  };
  // Возвраты Stars.
  const refreshStarsRefunds = button(t('Обновить возвраты'), null, 'btn sec sm');
  const starsRefundList = h('div', {class: 'list'});
  const starsRefundStatus = statusLine();
  const starsRefundPanel = h('details', {class: 'group'}, text('summary', t('Возвраты Stars')), h('div', {class: 'actions'}, starsRefundStatus, h('span', {class: 'sp'}), refreshStarsRefunds), starsRefundList);
  starsCard.insertBefore(starsRefundPanel, starsStatus);
  async function loadStarsRefunds() {
    refreshStarsRefunds.disabled = true;
    starsRefundList.replaceChildren();
    starsRefundStatus.textContent = t('Загрузка…');
    try {
      const {items} = await request('/api/admin/stars/refunds');
      starsRefundStatus.textContent = items.length ? '' : t('Нет открытых предложений возврата.');
      for (const item of items) {
        const row = h('div', {class: 'row'}, h('span', {text: item.amount + t(' Stars · ID ') + item.user_id + t(' · платёж ') + item.charge_id}));
        if (item.uncertain) {
          row.append(h('p', {class: 'warn-text', text: t('Результат возврата не подтверждён. Проверьте журнал платежей и Telegram.')}));
        } else {
          const refund = button(t('Вернуть ') + item.amount + ' Stars', null, 'btn sm danger');
          refund.onclick = async () => {
            if (!await uiConfirm(t('Вернуть ') + item.amount + t(' Stars пользователю ') + item.user_id + t('? Возврат полный и необратимый.'), {ok: t('Вернуть'), danger: true})) return;
            refund.disabled = true;
            let confirmed = false;
            try {
              await request('/api/admin/stars/refunds', {user_id: item.user_id, charge_id: item.charge_id, amount: item.amount, confirm: true});
              confirmed = true;
            } catch (_) {
              // Список обновится и покажет, нужна ли проверка в Telegram.
            }
            await loadStarsRefunds();
            starsRefundStatus.textContent = confirmed ? t('Возврат подтверждён.') : t('Возврат не подтверждён. Проверьте состояние платежа.');
          };
          row.append(refund);
        }
        starsRefundList.append(row);
      }
    } catch (_) {
      starsRefundStatus.textContent = t('Не удалось загрузить возвраты.');
    } finally {
      refreshStarsRefunds.disabled = false;
    }
  }
  refreshStarsRefunds.onclick = loadStarsRefunds;
  starsRefundPanel.ontoggle = () => { if (starsRefundPanel.open) loadStarsRefunds(); };
  extendSection('gateways', columns([starsCard], [tributeCard]), () => loadStars().catch(() => { starsStatus.textContent = t('Не удалось загрузить настройку.'); }));
  extendSection('gateways', null, () => loadTributeLinks().catch(() => { tributeInfo.textContent = t('Не удалось загрузить привязки.'); }));
}
