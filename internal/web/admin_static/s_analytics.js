'use strict';
// Аналитика продаж: отчёт за период с графиком и сводка за всё время.

// Столбики выручки: дни, а в длинном периоде недели или месяцы. Значение
// столбика — в подсказке под указателем и в таблице под графиком.
function revenueChart(days) {
  const localDay = iso => new Date(...iso.split('-').map((part, i) => Number(part) - (i === 1 ? 1 : 0)));
  const short = iso => localDay(iso).toLocaleDateString(adminLocale, {day: '2-digit', month: '2-digit'});
  const unit = days.length <= 62 ? 'day' : days.length <= 370 ? 'week' : 'month';
  const buckets = [];
  days.forEach((day, i) => {
    const key = unit === 'day' ? i : unit === 'week' ? Math.floor(i / 7) : day.date.slice(0, 7);
    let bucket = buckets[buckets.length - 1];
    if (bucket?.key !== key) buckets.push(bucket = {key, first: day.date, last: day.date, revenue: 0, payments: 0});
    bucket.last = day.date;
    bucket.revenue += day.revenue_rub;
    bucket.payments += day.payments;
  });
  const label = b => (unit === 'day' ? dateOnly(localDay(b.first)) : unit === 'week' ? short(b.first) + ' – ' + short(b.last)
    : localDay(b.first).toLocaleDateString(adminLocale, {month: 'long', year: 'numeric'}));
  const axisLabel = b => (unit === 'month' ? localDay(b.first).toLocaleDateString(adminLocale, {month: 'short', year: '2-digit'}) : short(b.first));

  // Верх шкалы — круглое число не ниже самого высокого столбика.
  const peak = Math.max(...buckets.map(b => b.revenue));
  const power = 10 ** Math.floor(Math.log10(peak || 1));
  const top = [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].map(k => k * power).find(v => v >= peak);
  const tip = h('div', {class: 'chart-tip', hidden: true});
  const bars = h('div', {class: 'chart-bars', 'aria-hidden': 'true'});
  const plot = h('div', {class: 'chart-plot'}, ...[1, 0.5, 0].map(k => h('div', {class: 'chart-line', style: {bottom: k * 100 + '%'}}, h('span', {text: (top * k).toLocaleString(adminLocale)}))), bars, tip);
  buckets.forEach((b, i) => {
    const bar = h('div', {class: 'chart-bar'}, h('i', {style: {height: b.revenue / top * 100 + '%'}}));
    const show = () => {
      tip.replaceChildren(h('b', {text: rub(b.revenue)}), h('span', {text: label(b)}), h('span', {text: t('оплат: ') + b.payments}));
      tip.hidden = false;
      // Подсказка не выходит за края графика.
      const center = (i + 0.5) / buckets.length;
      tip.style.left = center * 100 + '%';
      tip.style.transform = 'translateX(' + (center < 0.2 ? 0 : center > 0.8 ? -100 : -50) + '%)';
    };
    bar.onpointerenter = bar.onpointerdown = show;
    bars.append(bar);
  });
  plot.onpointerleave = () => { tip.hidden = true; };
  const step = Math.max(1, Math.ceil(buckets.length / 6));
  const axis = h('div', {class: 'chart-axis', 'aria-hidden': 'true'}, ...buckets.map((b, i) => h('span', {text: i % step === 0 ? axisLabel(b) : ''})));
  const table = h('table', {}, h('thead', {}, h('tr', {}, ...[t('Период'), t('Выручка'), t('Оплат')].map(v => h('th', {text: v})))),
    h('tbody', {}, ...buckets.filter(b => b.payments).map(b => h('tr', {}, h('td', {text: label(b)}), h('td', {text: rub(b.revenue)}), h('td', {text: String(b.payments)})))));
  return h('div', {class: 'chart'}, plot, axis, h('details', {class: 'chart-table'}, text('summary', t('Таблицей')), table));
}

