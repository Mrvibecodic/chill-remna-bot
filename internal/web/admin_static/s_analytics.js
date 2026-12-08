'use strict';
// Аналитика продаж.

{
  const analyticsBody = h('div');
  const analyticsRefresh = button(t('Обновить'), null, 'btn sec');
  const analyticsCard = toolGroup(t('Сводка'), null, [analyticsRefresh], analyticsBody);
  async function loadAnalytics() {
    const d = await request('/api/admin/analytics');
    const tiles = h('div', {class: 'tiles'});
    for (const [label, v] of [['Выручка сегодня, ₽', d.today_rub], ['За 7 дней, ₽', d.days_7_rub], ['За 30 дней, ₽', d.days_30_rub], ['За всё время, ₽', d.total_rub],
      ['Платежей', d.payments], ['Плательщиков', d.payers], ['Пользователей', d.users], ['Конверсия, %', Number(d.conversion).toFixed(1)],
      ['Популярный срок, месяцев', d.popular_months], ['Всего покупок подписки', d.popular_count]]) {
      tiles.append(h('div', {class: 'tile'}, h('span', {text: t(label)}), h('b', {text: String(v)})));
    }
    const methods = h('div', {class: 'bars-h'});
    const entries = Object.entries(d.methods || {});
    const totalCount = entries.reduce((sum, [, count]) => sum + count, 0) || 1;
    for (const [method, count] of entries.sort((a, b) => b[1] - a[1])) {
      methods.append(h('div', {class: 'bar-row'}, h('span', {text: method}),
        h('div', {class: 'meter'}, h('i', {style: {width: (count / totalCount * 100).toFixed(1) + '%'}})), h('b', {text: String(count)})));
    }
    if (!entries.length) methods.append(muted(t('Оплат пока нет.')));
    analyticsBody.replaceChildren(tiles, text('h3', t('Способы оплаты')), methods);
  }
  const reloadAnalytics = () => loadAnalytics().catch(() => { analyticsBody.textContent = t('Не удалось загрузить аналитику.'); });
  analyticsRefresh.onclick = reloadAnalytics;
  section({id: 'analytics', group: 'sales', title: 'Аналитика', icon: 'chart', cards: [analyticsCard], load: reloadAnalytics});
}

{
  // Произвольный период.
  const from = h('input', {type: 'date', 'aria-label': t('Начало периода')});
  const to = h('input', {type: 'date', 'aria-label': t('Конец периода')});
  const show = button(t('Показать период'), null, 'btn');
  const result = statusLine();
  const box = card(t('Произвольный период'), muted(t('Даты включительно, по московскому времени. Рублёвая выручка не учитывает повторно оплату с баланса.')),
    h('div', {class: 'inline-form'}, field(t('С даты'), from), field(t('По дату'), to), show), result);
  show.onclick = async () => {
    if (!from.value || !to.value || from.value > to.value) {
      result.textContent = t('Укажите корректный период.');
      return;
    }
    show.disabled = true;
    result.textContent = t('Загрузка…');
    try {
      const d = await request('/api/admin/analytics/period?from=' + encodeURIComponent(from.value) + '&to=' + encodeURIComponent(to.value));
      result.textContent = t('Платежей: ') + d.payments + t(' · плательщиков: ') + d.payers + t(' · выручка: ') + d.revenue_rub + ' ₽' +
        (d.invalid_dates ? t(' · записей с некорректной датой: ') + d.invalid_dates : '');
    } catch (e) {
      result.textContent = t('Не удалось загрузить аналитику за период.');
    } finally {
      show.disabled = false;
    }
  };
  extendSection('analytics', box);
}
