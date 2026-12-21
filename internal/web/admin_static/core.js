'use strict';
// Общие помощники кабинета: перевод, запросы, элементы, диалоги, проверка
// числовых полей, блокировка сохранения до загрузки раздела и реестр разделов.
// Файлы разделов подключаются после этого файла и пользуются его объявлениями.

// Перевод. Ключ — русская фраза; словарь английского языка приходит со
// страницей в <script type="application/json" id="admin-i18n">.
const adminDictionary = (() => {
  try { return JSON.parse(document.getElementById('admin-i18n')?.textContent || '{}'); } catch (_) { return {}; }
})();
function t(phrase) {
  return Object.prototype.hasOwnProperty.call(adminDictionary, phrase) ? adminDictionary[phrase] : phrase;
}
function translateStatic(root) {
  for (const node of root.querySelectorAll('[data-i18n]')) node.textContent = t(node.dataset.i18n);
  for (const node of root.querySelectorAll('[data-i18n-attr]')) {
    for (const pair of node.dataset.i18nAttr.split(';')) {
      const [attr, phrase] = pair.split('=');
      node.setAttribute(attr, t(phrase));
    }
  }
}

// Запросы. Все обращения к API идут через apiFetch: POST несёт CSRF и
// заголовок X-Admin-Request; ошибка содержит статус и тело ответа
// (error.status, error.data). Сеанс кончился — событие session-lost, вход
// показывает app.js; background — фоновый опрос, он вход не перечитывает.
let adminCSRF = '';
// '' — ещё не вошли, open — сеанс идёт, lost — кончился, ждём входа.
let adminSession = '';
function adminFetch(path, body, type) {
  const options = {credentials: 'same-origin', cache: 'no-store', headers: {'X-Admin-Language': document.documentElement.lang}};
  if (body !== undefined) {
    options.method = 'POST';
    Object.assign(options.headers, {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF});
    if (type) options.headers['Content-Type'] = type;
    options.body = body;
  }
  return fetch(path, options);
}
// Отказ 403 при записи: сеанса нет или вход в другой вкладке сменил CSRF.
// true — сеанс жив, CSRF обновлён, запрос можно повторить: сервер его отверг
// до выполнения.
async function renewCSRF() {
  const r = await adminFetch('/api/admin/session');
  if (r.status === 401) emit('session-lost', {read: false});
  if (!r.ok) return false;
  const token = (await r.json()).csrf_token;
  const changed = token !== adminCSRF;
  adminCSRF = token;
  return changed;
}
async function apiFetch(path, body, type, {background = false} = {}) {
  let r = await adminFetch(path, body, type);
  if (adminSession && !path.startsWith('/api/admin/auth/')) {
    if (r.status === 401) emit('session-lost', {read: !background});
    else if (r.status === 403 && body !== undefined && await renewCSRF()) r = await adminFetch(path, body, type);
  }
  if (!r.ok) {
    const e = Error('request failed');
    e.status = r.status;
    e.data = await r.json().catch(() => null);
    throw e;
  }
  return r;
}
// JSON-запрос: без тела — GET, с телом — POST.
async function request(path, body, options) {
  const r = await apiFetch(path, body === undefined ? undefined : JSON.stringify(body), 'application/json', options);
  return r.json();
}
// Отправка файла: Blob уходит как поток байт, FormData — формой, строка —
// с указанным типом. Ответ — JSON или пустой объект.
async function upload(path, body, type = 'application/octet-stream') {
  const r = await apiFetch(path, body, body instanceof FormData ? '' : type);
  return r.json().catch(() => ({}));
}
// Скачивание файла, который сервер отдаёт на POST с CSRF.
async function downloadPost(path, filename) {
  const response = await apiFetch(path, null);
  const url = URL.createObjectURL(await response.blob());
  const link = h('a', {href: url, download: filename});
  document.body.append(link);
  try {
    link.click();
  } finally {
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }
  return response;
}
// Номер запроса: ответ, пришедший после более нового запроса того же списка,
// не рисуется. const next = sequence(); const current = next(); … if (!current()) return;
function sequence() {
  let last = 0;
  return () => {
    const id = ++last;
    return () => id === last;
  };
}

