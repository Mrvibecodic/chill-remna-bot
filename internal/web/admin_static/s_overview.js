'use strict';
// Обзор: пользователи, подписки, выручка, что ждёт решения, состояние системы.

{
  const kpis = h('div', {class: 'kpis'});
  const sales = h('div');
  const attention = h('div', {class: 'queue'});
  const system = h('div', {class: 'sys'});
  const refresh = h('button', {type: 'button', class: 'btn sec'}, icon('refresh'), h('span', {text: t('Обновить')}));
  const overviewCards = h('div', {class: 'overview'},
    h('div', {class: 'overview-head'}, muted(t('Число подписок и триалов основано на сохранённых ботом сроках и может отличаться от панели.')), refresh),
    kpis,
    h('div', {class: 'two'},
      h('section', {class: 'card attn'}, h('div', {class: 'ch'}, text('h2', t('Требует внимания'))), attention),
      h('section', {class: 'card'}, h('div', {class: 'ch'}, text('h2', t('Продажи')), h('div', {class: 'sp'}),
        h('a', {href: '#analytics', class: 'link', text: t('Аналитика →')})), sales)),
    h('section', {class: 'card'}, h('div', {class: 'ch'}, text('h2', t('Состояние системы'))), system));
  const kpi = (label, value, note, dot) => h('div', {class: 'card kpi'},
    h('div', {class: 'kpi-l'}, dot ? h('span', {class: 'dot ' + dot}) : null, h('span', {text: label})),
    h('div', {class: 'kpi-v', text: String(value)}), note ? h('div', {class: 'kpi-d', text: note}) : null);
  const money = value => Number(value || 0).toLocaleString(document.documentElement.lang === 'en' ? 'en-GB' : 'ru-RU', {maximumFractionDigits: 2}) + ' ₽';
  const attentionItem = (iconName, tone, title, note, target) => h('div', {class: 'qi'},
    h('span', {class: 'qi-ic ' + tone}, icon(iconName)),
    h('div', {class: 'qi-t'}, h('b', {text: title}), h('span', {text: note})),
    button(t('Открыть'), () => openSection(target, true), 'btn sec sm'));

  async function loadOverview() {
    const [dashboard, analytics, cabinet, p2pAccess, p2p] = await Promise.allSettled([
      request('/api/admin/dashboard'), request('/api/admin/analytics'),
      request('/api/admin/access-requests?kind=cabinet&page=0'), request('/api/admin/access-requests?kind=p2p&page=0'), request('/api/admin/p2p'),
    ]);
    kpis.replaceChildren();
    if (dashboard.status === 'fulfilled') {
      const d = dashboard.value;
      const panelState = {available: t('доступна'), unavailable: t('недоступна'), not_configured: t('не настроена')}[d.panel] || d.panel;
      kpis.append(kpi(t('Пользователей в боте'), d.users), kpi(t('Активных подписок по данным бота'), d.active_cached, t('Из них триалов по данным бота') + ': ' + d.trial_cached),
        analytics.status === 'fulfilled' ? kpi(t('Выручка за 30 дней'), money(analytics.value.days_30_rub), t('Оплаченных записей') + ': ' + analytics.value.payments_30) : null,
        kpi(t('Связь с панелью'), panelState, null, d.panel === 'available' ? 'good' : d.panel === 'unavailable' ? 'bad' : 'mut'));
    } else kpis.append(muted(t('Не удалось загрузить состояние пользователей и панели.')));
    if (analytics.status === 'fulfilled') {
      const d = analytics.value;
      const methods = Object.entries(d.methods || {}).sort((a, b) => b[1] - a[1]);
      const totalCount = methods.reduce((sum, [, n]) => sum + n, 0) || 1;
      sales.replaceChildren(
        h('div', {class: 'tiles'},
          h('div', {class: 'tile'}, h('span', {text: t('Сегодня')}), h('b', {text: money(d.today_rub)}), h('small', {text: t('оплат: ') + d.payments_today})),
          h('div', {class: 'tile'}, h('span', {text: t('7 дней')}), h('b', {text: money(d.days_7_rub)}), h('small', {text: t('оплат: ') + d.payments_7})),
          h('div', {class: 'tile'}, h('span', {text: t('30 дней')}), h('b', {text: money(d.days_30_rub)}), h('small', {text: t('оплат: ') + d.payments_30}))),
        h('dl', {class: 'kv'}, h('dt', {text: t('Конверсия, %')}), h('dd', {text: Number(d.conversion).toFixed(1)}),
          h('dt', {text: t('Популярный срок, месяцев')}), h('dd', {text: String(d.popular_months || '—')})),
        methods.length ? h('div', {class: 'bars-h'}, ...methods.slice(0, 5).map(([method, count]) => h('div', {class: 'bar-row'}, h('span', {text: method}),
          h('div', {class: 'meter'}, h('i', {style: {width: (count / totalCount * 100).toFixed(1) + '%'}})), h('b', {text: String(count)})))) : null);
    } else sales.replaceChildren(muted(t('Не удалось загрузить выручку.')));
    attention.replaceChildren();
    if (p2p.status === 'fulfilled') {
      const items = p2p.value.items || [];
      emit('p2p-count', items.length);
      if (items.length) attention.append(attentionItem('hand', 'warn', t('Ручные платежи'), t('Заявок на проверке: ') + items.length, 'p2p'));
    }
    let requests = 0;
    for (const [kind, result] of [['cabinet', cabinet], ['p2p', p2pAccess]]) {
      if (result.status !== 'fulfilled') continue;
      emit('access-requests-count', {kind, total: result.value.total});
      requests += result.value.total;
    }
    if (requests) attention.append(attentionItem('inbox', 'accent', t('Заявки на доступ'), t('Ожидают решения: ') + requests, 'requests'));
    if (!attention.children.length) attention.append(h('div', {class: 'empty'}, icon('shield'), h('span', {text: t('Ничего не ждёт решения.')})));
  }
  async function loadSystem() {
    system.replaceChildren(muted(t('Загрузка…')));
    try {
      const d = await request('/api/admin/system-status');
      system.replaceChildren();
      if (!d.configured) {
        system.append(muted(t('Бот не настроен.')));
        return;
      }
      system.append(h('div', {class: 'tiles'},
        h('div', {class: 'tile'}, h('span', {text: t('База')}), h('b', {text: d.database})),
        h('div', {class: 'tile'}, h('span', {text: t('Режим панели')}), h('b', {text: d.panel_mode})),
        h('div', {class: 'tile'}, h('span', {text: t('Способы оплаты')}), h('b', {text: d.methods || '—'})),
        h('div', {class: 'tile'}, h('span', {text: t('Пользователей в панели')}), h('b', {text: d.panel_available ? String(d.panel_users) : t('Статистика панели недоступна.')}))));
      if (d.resources) system.append(h('pre', {class: 'code', text: d.resources}));
    } catch (e) {
      system.textContent = t('Не удалось загрузить состояние системы.');
    }
  }
  const load = () => Promise.all([loadOverview().catch(() => { kpis.textContent = t('Не удалось загрузить обзор.'); }), loadSystem()]);
  refresh.onclick = async () => {
    refresh.disabled = true;
    await load();
    refresh.disabled = false;
  };
  section({id: 'overview', group: 'overview', title: 'Обзор', icon: 'home', cards: [overviewCards], load});
}
