'use strict';
// Платежи: поиск по пользователю или внешнему номеру, карточка платежа,
// повторная отправка подтверждения и данных подписки, история в карточке пользователя.

function paymentStatusLabel(status) {
  return {paid: t('Оплачен'), rejected: t('Отклонён'), refunded: t('Возвращён')}[status] || status;
}
function paymentStatusPill(status) {
  return h('span', {class: 'pill ' + ({paid: 'good', rejected: 'bad', refunded: 'warn'}[status] || 'mut'), text: paymentStatusLabel(status)});
}
function createResendSubscriptionButton(payment) {
  const b = button(t('Повторно отправить данные подписки'), null, 'btn sec sm');
  b.onclick = async () => {
    if (!await uiConfirm(t('Отправить пользователю текущие данные активной подписки? Платёж и срок не изменятся.'), {ok: t('Отправить')})) return;
    b.disabled = true;
    try {
      await request('/api/admin/payments/' + encodeURIComponent(payment.id) + '/resend-subscription', {confirm: true});
      uiAlert(t('Сообщение передано в Telegram.'));
    } catch (e) {
      uiAlert(t('Не удалось отправить сообщение. Действие доступно для оплаты подписки с активной подпиской и Telegram-чатом. Проверьте состояние перед повтором.'));
    } finally {
      b.disabled = false;
    }
  };
  return b;
}
function createResendReceiptButton(payment) {
  const b = button(t('Повторно отправить подтверждение платежа'), null, 'btn sec sm');
  b.onclick = async () => {
    if (!await uiConfirm(t('Отправить пользователю повторное подтверждение записанного платежа? Повторного начисления не будет.'), {ok: t('Отправить')})) return;
    b.disabled = true;
    try {
      await request('/api/admin/payments/' + encodeURIComponent(payment.id) + '/resend-receipt', {confirm: true});
      uiAlert(t('Сообщение передано в Telegram.'));
    } catch (e) {
      uiAlert(t('Результат отправки не подтверждён. Проверьте чат пользователя перед повтором.'));
    } finally {
      b.disabled = false;
    }
  };
  return b;
}
// Карточка платежа раскрывается под строкой.
function paymentDetailButton(payment, row) {
  const details = button(t('Карточка'), null, 'btn sec sm');
  let box;
  details.onclick = async () => {
    if (box?.isConnected) {
      box.remove();
      return;
    }
    details.disabled = true;
    try {
      const data = await request('/api/admin/payments/' + encodeURIComponent(payment.id));
      if (!row.isConnected) return;
      box = h('div', {class: 'pay-detail', tabIndex: -1});
      box.append(text('h3', t('Платёж ') + data.id));
      const kv = h('dl', {class: 'kv'});
      for (const [label, value] of [['Тип', payKindName(data.kind)], ['Пользователь', personLink(data.user)], ['Дата', dateTime(data.created_at)], ['Статус', paymentStatusLabel(data.status)],
        ['Способ', methodName(data.method)], ['Сумма', data.amount], ['Срок', data.term], ['Тариф', data.plan_name], ['Сброс трафика', data.snapshot?.strategy && strategyName(data.snapshot.strategy)],
        ['Комментарий', data.comment], ['Внешний номер', data.external_id]]) {
        if (value !== undefined && value !== null && value !== '') kv.append(h('dt', {text: t(label)}), h('dd', {}, value instanceof Node ? value : String(value)));
      }
      box.append(kv);
      for (const line of data.terms || []) box.append(text('p', line));
      const actions = h('div', {class: 'actions'});
      if (data.can_resend_receipt) actions.append(createResendReceiptButton(data));
      if (data.can_resend_subscription) actions.append(createResendSubscriptionButton(data));
      actions.append(button(t('Закрыть'), () => { box.remove(); details.focus(); }, 'btn sec sm'));
      box.append(actions);
      row.after(box);
      box.focus({preventScroll: true});
    } catch (_) {
      if (row.isConnected) uiAlert(t('Не удалось открыть платёж.'));
    } finally {
      details.disabled = false;
    }
  };
  return details;
}
// sub — подпись строки: текст или элементы (имя плательщика ссылкой). Вид
// записи и тариф дописываются в подпись сами.
function paymentRow(payment, main, ...sub) {
  const what = [payKindName(payment.kind), payment.plan_name].filter(Boolean).join(' · ');
  const row = h('div', {class: 'row pay-row'},
    h('div', {class: 'row-main'}, h('b', {text: main}), what ? h('span', {class: 'pay-what', text: what}) : null, h('span', {class: 'muted'}, ...sub)),
    h('div', {class: 'row-side'}, paymentStatusPill(payment.status)));
  row.append(paymentDetailButton(payment, row));
  return row;
}