// Показ значений. Неизвестный вид даты показывается как есть.
const adminLocale = document.documentElement.lang === 'en' ? 'en-GB' : 'ru-RU';
function showDate(value, options) {
  const date = new Date(value);
  return !value || Number.isNaN(date.getTime()) ? String(value || '—') : date.toLocaleString(adminLocale, options);
}
const dateOnly = value => showDate(value, {day: '2-digit', month: '2-digit', year: 'numeric'});
const dateTime = value => showDate(value, {day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit'});
// Срок подписки: 2099 год у панели значит «бессрочно».
const isEternal = value => new Date(value).getFullYear() >= 2099;
const dateUntil = value => (isEternal(value) ? t('бессрочно') : dateTime(value));
function rub(value) {
  const sum = Number(value || 0);
  return sum.toLocaleString(adminLocale, {minimumFractionDigits: Number.isInteger(sum) ? 0 : 2, maximumFractionDigits: 2}) + ' ₽';
}
const GIB = 1073741824;
const gigabytes = bytes => Number((Number(bytes) / GIB).toFixed(2)).toLocaleString(adminLocale, {useGrouping: false}) + t(' ГБ');
function methodName(method) {
  return {p2p: t('Перевод'), yookassa: t('ЮKassa'), stars: 'Telegram Stars', cryptobot: 'CryptoBot', platega: 'Platega', heleket: 'Heleket', yoomoney: t('ЮMoney'),
    tribute: 'Tribute', balance: t('Баланс'), grant: t('Выдано администратором'), trial: t('Пробный период')}[method] || method || '—';
}
// Стратегия сброса трафика панели словами (как в боте).
const STRATEGIES = [['NO_RESET', 'Без сброса'], ['DAY', 'Каждый день'], ['WEEK', 'Каждый понедельник'], ['MONTH', '1-го числа каждого месяца'],
  ['MONTH_ROLLING', 'Каждый месяц в день подключения']];
function strategyName(value) {
  const found = STRATEGIES.find(([key]) => key === value);
  return found ? t(found[1]) : value || '—';
}
// Выпадающий список стратегий; values — коды в нужном порядке, empty — подпись
// пустого значения (если оно есть).
function strategySelect(values, empty) {
  return h('select', {}, ...values.map(v => option(v, v === '' ? empty : strategyName(v))));
}
// Вид записи журнала платежей словами.
function payKindName(kind) {
  return {subscription: t('Подписка'), topup: t('Пополнение баланса'), trial: t('Пробный период'), grant: t('Выдано администратором'),
    balance: t('Покупка с баланса'), pack: t('Пакет трафика'), pack_refund: t('Возврат за пакет на баланс')}[kind] || kind || '';
}
// Этап журнала платежей словами; незнакомый этап — как записан.
const PAY_STAGES = {
  error: 'Ошибка', invoice_error: 'Не удалось создать счёт', invoice_created: 'Счёт создан', invoice_sent: 'Счёт отправлен', invoice_link: 'Выдана ссылка на оплату',
  invoice_paid: 'Счёт оплачен', duplicate: 'Повторное уведомление', duplicate_payment: 'Повторная оплата', webhook: 'Уведомление платёжки',
  manual_check: 'Ручная проверка', sign_error: 'Ошибка подписи', sign_mismatch: 'Подпись не совпала', panel_ok: 'Выдано в панели',
  panel_error: 'Ошибка панели', panel_unknown: 'Исход в панели неизвестен', verify_error: 'Ошибка проверки', verify_pending: 'Проверка ещё идёт',
  verified: 'Проверено', finalize: 'Завершение оплаты', finalize_error: 'Ошибка завершения', warning: 'Предупреждение', topup_error: 'Ошибка пополнения',
  topup_credited: 'Баланс пополнен', request_reused: 'Заявка использована повторно', request_created: 'Заявка создана', ref_gb: 'Реферальный трафик',
  ref_gb_error: 'Ошибка реферального трафика', precheckout_rejected: 'Оплата отклонена до списания', done: 'Готово', cancelled: 'Отменено',
  canceled: 'Отменено', canceled_unconfirmed: 'Отмена не подтверждена', autopay_off: 'Автоплатёж выключен', autopay_on: 'Автоплатёж включён',
  autopay_saved: 'Автоплатёж сохранён', autopay_disabled: 'Автоплатёж отключён', autopay_plan: 'Тариф автоплатежа', autocharge: 'Автосписание',
  autocharge_error: 'Ошибка автосписания', autocharge_amount_mismatch: 'Сумма автосписания не совпала', underpaid: 'Недоплата', overpaid: 'Переплата',
  screenshot_submitted: 'Прислан чек', screenshot_repeat: 'Чек прислан повторно', refunded: 'Возврат', partial_refund: 'Частичный возврат',
  refund_guard: 'Возврат остановлен проверкой', reconcile: 'Сверка', reconcile_error: 'Ошибка сверки', reconcile_giveup: 'Сверка прекращена',
  price_changed: 'Цена изменилась', pack_refused: 'Пакет не выдан', pack_refund: 'Возврат за пакет', amount_mismatch: 'Сумма не совпала',
  amount_changed: 'Сумма изменена', api_amount: 'Сумма по данным платёжки', checkout_error: 'Ошибка оформления', test: 'Проверка',
  switch_credit: 'Зачёт при смене тарифа', rejected: 'Отклонено', approved: 'Подтверждено', received: 'Получено', payment_received: 'Оплата получена',
  not_a_payment: 'Не оплата', limits_repaired: 'Лимиты восстановлены', held: 'Задержано', expired: 'Истекло', chargeback: 'Оспаривание платежа',
  balance_refund: 'Возврат на баланс', balance_deducted: 'Списано с баланса', balance_admin: 'Баланс изменён администратором',
};
function payStageName(stage) {
  return PAY_STAGES[stage] ? t(PAY_STAGES[stage]) : stage || '—';
}
// Кнопка «Скопировать»: значение в буфер обмена, без доступа к буферу — окном,
// откуда его можно скопировать вручную.
function copyButton(label, value, cls = 'btn sec sm') {
  return button(label, async () => {
    try {
      await navigator.clipboard.writeText(value);
      toast(t('Скопировано.'));
    } catch (_) {
      uiPrompt(t('Скопируйте вручную:'), value);
    }
  }, cls);
}
// Скачивание CSV, собранного на странице: rows — массив строк-массивов.
function downloadCSV(filename, rows) {
  const cell = v => {
    const s = String(v ?? '');
    const safe = /^[=+\-@\t\r]/.test(s) ? "'" + s : s;
    return /[";\n,]/.test(safe) ? '"' + safe.replace(/"/g, '""') + '"' : safe;
  };
  const blob = new Blob(['\ufeff' + rows.map(row => row.map(cell).join(',')).join('\r\n')], {type: 'text/csv;charset=utf-8'});
  const url = URL.createObjectURL(blob);
  const link = h('a', {href: url, download: filename});
  document.body.append(link);
  try {
    link.click();
  } finally {
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  }
}
// Пользователь {id, name, username, email}: как назвать и чем дополнить.
const personName = u => u.name || (u.username ? '@' + u.username : '') || u.email || u.id;
const personNote = u => [u.username ? '@' + u.username : '', u.email, u.id].filter(v => v && v !== personName(u)).join(' · ') || u.id;
// Имя кнопкой: открывает карточку пользователя.
function personLink(u) {
  const b = button(personName(u), () => openUser(u.id, b).catch(() => uiAlert(t('Не удалось открыть карточку.'))), 'person');
  b.title = personNote(u);
  return b;
}
// Почему сообщение не принято: ответ сервера {refused, limit}; '' — причина другая.
function refusalText(error) {
  const limit = error.data?.limit;
  return {empty: t('Напишите текст сообщения.'), too_long: t('Текст слишком длинный. Предел Telegram, знаков: ') + limit + '.',
    bad_button: t('Подпись кнопки пустая или длиннее, чем знаков: ') + limit + '.', bad_url: t('Адрес кнопки не подходит: нужна ссылка https или @канал.'),
    bad_image: t('Картинка не подходит: нужен PNG, JPEG или WebP до 5 МБ.')}[error.data?.refused] || '';
}

// Элементы.
const el = id => document.getElementById(id);
function text(tag, value) {
  const e = document.createElement(tag);
  e.textContent = value || '';
  return e;
}
function h(tag, props, ...children) {
  const e = document.createElement(tag);
  for (const [key, value] of Object.entries(props || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key === 'class') e.className = value;
    else if (key === 'text') e.textContent = value;
    else if (key === 'dataset') Object.assign(e.dataset, value);
    else if (key === 'style') Object.assign(e.style, value);
    else if (key.startsWith('on')) e[key] = value;
    else if (key in e && typeof value !== 'string') e[key] = value;
    else e.setAttribute(key, value === true ? '' : value);
  }
  for (const child of children.flat()) if (child !== null && child !== undefined && child !== false) e.append(child);
  return e;
}
function option(value, label, selected) {
  const o = text('option', label);
  o.value = value;
  if (selected) o.selected = true;
  return o;
}
const ICONS = {
  home: '<path d="M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/>',
  users: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c.6-3.5 3.3-5.5 6.5-5.5s5.9 2 6.5 5.5M16 4.6a3.5 3.5 0 0 1 0 6.8M18 14.8c2 .6 3.2 2.4 3.5 5.2"/>',
  inbox: '<path d="M3 13h5l1.5 3h5l1.5-3h5"/><path d="M5 5h14l2 8v6a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-6z"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="M11 12l9-9M17 6l3 3"/>',
  ticket: '<path d="M3 8a2 2 0 0 0 0 4 2 2 0 0 1 0 4v2h18v-2a2 2 0 0 1 0-4 2 2 0 0 0 0-4V6H3z"/>',
  card: '<rect x="2.5" y="5" width="19" height="14" rx="2.5"/><path d="M2.5 10h19"/>',
  chart: '<path d="M4 20V10M10 20V4M16 20v-7M21 20H3"/>',
  tag: '<path d="M3 12V4h8l10 10-8 8z"/><circle cx="7.5" cy="8.5" r="1.5"/>',
  hand: '<path d="M4 15h3l5 3 8-4-2-2-6 2"/><path d="M7 15V9h4l3 3"/>',
  gift: '<rect x="3" y="8" width="18" height="5"/><path d="M5 13v8h14v-8M12 8v13M12 8S10 3 7.5 4.5 9 8 12 8zm0 0s2-5 4.5-3.5S15 8 12 8z"/>',
  mega: '<path d="M3 10v4h4l8 5V5L7 10z"/><path d="M18 9a4 4 0 0 1 0 6"/>',
  palette: '<path d="M12 3a9 9 0 1 0 0 18c1.5 0 2-1 2-2s-1-1.5-1-2.5 1-2 2.5-2H18a3 3 0 0 0 3-3c0-4.4-4-8.5-9-8.5z"/><circle cx="7.5" cy="11" r="1"/><circle cx="10" cy="7" r="1"/><circle cx="15" cy="7" r="1"/>',
  text: '<path d="M4 6h16M4 12h10M4 18h7"/>',
  eye: '<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>',
  plug: '<path d="M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4"/>',
  shield: '<path d="M12 3l8 3v6c0 4.5-3.5 8-8 9-4.5-1-8-4.5-8-9V6z"/>',
  db: '<ellipse cx="12" cy="5.5" rx="8" ry="2.5"/><path d="M4 5.5v13c0 1.4 3.6 2.5 8 2.5s8-1.1 8-2.5v-13M4 12c0 1.4 3.6 2.5 8 2.5s8-1.1 8-2.5"/>',
  refresh: '<path d="M20 11a8 8 0 0 0-14.5-4.5L4 8M4 4v4h4M4 13a8 8 0 0 0 14.5 4.5L20 16M20 20v-4h-4"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="M20 20l-4-4"/>',
  back: '<path d="M15 5l-7 7 7 7"/>',
  close: '<path d="M6 6l12 12M18 6L6 18"/>',
  cog: '<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9l2.1 2.1M17 17l2.1 2.1M4.9 19.1L7 17M17 7l2.1-2.1"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5"/>',
  logout: '<path d="M15 4h4a1 1 0 0 1 1 1v14a1 1 0 0 1-1 1h-4M10 16l-4-4 4-4M6 12h10"/>',
  mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 7l9 6 9-6"/>',
  bell: '<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0"/>',
  phone: '<rect x="7" y="2.5" width="10" height="19" rx="2.5"/><path d="M11 18h2"/>',
  doc: '<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 16h6"/>',
  image: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="M21 17l-5-5-9 8"/>',
  smile: '<circle cx="12" cy="12" r="9"/><path d="M8.5 14.5a4.5 4.5 0 0 0 7 0M9 9.5h.01M15 9.5h.01"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"/>',
  list: '<path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01"/>',
  wallet: '<path d="M3 7h15a3 3 0 0 1 3 3v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M3 7l12-3v3M16 14h2"/>',
  receipt: '<path d="M5 3h14v18l-3-2-2 2-2-2-2 2-2-2-3 2z"/><path d="M9 8h6M9 12h6"/>',
  upload: '<path d="M12 16V4M7 9l5-5 5 5M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3"/>',
  box: '<path d="M3 7l9-4 9 4v10l-9 4-9-4z"/><path d="M3 7l9 4 9-4M12 11v10"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.7 3.5 5.7 3.5 9s-1 6.3-3.5 9c-2.5-2.7-3.5-5.7-3.5-9s1-6.3 3.5-9z"/>',
  block: '<circle cx="12" cy="12" r="9"/><path d="M6 6l12 12"/>',
  layers: '<path d="M12 3l9 5-9 5-9-5z"/><path d="M3 13l9 5 9-5"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  dots: '<circle cx="5" cy="12" r="1.3"/><circle cx="12" cy="12" r="1.3"/><circle cx="19" cy="12" r="1.3"/>',
  trash: '<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>',
  copy: '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h8"/>',
  download: '<path d="M12 4v12M7 11l5 5 5-5M4 20h16"/>',
  up: '<path d="M12 19V5M6 11l6-6 6 6"/>',
  down: '<path d="M12 5v14M6 13l6 6 6-6"/>',
};
function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  svg.classList.add('icon');
  svg.innerHTML = ICONS[name] || ICONS.list;
  return svg;
}

// Диалоги вместо alert/confirm/prompt. Возвращают обещание; диалоги идут
// по очереди, следующий открывается после закрытия предыдущего.
let dialogQueue = Promise.resolve();
function openDialog(build) {
  const run = () => new Promise(resolve => {
    const dialog = h('dialog', {class: 'dlg', 'aria-modal': 'true'});
    const done = value => {
      if (!dialog.open) return;
      dialog.close();
      dialog.remove();
      resolve(value);
    };
    build(dialog, done);
    dialog.addEventListener('cancel', event => { event.preventDefault(); done(dialog.cancelValue); });
    dialog.addEventListener('click', event => { if (event.target === dialog) done(dialog.cancelValue); });
    document.body.append(dialog);
    dialog.showModal();
    (dialog.querySelector('[autofocus]') || dialog.querySelector('input,textarea,select,button'))?.focus();
  });
  const result = dialogQueue.then(run);
  dialogQueue = result.catch(() => {});
  return result;
}
function dialogBody(message) {
  return h('div', {class: 'dlg-text', text: message});
}
function uiAlert(message) {
  return openDialog((dialog, done) => {
    dialog.cancelValue = undefined;
    const ok = h('button', {class: 'btn', type: 'button', text: t('Понятно'), autofocus: true, onclick: () => done()});
    dialog.append(dialogBody(message), h('div', {class: 'dlg-actions'}, ok));
  });
}
function uiConfirm(message, {ok = t('Подтвердить'), danger = false} = {}) {
  return openDialog((dialog, done) => {
    dialog.cancelValue = false;
    const yes = h('button', {class: danger ? 'btn danger' : 'btn', type: 'button', text: ok, onclick: () => done(true)});
    const no = h('button', {class: 'btn sec', type: 'button', text: t('Отмена'), autofocus: true, onclick: () => done(false)});
    dialog.append(dialogBody(message), h('div', {class: 'dlg-actions'}, no, yes));
  });
}
function uiPrompt(message, value = '') {
  return openDialog((dialog, done) => {
    dialog.cancelValue = null;
    const input = h('input', {value: value ?? '', autofocus: true});
    const form = h('form', {method: 'dialog', onsubmit: event => { event.preventDefault(); done(input.value); }},
      dialogBody(message), input,
      h('div', {class: 'dlg-actions'},
        h('button', {class: 'btn sec', type: 'button', text: t('Отмена'), onclick: () => done(null)}),
        h('button', {class: 'btn', type: 'submit', text: 'OK'})));
    dialog.append(form);
  });
}
// Выбор одного варианта из списка: [[значение, подпись], …]; null — отмена.
function uiChoose(message, choices, selected) {
  return openDialog((dialog, done) => {
    dialog.cancelValue = null;
    const list = h('div', {class: 'choices'});
    for (const [value, label] of choices) {
      list.append(h('button', {type: 'button', class: 'choice' + (value === selected ? ' on' : ''), text: label, onclick: () => done(value)}));
    }
    dialog.append(dialogBody(message), list,
      h('div', {class: 'dlg-actions'}, h('button', {class: 'btn sec', type: 'button', text: t('Отмена'), onclick: () => done(null)})));
  });
}
// Короткое уведомление внизу экрана, без кнопки.
function toast(message) {
  let box = el('admin-toasts');
  if (!box) {
    box = h('div', {id: 'admin-toasts', role: 'status', 'aria-live': 'polite'});
    document.body.append(box);
  }
  const item = h('div', {class: 'toast', text: message});
  box.append(item);
  setTimeout(() => item.remove(), 3500);
}

// Пустое числовое поле не превращается в 0: для многих настроек 0 значит
// «без ограничений». Перед отправкой формы поля проверяются этой функцией.
function filledNumbers(...inputs) {
  for (const input of inputs) {
    if (!input || input.disabled) continue;
    const value = input.value.trim();
    if (value === '' || !Number.isFinite(Number(value)) || (input.type === 'number' && !input.checkValidity())) {
      input.focus();
      uiAlert(t('Заполните числовое поле корректным значением: пустое поле не считается нулём.'));
      return false;
    }
  }
  return true;
}

// Кнопки сохранения разделов, которые отправляют форму целиком, работают
// только после успешной загрузки раздела: иначе сохранились бы пустые или
// чужие значения. needsLoad(ключ, кнопки) связывает кнопки с загрузкой,
// gatedLoad(ключ, функция) оборачивает загрузку.
const loadGates = new Map();
function loadGate(key) {
  let gate = loadGates.get(key);
  if (!gate) {
    gate = {state: 'loading', buttons: new Set(), token: null};
    loadGates.set(key, gate);
  }
  return gate;
}
function markLoadGate(gate) {
  for (const button of gate.buttons) button.classList.toggle('not-loaded', gate.state !== 'ready');
}
function needsLoad(key, ...buttons) {
  const gate = loadGate(key);
  for (const button of buttons) {
    gate.buttons.add(button);
    button.dataset.loadGate = key;
  }
  markLoadGate(gate);
}
function gatedLoad(key, load) {
  const keyOf = typeof key === 'function' ? key : () => key;
  return async function(...args) {
    const gate = loadGate(keyOf(...args)), token = {};
    gate.token = token;
    gate.state = 'loading';
    markLoadGate(gate);
    try {
      const result = await load.apply(this, args);
      if (gate.token === token) gate.state = 'ready';
      return result;
    } catch (error) {
      if (gate.token === token) gate.state = 'failed';
      throw error;
    } finally {
      if (gate.token === token) markLoadGate(gate);
    }
  };
}
document.addEventListener('click', event => {
  const button = event.target.closest?.('button[data-load-gate]');
  const gate = button && loadGates.get(button.dataset.loadGate);
  if (!gate || gate.state === 'ready') return;
  event.preventDefault();
  event.stopImmediatePropagation();
  uiAlert(gate.state === 'loading'
    ? t('Настройки раздела ещё загружаются.')
    : t('Настройки раздела не загрузились. Обновите страницу: сохранение сейчас записало бы пустые значения.'));
}, true);

// Сохранение настройки с перечитыванием раздела — один порядок для всех форм:
// кнопка заблокирована на время запроса; итог пишется в строку статуса
// карточки (status), а без неё — коротким уведомлением или диалогом.
// Перечитывание может само заполнить строку статуса сведениями раздела —
// тогда итог дописывается после них. Ошибка перечитывания после успешной
// записи не выдаётся за ошибку сохранения.
async function saveThenReload({button, status, save, reload, fail, done = t('Сохранено.')}) {
  const say = (message, bad) => {
    if (status) status.textContent = message;
    else if (bad) uiAlert(message);
    else toast(message);
  };
  if (button) button.disabled = true;
  if (status) status.textContent = '';
  try {
    try {
      await save();
    } catch (_) {
      say(fail, true);
      return false;
    }
    try {
      if (reload) await reload();
    } catch (_) {
      say(t('Сохранено, но данные раздела не обновились. Обновите страницу.'), true);
      return true;
    }
    if (status?.textContent) status.textContent += ' ' + done;
    else say(done);
    return true;
  } finally {
    if (button) button.disabled = false;
  }
}

// Карточка без заголовка; с заголовком — group().
function card(...children) {
  return h('section', {class: 'card'}, ...children);
}
function muted(value) {
  const p = text('p', value);
  p.className = 'muted';
  return p;
}
function statusLine() {
  const p = text('p', '');
  p.setAttribute('role', 'status');
  return p;
}
// Поле с подписью; пояснение — под полем.
function field(label, control, hint) {
  const wrap = h('label', {class: 'field'}, h('span', {class: 'field-label', text: label}), control);
  if (hint) wrap.append(h('small', {class: 'muted', text: hint}));
  return wrap;
}
// Группа настроек: карточка с заголовком, пояснением и содержимым.
function group(title, hint, ...children) {
  return h('section', {class: 'card'}, h('div', {class: 'card-head'}, text('h2', title), hint ? muted(hint) : null), ...children);
}
// Поле секрета: сохранённое значение видно точками, у длинного токена или
// ключа — с последними 4 символами (их отдаёт сервер). Пустое поле значение
// не меняет.
function showSecret(input, isSet, hint) {
  input.placeholder = isSet ? '••••••••' + (hint || '') : '';
}
// Группа с кнопками в шапке (обновить, очистить): кнопки справа от заголовка,
// пояснение — строкой ниже.
function toolGroup(title, hint, tools, ...children) {
  return h('section', {class: 'card'}, h('div', {class: 'card-head'}, text('h2', title), ...tools, hint ? muted(hint) : null), ...children);
}
// Колонки карточек: на широком экране рядом, на узком — одна под другой
// в порядке колонок. columns([a, b], [c]) — a и b слева, c справа.
function columns(...cols) {
  return h('div', {class: 'cols'}, ...cols.map(list => h('div', {class: 'col'}, ...list)));
}
// Поля в сетке, число колонок зависит от ширины карточки.
function fields(...children) {
  return h('div', {class: 'grid2'}, ...children);
}
// Список переключателей настройки.
function switches(...children) {
  return h('div', {class: 'switches'}, ...children);
}
// Плитка со значением: подпись, число, необязательная приписка.
function tile(label, value, note) {
  return h('div', {class: 'tile'}, h('span', {text: label}), h('b', {text: String(value ?? '')}), note ? h('small', {text: note}) : null);
}
// Полосы по способам оплаты: {способ: число оплат}, по убыванию; limit — сколько показать.
function methodBars(methods, limit) {
  const entries = Object.entries(methods || {}).sort((a, b) => b[1] - a[1]);
  const total = entries.reduce((sum, [, count]) => sum + count, 0) || 1;
  return h('div', {class: 'bars-h'}, ...entries.slice(0, limit).map(([method, count]) => h('div', {class: 'bar-row'}, h('span', {text: methodName(method)}),
    h('div', {class: 'meter'}, h('i', {style: {width: (count / total * 100).toFixed(1) + '%'}})), h('b', {text: String(count)}))));
}
// Предпросмотр выбранного изображения в <img> до загрузки; файл больше
// maxBytes не показывается.
function imagePreview(input, img, maxBytes) {
  let url = '';
  input.addEventListener('change', () => {
    if (url) URL.revokeObjectURL(url);
    url = '';
    const file = input.files[0];
    if (file && file.size <= maxBytes) {
      url = URL.createObjectURL(file);
      img.src = url;
      img.hidden = false;
    } else {
      img.removeAttribute('src');
      img.hidden = true;
    }
  });
}
// Кнопка «Закрыть» с крестиком в шапке карточки.
function closeButton(onclick) {
  return h('button', {type: 'button', class: 'ib', 'aria-label': t('Закрыть'), title: t('Закрыть'), onclick}, icon('close'));
}
// Сквады панели флажками: [[id, input], …]; checkedIds — отмеченные.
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
function checkedIds(checks) {
  return checks.filter(([, input]) => input.checked).map(([id]) => id);
}
function squadSelect(external, value, emptyLabel) {
  const select = h('select', {}, option('', emptyLabel));
  for (const [id, name] of Object.entries(external || {})) select.append(option(id, name));
  select.value = value;
  return select;
}
function checkbox(label, checked) {
  const input = h('input', {type: 'checkbox'});
  input.checked = !!checked;
  const wrap = h('label', {class: 'check'}, input, h('span', {text: label}));
  return {input, wrap};
}
function button(label, onclick, cls) {
  const b = text('button', label);
  b.type = 'button';
  if (cls) b.className = cls;
  if (onclick) b.onclick = onclick;
  return b;
}

// Листание списка: «Назад», «Вперёд» и подпись под списком. Загрузка берёт
// номер из pages.page, перед запросом зовёт pages.busy(), после ответа —
// pages.show(страница, всего), при ошибке — pages.fail(страница).
function pager(load, {size = 20, caption = (page, total) => t('Страница ') + (page + 1) + t(' · всего ') + total} = {}) {
  const prev = button(t('Назад'), null, 'btn sec sm'), next = button(t('Вперёд'), null, 'btn sec sm');
  const label = h('span');
  const pages = {
    page: 0,
    el: h('div', {class: 'pager'}, label, h('div', {class: 'pager-buttons'}, prev, next)),
    busy() {
      prev.disabled = next.disabled = true;
    },
    show(page, total) {
      label.textContent = caption(page, total);
      prev.disabled = page === 0;
      next.disabled = (page + 1) * size >= total;
    },
    fail(page) {
      prev.disabled = page === 0;
      next.disabled = true;
    },
  };
  prev.onclick = () => {
    if (pages.page > 0) {
      pages.page--;
      load();
    }
  };
  next.onclick = () => {
    pages.page++;
    load();
  };
  return pages;
}
// Страница истории в диалоге (использования приглашения, активации промокода):
// номер страницы спрашивается, строки собирает line(запись).
async function showHistoryPage(question, path, line, failMessage) {
  try {
    const raw = await uiPrompt(question, '1');
    if (raw === null) return;
    const page = Number(raw) - 1;
    if (!Number.isInteger(page) || page < 0) throw Error('invalid page');
    const x = await request(path + page);
    uiAlert(t('Всего: ') + x.total + '\n' + x.items.map(line).join('\n'));
  } catch (_) {
    uiAlert(failMessage);
  }
}

// Реестр разделов. Раздел объявляет свои карточки, загрузку (load или
// несколько loads) и место в меню; загрузка запускается при первом открытии.
const adminSections = [];
const adminSectionByID = new Map();
function section(def) {
  const s = Object.assign({cards: [], loads: [], loaded: false, loading: null}, def);
  if (def.load) s.loads = [def.load];
  adminSections.push(s);
  adminSectionByID.set(s.id, s);
  return s;
}
async function loadSection(s, force) {
  if (s.loading) return s.loading;
  if (s.loaded && !force) return;
  s.loaded = true;
  s.loading = Promise.allSettled(s.loads.map(load => load())).finally(() => { s.loading = null; });
  return s.loading;
}

// Простые события между разделами (например, «тарифы изменились»).
const adminEvents = new EventTarget();
function emit(name, detail) {
  adminEvents.dispatchEvent(new CustomEvent(name, {detail}));
}
function on(name, handler) {
  adminEvents.addEventListener(name, event => handler(event.detail));
}

// Заявки, ждущие решения: счётчики меню. Раздел, который перечитал свой
// список, сообщает новое число через setPending.
const pendingCounts = {cabinet: 0, p2p_access: 0, p2p: 0};
function setPending(counts) {
  Object.assign(pendingCounts, counts);
  emit('pending', pendingCounts);
}
// Список заявок перечитывается сам, когда число изменилось, раздел открыт и
// поверх него нет диалога.
function reloadOnPending(id, changed, reload) {
  on('pending', counts => {
    if (adminCurrentSection === id && changed(counts) && !document.querySelector('dialog[open]')) reload();
  });
}
