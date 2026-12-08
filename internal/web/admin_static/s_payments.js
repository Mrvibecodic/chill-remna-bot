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
      const kinds = {subscription: t('Подписка'), topup: t('Пополнение баланса'), trial: t('Пробный период'), grant: t('Выдано администратором'),
        balance: t('Покупка с баланса'), pack: t('Пакет трафика'), pack_refund: t('Возврат за пакет на баланс')};
      const kv = h('dl', {class: 'kv'});
      for (const [label, value] of [['Тип', kinds[data.kind] || data.kind], ['Пользователь', data.user_id], ['Дата', data.created_at], ['Статус', paymentStatusLabel(data.status)],
        ['Способ', data.method], ['Сумма', data.amount], ['Срок', data.term], ['Тариф', data.plan_name], ['Стратегия', data.snapshot?.strategy],
        ['Комментарий', data.comment], ['Внешний номер', data.external_id]]) {
        if (value !== undefined && value !== null && value !== '') kv.append(h('dt', {text: t(label)}), h('dd', {text: String(value)}));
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
function paymentRow(payment, main, sub) {
  const row = h('div', {class: 'row pay-row'},
    h('div', {class: 'row-main'}, h('b', {text: main}), h('span', {class: 'muted', text: sub})),
    h('div', {class: 'row-side'}, paymentStatusPill(payment.status)));
  row.append(paymentDetailButton(payment, row));
  return row;
}

{
  const paymentItems = h('div', {class: 'list'});
  const payPrev = button(t('Назад'), null, 'btn sec sm'), payNext = button(t('Вперёд'), null, 'btn sec sm');
  const payPage = h('span');
  const paymentUser = h('input', {type: 'search', autocomplete: 'off'});
  const paymentSearchMode = h('select', {'aria-label': t('Тип поиска')}, option('user_id', t('Пользователь')), option('external_id', t('Внешний номер')));
  const paymentSearch = h('form', {class: 'toolbar'}, paymentSearchMode, h('label', {class: 'search'}, icon('search'), paymentUser), h('button', {class: 'btn', type: 'submit', text: t('Найти')}));
  const paymentMatches = h('div', {'aria-live': 'polite'});
  const paymentCard = card('', paymentSearch, paymentMatches, paymentItems, h('div', {class: 'pager'}, payPage, h('div', {class: 'pager-buttons'}, payPrev, payNext)));
  let paymentPage = 0, paymentUserID = '', paymentQueryMode = 'user_id';
  const paymentSeq = sequence();
  let paymentLookup = sequence()();
  const nextLookup = sequence();
  function clearPaymentMatches() {
    paymentLookup = nextLookup();
    paymentMatches.replaceChildren();
  }
  function updatePaymentSearchMode() {
    clearPaymentMatches();
    paymentUser.placeholder = paymentSearchMode.value === 'user_id' ? t('Имя, @username или Telegram ID') : t('Внешний номер');
    paymentUser.setAttribute('aria-label', paymentUser.placeholder);
  }
  updatePaymentSearchMode();
  paymentSearchMode.onchange = updatePaymentSearchMode;
  paymentUser.oninput = clearPaymentMatches;
  function applyPaymentSearch(mode, value) {
    clearPaymentMatches();
    paymentQueryMode = mode;
    paymentUserID = value;
    paymentPage = 0;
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
      const label = [user.name, user.username ? '@' + user.username : '', user.id].filter(Boolean).join(' · ');
      list.append(button(label, () => choose(user), 'btn sec sm'));
    }
    paymentMatches.append(list);
    if (page > 0 || (page + 1) * 20 < data.total) {
      const previous = button(t('Назад'), () => lookupPaymentUsers(query, page - 1), 'btn sec sm');
      const next = button(t('Вперёд'), () => lookupPaymentUsers(query, page + 1), 'btn sec sm');
      previous.disabled = page === 0;
      next.disabled = (page + 1) * 20 >= data.total;
      paymentMatches.append(h('div', {class: 'pager'}, h('span', {text: t('Страница ') + (page + 1) + t(' · всего ') + data.total}), h('div', {class: 'pager-buttons'}, previous, next)));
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
    const page = paymentPage;
    const query = paymentUserID ? '&' + paymentQueryMode + '=' + encodeURIComponent(paymentUserID) : '';
    payPrev.disabled = payNext.disabled = true;
    let data;
    try {
      data = await request('/api/admin/payments?page=' + page + query);
    } catch (_) {
      if (current()) {
        paymentItems.textContent = t('Не удалось загрузить платежи.');
        payPrev.disabled = page === 0;
      }
      return;
    }
    if (!current()) return;
    paymentItems.replaceChildren();
    for (const payment of data.items || []) {
      paymentItems.append(paymentRow(payment, payment.amount + ' · ' + payment.method, t('Пользователь ') + payment.user_id + ' · ' + payment.created_at));
    }
    if (!data.items.length) paymentItems.append(muted(t('Платежей нет')));
    payPage.textContent = t('Страница ') + (page + 1) + t(' · всего ') + data.total;
    payPrev.disabled = page === 0;
    payNext.disabled = (page + 1) * 20 >= data.total;
  }
  payPrev.onclick = () => { if (paymentPage > 0) { paymentPage--; loadPayments(); } };
  payNext.onclick = () => { paymentPage++; loadPayments(); };
  section({id: 'payments', group: 'sales', title: 'Платежи', icon: 'receipt', cards: [paymentCard], load: loadPayments});
}

// История платежей в карточке пользователя.
userCardPart('payments', 0, (id, area) => {
  const owner = activeUserCard;
  const list = h('div', {class: 'list'});
  const prev = button(t('Назад'), null, 'btn sec sm'), next = button(t('Вперёд'), null, 'btn sec sm');
  const pageText = h('span');
  area.append(text('h3', t('История платежей')), list, h('div', {class: 'pager'}, pageText, h('div', {class: 'pager-buttons'}, prev, next)));
  let page = 0;
  const seq = sequence();
  async function loadUserPayments() {
    const current = seq();
    const requestedPage = page;
    prev.disabled = next.disabled = true;
    let data;
    try {
      data = await request('/api/admin/users/' + encodeURIComponent(id) + '/payments?page=' + requestedPage);
    } catch (_) {
      if (!current() || owner !== activeUserCard) return;
      list.textContent = t('Не удалось загрузить платежи.');
      prev.disabled = requestedPage === 0;
      return;
    }
    if (!current() || owner !== activeUserCard) return;
    list.replaceChildren();
    list.append(text('p', t('Оплачено: ') + (data.paid || '—') + (data.refunded ? t(' · Возвращено: ') + data.refunded : '') + (data.totals_truncated ? t(' · итоги по последним 5000 записям') : '')));
    if (data.has_balance) list.append(muted(t('Оплата с баланса не прибавляется повторно к сумме пополнений.')));
    for (const payment of data.items || []) list.append(paymentRow(payment, (payment.amount || '—') + ' · ' + payment.method, payment.created_at));
    if (!data.items.length) list.append(muted(t('Платежей нет.')));
    pageText.textContent = t('Страница ') + (requestedPage + 1) + t(' · всего ') + data.total;
    prev.disabled = requestedPage === 0;
    next.disabled = (requestedPage + 1) * 10 >= data.total;
  }
  prev.onclick = () => { if (page > 0) { page--; loadUserPayments(); } };
  next.onclick = () => { page++; loadUserPayments(); };
  loadUserPayments();
});

{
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
        payLogResults.append(h('div', {class: 'log-row'}, h('span', {class: 'mono', text: item.created_at}), h('b', {text: item.method + ' · ' + item.stage}),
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
  const payErrorsPanel = h('details', {class: 'group'}, text('summary', t('Ошибки платежей')), h('div', {class: 'actions'}, payErrorsRefresh), payErrorsStatus, payErrorsList,
    h('div', {class: 'inline-form'}, field(t('Период отчёта'), payErrorsPeriod), payErrorsDownload), payErrorsDownloadStatus);
  async function loadPaymentErrors() {
    if (payErrorsRefresh.disabled) return;
    payErrorsRefresh.disabled = true;
    payErrorsStatus.textContent = t('Загрузка…');
    payErrorsList.replaceChildren();
    try {
      const {days, total, rows, items} = await request('/api/admin/payment-log/errors');
      payErrorsStatus.textContent = t('Ошибок за последние ') + days + t(' дней: ') + total + '.' + (rows < total ? t(' Сводка составлена по ') + rows + t(' из ') + total + t(' записей.') : '');
      for (const {method, stage, count} of items) payErrorsList.append(text('li', method + ' · ' + stage + ' · ' + count));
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
  extendSection('payments', card(t('Журнал платежей'), payLogForm, h('div', {class: 'actions'}, payLogDownload), payLogDownloadStatus, payLogResults, payErrorsPanel));
}

{
  // Мой налог.
  const taxEnabled = checkbox(t('Автоматически регистрировать доход'));
  const taxLogin = h('input'), taxName = h('input');
  const taxPass = h('input', {type: 'password', autocomplete: 'new-password', placeholder: t('Оставьте пустым, чтобы сохранить пароль')});
  const taxInfo = statusLine();
  const taxSave = button(t('Сохранить'), null, 'btn');
  const taxCard = card('', taxEnabled.wrap, fields(field(t('Логин'), taxLogin), field(t('Новый пароль'), taxPass), field(t('Название услуги'), taxName)), taxInfo, h('div', {class: 'actions'}, taxSave));
  const loadTax = gatedLoad('loadTax', async () => {
    const d = await request('/api/admin/moynalog');
    taxEnabled.input.checked = d.enabled;
    taxLogin.value = d.login;
    taxName.value = d.service_name;
    taxInfo.textContent = d.password_set ? t('Пароль задан.') : t('Пароль не задан.');
  });
  needsLoad('loadTax', taxSave);
  taxSave.onclick = async () => {
    taxSave.disabled = true;
    const q = {enabled: taxEnabled.input.checked, login: taxLogin.value, service_name: taxName.value};
    if (taxPass.value) q.password = taxPass.value;
    try {
      await request('/api/admin/moynalog', q);
    } catch (e) {
      taxInfo.textContent = t('Не удалось сохранить настройки.');
      taxPass.value = '';
      taxSave.disabled = false;
      return;
    }
    taxPass.value = '';
    try {
      await loadTax();
      taxInfo.textContent += t(' Настройки сохранены.');
    } catch (_) {
      taxInfo.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      taxSave.disabled = false;
    }
  };
  section({id: 'tax', narrow: true, group: 'sales', title: 'Мой налог', icon: 'doc', cards: [taxCard],
    load: () => loadTax().catch(() => { taxInfo.textContent = t('Не удалось загрузить настройки.'); })});
}