{
  const paymentItems = h('div', {class: 'list'});
  const payPages = pager(() => loadPayments());
  const paymentUser = h('input', {type: 'search', autocomplete: 'off'});
  const paymentSearchMode = h('select', {'aria-label': t('Тип поиска')}, option('user_id', t('Пользователь')), option('external_id', t('Внешний номер')));
  const paymentSearch = h('form', {class: 'toolbar'}, paymentSearchMode, h('label', {class: 'search'}, icon('search'), paymentUser), h('button', {class: 'btn', type: 'submit', text: t('Найти')}));
  const paymentMatches = h('div', {'aria-live': 'polite'});
  // Отбор списка: статус, способ, вид, даты (по Москве).
  const payStatus = h('select', {'aria-label': t('Статус')}, option('', t('Любой статус')), option('paid', t('Оплачен')), option('rejected', t('Отклонён')), option('refunded', t('Возвращён')));
  const payMethod = h('select', {'aria-label': t('Способ')}, option('', t('Любой способ')),
    ...['p2p', 'yookassa', 'stars', 'cryptobot', 'platega', 'heleket', 'yoomoney', 'tribute', 'balance', 'grant', 'trial'].map(m => option(m, methodName(m))));
  const payKind = h('select', {'aria-label': t('Вид')}, option('', t('Любой вид')),
    ...['subscription', 'topup', 'balance', 'pack', 'pack_refund', 'grant', 'trial'].map(k => option(k, payKindName(k))));
  const payFrom = h('input', {type: 'date', 'aria-label': t('С даты')});
  const payTo = h('input', {type: 'date', 'aria-label': t('По дату')});
  const payReset = button(t('Сбросить отбор'), null, 'btn sec sm');
  const payNote = h('p', {class: 'muted', hidden: true});
  const payFilters = h('details', {class: 'group pay-filters'}, text('summary', t('Отбор')),
    h('div', {class: 'filters'}, payStatus, payMethod, payKind, field(t('С даты'), payFrom), field(t('По дату'), payTo), payReset),
    muted(t('Даты — по московскому времени.')));
  const paymentCard = card(paymentSearch, payFilters, paymentMatches, payNote, paymentItems, payPages.el);
  const filterQuery = () => [['status', payStatus.value], ['method', payMethod.value], ['kind', payKind.value], ['from', payFrom.value], ['to', payTo.value]]
    .filter(([, value]) => value).map(([key, value]) => '&' + key + '=' + encodeURIComponent(value)).join('');
  const refilter = () => {
    payPages.page = 0;
    loadPayments();
  };
  for (const input of [payStatus, payMethod, payKind, payFrom, payTo]) input.onchange = refilter;
  payReset.onclick = () => {
    for (const input of [payStatus, payMethod, payKind, payFrom, payTo]) input.value = '';
    refilter();
  };
  let paymentUserID = '', paymentQueryMode = 'user_id';
  const paymentSeq = sequence();
  let paymentLookup = sequence()();
  const nextLookup = sequence();
  function clearPaymentMatches() {
    paymentLookup = nextLookup();
    paymentMatches.replaceChildren();
  }
  function updatePaymentSearchMode() {
    clearPaymentMatches();
    paymentUser.placeholder = paymentSearchMode.value === 'user_id' ? t('Имя, @username, почта или ID') : t('Внешний номер');
    paymentUser.setAttribute('aria-label', paymentUser.placeholder);
  }
  updatePaymentSearchMode();
  paymentSearchMode.onchange = updatePaymentSearchMode;
  paymentUser.oninput = clearPaymentMatches;
  function applyPaymentSearch(mode, value) {
    clearPaymentMatches();
    paymentQueryMode = mode;
    paymentUserID = value;
    payPages.page = 0;
    return loadPayments();
  }
  async function lookupPaymentUsers(query, page) {
    const current = paymentLookup = nextLookup();
    paymentMatches.textContent = t('Поиск пользователей…');
    let data;
    try {
      data = await request('/api/admin/users?query=' + encodeURIComponent(query) + '&page=' + page);
    } catch (_) {
      if (current()) paymentMatches.textContent = t('Не удалось найти пользователей.');
      return;
    }
    if (!current()) return;
    const choose = user => {
      if (!current()) return;
      paymentUser.value = user.id;
      applyPaymentSearch('user_id', user.id);
    };
    const users = data.items || [];
    if (users.length === 1 && data.total === 1) {
      choose(users[0]);
      return;
    }
    paymentMatches.replaceChildren();
    if (users.length === 0) {
      paymentMatches.textContent = t('Пользователи не найдены');
      return;
    }
    paymentMatches.append(muted(t('Выберите пользователя для просмотра платежей.')));
    const list = h('div', {class: 'chips-list'});
    for (const user of users) {
      list.append(button(personName(user) + ' · ' + personNote(user), () => choose(user), 'btn sec sm'));
    }
    paymentMatches.append(list);
    if (page > 0 || (page + 1) * 20 < data.total) {
      const pages = pager(() => lookupPaymentUsers(query, pages.page));
      pages.page = page;
      pages.show(page, data.total);
      paymentMatches.append(pages.el);
    }
  }
  paymentSearch.onsubmit = event => {
    event.preventDefault();
    const value = paymentUser.value.trim();
    const mode = paymentSearchMode.value;
    const lookup = mode === 'user_id' && value !== '' && !/^-?[0-9]+$/.test(value);
    if (new TextEncoder().encode(value).length > (lookup ? 200 : 256)) {
      uiAlert(t('Запрос слишком длинный.'));
      return;
    }
    if (lookup) return lookupPaymentUsers(value, 0);
    return applyPaymentSearch(mode, value);
  };
  async function loadPayments() {
    const current = paymentSeq();
    const page = payPages.page;
    const external = paymentUserID && paymentQueryMode === 'external_id';
    const query = (paymentUserID ? '&' + paymentQueryMode + '=' + encodeURIComponent(paymentUserID) : '') + (external ? '' : filterQuery());
    if (payFrom.value && payTo.value && payFrom.value > payTo.value) {
      paymentItems.textContent = t('Укажите корректный период.');
      return;
    }
    payFilters.classList.toggle('on', !external && filterQuery() !== '');
    payPages.busy();
    let data;
    try {
      data = await request('/api/admin/payments?page=' + page + query);
    } catch (_) {
      if (current()) {
        paymentItems.textContent = t('Не удалось загрузить платежи.');
        payPages.fail(page);
      }
      return;
    }
    if (!current()) return;
    paymentItems.replaceChildren();
    for (const payment of data.items || []) {
      paymentItems.append(paymentRow(payment, (payment.amount || '—') + ' · ' + methodName(payment.method), personLink(payment.user), ' · ' + dateTime(payment.created_at)));
    }
    if (!data.items.length) paymentItems.append(muted(t('Платежей нет')));
    payNote.hidden = !data.truncated;
    payNote.textContent = data.truncated ? t('Отбор по виду и датам просмотрел последние 20 000 платежей: более старые не показаны.') : '';
    payPages.show(page, data.total);
  }

  // Журнал платежей: поиск, выгрузка CSV, сводка ошибок.
  const payLogQuery = h('input', {type: 'search', maxLength: 256, placeholder: t('Telegram ID или внешний номер платежа'), 'aria-label': t('Запрос в журнале платежей')});
  const payLogSubmit = h('button', {class: 'btn', type: 'submit', text: t('Искать в журнале')});
  const payLogResults = h('div', {class: 'log'});
  const payLogDownload = button(t('Скачать журнал CSV'), null, 'btn sec');
  const payLogDownloadStatus = statusLine();
  const payLogForm = h('form', {class: 'toolbar'}, h('label', {class: 'search'}, icon('search'), payLogQuery), payLogSubmit);
  payLogForm.onsubmit = async e => {
    e.preventDefault();
    const query = payLogQuery.value.trim();
    if (!query) return;
    payLogSubmit.disabled = true;
    payLogResults.textContent = t('Загрузка…');
    try {
      const d = await request('/api/admin/payment-log?query=' + encodeURIComponent(query));
      payLogResults.replaceChildren(text('p', t('Найдено записей: ') + d.items.length + (d.limit_reached ? t(' (показаны первые 2000)') : '')));
      for (const item of d.items) {
        payLogResults.append(h('div', {class: 'log-row'}, h('span', {class: 'mono', text: dateTime(item.created_at)}), h('b', {text: methodName(item.method) + ' · ' + payStageName(item.stage), title: item.stage}),
          h('span', {class: 'muted', text: t('ID: ') + item.user_id + ' · ' + item.external_id + ' · ' + item.detail})));
      }
    } catch (e) {
      payLogResults.textContent = t('Не удалось загрузить журнал.');
    } finally {
      payLogSubmit.disabled = false;
    }
  };
  async function downloadPaymentReport(path, filename) {
    const response = await downloadPost(path, filename);
    return {rows: Number(response.headers.get('X-Log-Rows')), total: Number(response.headers.get('X-Log-Total'))};
  }
  payLogDownload.onclick = async () => {
    payLogDownload.disabled = true;
    payLogDownloadStatus.textContent = t('Подготовка журнала…');
    try {
      const {rows, total} = await downloadPaymentReport('/api/admin/payment-log/export', 'payments_log.csv');
      payLogDownloadStatus.textContent = rows < total ? t('В файл выгружено ') + rows + t(' записей из ') + total + '.' : t('Журнал подготовлен к скачиванию.');
    } catch (_) {
      payLogDownloadStatus.textContent = t('Не удалось скачать журнал платежей.');
    } finally {
      payLogDownload.disabled = false;
    }
  };
  const payErrorsRefresh = button(t('Обновить сводку'), null, 'btn sec sm');
  const payErrorsStatus = statusLine();
  const payErrorsList = h('ul');
  const payErrorsPeriod = h('select', {}, option('1', t('Последние сутки')), option('7', t('Последние 7 дней')), option('0', t('Всё время')));
  payErrorsPeriod.value = '7';
  const payErrorsDownload = button(t('Скачать отчёт TXT'), null, 'btn sec');
  const payErrorsDownloadStatus = statusLine();
  const payErrorsPanel = h('details', {class: 'group'}, text('summary', t('Ошибки платежей')), h('div', {class: 'actions'}, payErrorsStatus, h('span', {class: 'sp'}), payErrorsRefresh), payErrorsList,
    h('div', {class: 'inline-form'}, field(t('Период отчёта'), payErrorsPeriod), payErrorsDownload), payErrorsDownloadStatus);
  async function loadPaymentErrors() {
    if (payErrorsRefresh.disabled) return;
    payErrorsRefresh.disabled = true;
    payErrorsStatus.textContent = t('Загрузка…');
    payErrorsList.replaceChildren();
    try {
      const {days, total, rows, items} = await request('/api/admin/payment-log/errors');
      payErrorsStatus.textContent = t('Ошибок за последние ') + days + t(' дней: ') + total + '.' + (rows < total ? t(' Сводка составлена по ') + rows + t(' из ') + total + t(' записей.') : '');
      for (const {method, stage, count} of items) payErrorsList.append(h('li', {title: stage, text: methodName(method) + ' · ' + payStageName(stage) + ' · ' + count}));
    } catch (_) {
      payErrorsStatus.textContent = t('Не удалось загрузить сводку по ошибкам платежей.');
    } finally {
      payErrorsRefresh.disabled = false;
    }
  }
  payErrorsRefresh.onclick = loadPaymentErrors;
  payErrorsPanel.ontoggle = () => { if (payErrorsPanel.open) loadPaymentErrors(); };
  payErrorsDownload.onclick = async () => {
    payErrorsDownload.disabled = payErrorsPeriod.disabled = true;
    payErrorsDownloadStatus.textContent = t('Подготовка отчёта…');
    try {
      const {rows, total} = await downloadPaymentReport('/api/admin/payment-log/errors/export?days=' + encodeURIComponent(payErrorsPeriod.value), 'payment_errors.log');
      payErrorsDownloadStatus.textContent = rows < total ? t('В отчёт включено ') + rows + t(' из ') + total + t(' записей.') : t('Записей в отчёте: ') + total + '.';
    } catch (_) {
      payErrorsDownloadStatus.textContent = t('Не удалось скачать отчёт об ошибках платежей.');
    } finally {
      payErrorsDownload.disabled = payErrorsPeriod.disabled = false;
    }
  };
  const payLogCard = toolGroup(t('Журнал платежей'), null, [payLogDownload], payLogForm, payLogDownloadStatus, payLogResults, payErrorsPanel);
  section({id: 'payments', group: 'sales', title: 'Платежи', icon: 'receipt', cards: [paymentCard, payLogCard], load: loadPayments});
}

