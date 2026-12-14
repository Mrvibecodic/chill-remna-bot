'use strict';
// Обзор: пользователи, подписки, выручка, что ждёт решения, состояние системы.

{
  const kpis = h('div', {class: 'kpis'});
  const sales = h('div');
  const attention = h('div', {class: 'queue'});
  const system = h('div', {class: 'sys'});
  const refresh = h('button', {type: 'button', class: 'btn sec'}, icon('refresh'), h('span', {text: t('Обновить')}));
  const panelBadge = h('span', {class: 'pill panel-badge', hidden: true});
  const attentionCard = group(t('Требует внимания'), null, attention);
  attentionCard.classList.add('attn');
  const overviewCards = h('div', {class: 'overview'},
    h('div', {class: 'overview-head'}, muted(t('Число подписок и триалов основано на сохранённых ботом сроках и может отличаться от панели.')), panelBadge, refresh),
    kpis,
    h('div', {class: 'two'}, attentionCard,
      toolGroup(t('Продажи'), null, [h('a', {href: '#analytics', class: 'link', text: t('Аналитика →')})], sales)),
    group(t('Состояние системы'), null, system));
  const kpi = (label, value, note, extra) => h('div', {class: 'card kpi'},
    h('div', {class: 'kpi-l'}, h('span', {text: label})),
    h('div', {class: 'kpi-v', text: String(value)}), note ? h('div', {class: 'kpi-d', text: note}) : null, extra || null);
  // Разбивка пользователей: число и подпись, ненулевые «тревожные» группы подсвечены.
  const split = items => h('div', {class: 'kpi-split'}, ...items.filter(Boolean).map(([label, value, tone]) =>
    h('span', {class: 'ks' + (value && tone ? ' ' + tone : '')}, h('b', {text: String(value || 0)}), h('span', {text: label}))));
  const showPanel = state => {
    const tone = {available: 'good', unavailable: 'bad'}[state] || '';
    const text = {available: t('Панель доступна'), unavailable: t('Панель недоступна'), not_configured: t('Панель не настроена')}[state] || state;
    panelBadge.className = 'pill panel-badge' + (tone ? ' ' + tone : '');
    panelBadge.title = t('Связь с панелью');
    panelBadge.replaceChildren(h('span', {class: 'dot' + (tone ? ' ' + tone : '')}), h('span', {text}));
    panelBadge.hidden = false;
  };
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
      showPanel(d.panel);
      const users = kpi(t('Пользователей в боте'), d.users, null, split([
        [t('без подписки'), d.no_sub],
        [t('заблокированы'), d.blocked, 'bad'],
        d.access_closed ? [t('ожидают одобрения'), d.pending, 'warn'] : null,
        d.grace_enabled || d.grace ? [t('в грейсе'), d.grace, 'warn'] : null,
      ]));
      users.classList.add('kpi-users');
      kpis.append(users, kpi(t('Активных подписок'), d.active_cached, t('Из них триалов') + ': ' + d.trial_cached));
      // append(null) вставил бы текст «null»: карточку выручки добавляем, только если она есть.
      if (analytics.status === 'fulfilled') kpis.append(kpi(t('Выручка за 30 дней'), money(analytics.value.days_30_rub), t('Оплаченных записей') + ': ' + analytics.value.payments_30));
    } else {
      panelBadge.hidden = true;
      kpis.append(muted(t('Не удалось загрузить состояние пользователей и панели.')));
    }
    // Выручка не загрузилась — две карточки без пустой колонки справа.
    kpis.classList.toggle('pair', kpis.children.length === 2);
    if (analytics.status === 'fulfilled') {
      const d = analytics.value;
      sales.replaceChildren(
        h('div', {class: 'tiles'},
          tile(t('Сегодня'), money(d.today_rub), t('оплат: ') + d.payments_today),
          tile(t('7 дней'), money(d.days_7_rub), t('оплат: ') + d.payments_7),
          tile(t('30 дней'), money(d.days_30_rub), t('оплат: ') + d.payments_30)),
        h('dl', {class: 'kv'}, h('dt', {text: t('Конверсия, %')}), h('dd', {text: Number(d.conversion).toFixed(1)}),
          h('dt', {text: t('Популярный срок, месяцев')}), h('dd', {text: String(d.popular_months || '—')})),
        Object.keys(d.methods || {}).length ? methodBars(d.methods, 5) : '');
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
        tile(t('База'), d.database), tile(t('Режим панели'), d.panel_mode), tile(t('Способы оплаты'), d.methods || '—'),
        tile(t('Пользователей в панели'), d.panel_available ? d.panel_users : t('Статистика панели недоступна.'))));
      if (d.resources) system.append(h('pre', {class: 'code', text: d.resources}));
    } catch (e) {
      system.textContent = t('Не удалось загрузить состояние системы.');
    }
  }
  const load = () => Promise.all([loadOverview().catch(() => { kpis.classList.remove('pair'); kpis.replaceChildren(muted(t('Не удалось загрузить обзор.'))); }), loadSystem()]);
  refresh.onclick = async () => {
    refresh.disabled = true;
    await load();
    refresh.disabled = false;
  };
  section({id: 'overview', group: 'overview', title: 'Обзор', icon: 'home', cards: [overviewCards], load});
}