{
  // Отчёт за период.
  const PRESETS = [['7', '7 дней'], ['30', '30 дней'], ['90', '90 дней'], ['365', 'Год'], ['', 'Свой период']];
  let preset = '30';
  const presets = h('div', {class: 'seg', role: 'radiogroup', 'aria-label': t('Период')});
  const from = h('input', {type: 'date', 'aria-label': t('Начало периода')});
  const to = h('input', {type: 'date', 'aria-label': t('Конец периода')});
  const show = button(t('Показать период'), null, 'btn');
  const custom = h('div', {class: 'inline-form', hidden: true}, field(t('С даты'), from), field(t('По дату'), to), show);
  const status = statusLine();
  const report = h('div');
  const reportCard = toolGroup(t('Отчёт за период'), t('По московскому времени. Выручка — в рублях, без оплат с баланса: эти деньги уже посчитаны пополнением. Stars и валюта в неё не входят.'),
    [presets], custom, status, report);
  // Сегодня по Москве, сдвинутое на days назад: ГГГГ-ММ-ДД.
  const moscowDay = days => new Intl.DateTimeFormat('en-CA', {timeZone: 'Europe/Moscow', year: 'numeric', month: '2-digit', day: '2-digit'}).format(Date.now() - days * 86400000);
  // Сравнение с прошлым периодом: стрелка и проценты.
  function change(now, before) {
    if (!before) return now ? t('раньше не было') : '';
    const percent = Math.round((now - before) / before * 100);
    return percent === 0 ? t('как в прошлый период') : (percent > 0 ? '▲ ' : '▼ ') + Math.abs(percent) + t('% к прошлому периоду');
  }
  function showReport(d) {
    const was = d.previous;
    const tiles = h('div', {class: 'tiles'});
    for (const [label, now, before, format] of [['Выручка', d.revenue_rub, was.revenue_rub, rub], ['Оплат', d.payments, was.payments], ['Плательщиков', d.payers, was.payers],
      ['Новых клиентов', d.new_clients, was.new_clients], ['Продления и повторные', d.repeat, was.repeat], ['Новых в боте', d.registered, was.registered]]) {
      tiles.append(tile(t(label), format ? format(now) : now, change(now, before)));
    }
    const plans = h('div', {class: 'bars-h plan-sales'});
    const most = Math.max(...d.plans.map(p => p.amount_rub), 1);
    for (const p of d.plans) {
      plans.append(h('div', {class: 'bar-row'}, h('span', {text: p.name || t('Тариф не записан')}), h('div', {class: 'meter'}, h('i', {style: {width: p.amount_rub / most * 100 + '%'}})),
        h('b', {text: rub(p.amount_rub) + ' · ' + p.sales})));
    }
    report.replaceChildren(tiles,
      h('div', {class: 'sub'}, text('h3', t('График выручки')), d.revenue_rub > 0 ? revenueChart(d.days) : muted(t('Выручки за период нет.'))),
      h('div', {class: 'sub'}, text('h3', t('Продажи по тарифам')), muted(t('Сумма и число продаж, вместе с покупками с баланса.')), d.plans.length ? plans : muted(t('Покупок за период нет.'))),
      d.invalid_dates ? muted(t('Записей с некорректной датой: ') + d.invalid_dates) : '');
  }
  const seq = sequence();
  async function loadReport() {
    const current = seq();
    const first = preset ? moscowDay(Number(preset) - 1) : from.value, last = preset ? moscowDay(0) : to.value;
    if (!first || !last || first > last) {
      status.textContent = t('Укажите корректный период.');
      return;
    }
    status.textContent = t('Загрузка…');
    try {
      const d = await request('/api/admin/analytics/period?from=' + encodeURIComponent(first) + '&to=' + encodeURIComponent(last));
      if (!current()) return;
      status.textContent = '';
      showReport(d);
    } catch (_) {
      if (current()) status.textContent = t('Не удалось загрузить аналитику за период.');
    }
  }
  for (const [value, label] of PRESETS) {
    const b = h('button', {type: 'button', role: 'radio', 'aria-checked': String(value === preset), text: t(label)});
    b.onclick = () => {
      preset = value;
      for (const x of presets.children) x.setAttribute('aria-checked', String(x === b));
      custom.hidden = value !== '';
      if (value) loadReport();
      else {
        from.value ||= moscowDay(29);
        to.value ||= moscowDay(0);
      }
    };
    presets.append(b);
  }
  show.onclick = loadReport;

  // Сводка.
  const summary = h('div');
  const refresh = button(t('Обновить'), null, 'btn sec');
  const summaryCard = toolGroup(t('Сводка'), null, [refresh], summary);
  async function loadSummary() {
    const d = await request('/api/admin/analytics');
    const tiles = h('div', {class: 'tiles'});
    for (const [label, value] of [['Выручка сегодня', rub(d.today_rub)], ['За 7 дней', rub(d.days_7_rub)], ['За 30 дней', rub(d.days_30_rub)], ['За всё время', rub(d.total_rub)],
      ['Платежей', d.payments], ['Плательщиков', d.payers], ['Пользователей', d.users], ['Конверсия', Number(d.conversion).toFixed(1) + '%'],
      ['Популярный срок, месяцев', d.popular_months || '—'], ['Всего покупок подписки', d.popular_count]]) {
      tiles.append(tile(t(label), value));
    }
    summary.replaceChildren(tiles, text('h3', t('Способы оплаты')), Object.keys(d.methods || {}).length ? methodBars(d.methods) : muted(t('Оплат пока нет.')));
  }
  const load = () => Promise.all([loadReport(), loadSummary().catch(() => { summary.textContent = t('Не удалось загрузить аналитику.'); })]);
  refresh.onclick = async () => {
    refresh.disabled = true;
    await load();
    refresh.disabled = false;
  };
  section({id: 'analytics', group: 'sales', title: 'Аналитика', icon: 'chart', cards: [reportCard, summaryCard], load});
}