{
  // Мой налог.
  const taxEnabled = checkbox(t('Автоматически регистрировать доход'));
  const taxLogin = h('input'), taxName = h('input');
  const taxPass = h('input', {type: 'password', autocomplete: 'new-password'});
  const taxInfo = statusLine();
  const taxSave = button(t('Сохранить'), null, 'btn');
  const taxCard = card(taxEnabled.wrap, fields(field(t('Логин'), taxLogin), field(t('Новый пароль'), taxPass), field(t('Название услуги'), taxName)), taxInfo, h('div', {class: 'actions'}, taxSave));
  const loadTax = gatedLoad('loadTax', async () => {
    const d = await request('/api/admin/moynalog');
    taxEnabled.input.checked = d.enabled;
    taxLogin.value = d.login;
    taxName.value = d.service_name;
    taxInfo.textContent = d.password_set ? t('Пароль задан.') : t('Пароль не задан.');
    showSecret(taxPass, d.password_set);
  });
  needsLoad('loadTax', taxSave);
  taxSave.onclick = async () => {
    const q = {enabled: taxEnabled.input.checked, login: taxLogin.value, service_name: taxName.value};
    if (taxPass.value) q.password = taxPass.value;
    taxPass.value = '';
    await saveThenReload({button: taxSave, status: taxInfo, save: () => request('/api/admin/moynalog', q), reload: loadTax,
      fail: t('Не удалось сохранить настройки.'), done: t('Настройки сохранены.')});
  };
  section({id: 'tax', group: 'sales', title: 'Мой налог', icon: 'doc', cards: [taxCard],
    load: () => loadTax().catch(() => { taxInfo.textContent = t('Не удалось загрузить настройки.'); })});
}
