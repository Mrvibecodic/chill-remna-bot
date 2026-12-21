'use strict';
// Обзор: пользователи, подписки, выручка, что ждёт решения, состояние системы.

{
  const kpis = h('div', {class: 'kpis'});
  const sales = h('div');
  const attention = h('div', {class: 'queue'});
  const expiring = h('div', {class: 'soon'});
  const system = h('div', {class: 'sys'});
  const refresh = h('button', {type: 'button', class: 'btn sec'}, icon('refresh'), h('span', {text: t('Обновить')}));
  const panelBadge = h('span', {class: 'pill panel-badge', hidden: true});
  const attentionCard = group(t('Требует внимания'), null, attention, expiring);
  attentionCard.classList.add('attn');
  const overviewCards = h('div', {class: 'overview'},
    h('div', {class: 'overview-head'}, muted(t('Число подписок и триалов основано на сохранённых ботом сроках и может отличаться от панели.')), panelBadge, refresh),
    kpis,
    h('div', {class: 'two'}, attentionCard,
      toolGroup(t('Продажи'), null, [h('a', {href: '#analytics', class: 'link', text: t('Аналитика →')})], sales)),
    group(t('Состояние системы'), null, system));
  const kpi = (label, value, note, extra) => h('div', {class: 'card kpi'},
    h('div', {class: 'kpi-l'}, h('span', {text: label})),
    h('div', {class: 'kpi-v'}, value instanceof Node ? value : String(value)), note ? h('div', {class: 'kpi-d', text: note}) : null, extra || null);
  // Разбивка пользователей: число и подпись, ненулевые «тревожные» группы
  // подсвечены. Число ведёт на список этих людей.
  const split = items => h('div', {class: 'kpi-split'}, ...items.filter(Boolean).map(([label, value, filter, tone]) =>
    h('a', {class: 'ks' + (value && tone ? ' ' + tone : ''), href: '#users/' + filter}, h('b', {text: String(value || 0)}), h('span', {text: label}))));
  const showPanel = state => {
    const tone = {available: 'good', unavailable: 'bad'}[state] || '';
    const text = {available: t('Панель доступна'), unavailable: t('Панель недоступна'), not_configured: t('Панель не настроена')}[state] || state;
    panelBadge.className = 'pill panel-badge' + (tone ? ' ' + tone : '');
    panelBadge.title = t('Связь с панелью');
    panelBadge.replaceChildren(h('span', {class: 'dot' + (tone ? ' ' + tone : '')}), h('span', {text}));
    panelBadge.hidden = false;
  };
  const attentionItem = (iconName, tone, title, note, target) => h('div', {class: 'qi'},
    h('span', {class: 'qi-ic ' + tone}, icon(iconName)),
    h('div', {class: 'qi-t'}, h('b', {text: title}), h('span', {text: note})),
    button(t('Открыть'), () => openSection(target, true), 'btn sec sm'));

  // Что ждёт решения или идёт не так: заявки — по счётчикам меню (они
  // обновляются сами), остальное — по последней загрузке обзора.
  let pending = null;
  let signals = null;
  // Бэкап просрочен: с последнего прошло больше двух интервалов (или его не было).
  function backupLate(d) {
    if (!d.backup_hours) return false;
    const last = new Date(d.backup_last_at).getTime();
    return !Number.isFinite(last) || Date.now() - last > d.backup_hours * 2 * 3600000;
  }
  function showAttention() {
    attention.replaceChildren();
    const counts = pending || {};
    if (counts.p2p) attention.append(attentionItem('hand', 'warn', t('Ручные платежи'), t('Заявок на проверке: ') + counts.p2p, 'p2p'));
    const requests = (counts.cabinet || 0) + (counts.p2p_access || 0);
    if (requests) attention.append(attentionItem('inbox', 'accent', t('Заявки на доступ'), t('Ожидают решения: ') + requests, 'requests'));
    const d = signals;
    if (d) {
      if (d.panel === 'unavailable') attention.append(attentionItem('plug', 'bad', t('Панель недоступна'), t('Бот не может выдавать и продлевать подписки.'), 'panel'));
      if (d.pay_errors_24h) attention.append(attentionItem('receipt', 'warn', t('Ошибки платежей'), t('За сутки: ') + d.pay_errors_24h, 'payments'));
      if (d.autopay_failed) attention.append(attentionItem('card', 'warn', t('Автоплатежи не прошли'), t('Пользователей с неудачной попыткой: ') + d.autopay_failed, 'payments'));
      if (backupLate(d)) {
        attention.append(attentionItem('upload', 'warn', t('Бэкап давно не делался'),
          d.backup_last_at ? t('Последний: ') + dateTime(d.backup_last_at) : t('Бэкапов ещё не было.'), 'backup'));
      }
      if (d.update_available) attention.append(attentionItem('refresh', 'accent', t('Доступно обновление'), t('Вышла новая сборка бота.'), 'updates'));
    }
    if (!attention.children.length) attention.append(h('div', {class: 'empty'}, icon('shield'), h('span', {text: t('Ничего не ждёт решения.')})));
  }
  on('pending', counts => {
    pending = counts;
    showAttention();
  });
  // Ближайшие истекающие подписки — именами, со ссылкой на всех.
  function showExpiring(list) {
    expiring.replaceChildren();
    if (!list?.length) return;
    expiring.append(h('div', {class: 'soon-head'}, text('h3', t('Истекают в ближайшие 3 дня')), h('a', {href: '#users/expiring', class: 'link', text: t('Все →')})),
      ...list.map(item => h('div', {class: 'soon-row'}, personLink(item.user), h('span', {class: 'muted', text: dateTime(item.expires)}))));
  }

  // Выручка за 30 дней графиком под плитками.
  const moscowDay = days => new Intl.DateTimeFormat('en-CA', {timeZone: 'Europe/Moscow', year: 'numeric', month: '2-digit', day: '2-digit'}).format(Date.now() - days * 86400000);
  async function salesChart() {
    try {
      const d = await request('/api/admin/analytics/period?from=' + moscowDay(29) + '&to=' + moscowDay(0));
      return d.revenue_rub > 0 ? h('div', {class: 'sub'}, text('h3', t('Выручка за 30 дней')), revenueChart(d.days)) : null;
    } catch (_) {
      return null;
    }
  }

  async function loadOverview() {
    const [dashboard, analytics, counts, chart] = await Promise.allSettled([
      request('/api/admin/dashboard'), request('/api/admin/analytics'), request('/api/admin/pending-counts'), salesChart(),
    ]);
    kpis.replaceChildren();
    if (dashboard.status === 'fulfilled') {
      const d = dashboard.value;
      showPanel(d.panel);
      signals = d;
      showExpiring(d.expiring_soon);
      const fresh = d.new_7 !== undefined ? t('новых: сегодня ') + (d.new_today || 0) + t(', за 7 дней ') + (d.new_7 || 0) : null;
      const users = kpi(t('Пользователей в боте'), d.users, fresh, split([
        [t('без подписки'), d.no_sub, 'none'],
        [t('заблокированы'), d.blocked, 'blocked', 'bad'],
        d.access_closed ? [t('ждут доступа'), d.pending, 'pending', 'warn'] : null,
        d.grace_enabled || d.grace ? [t('в грейсе'), d.grace, 'grace', 'warn'] : null,
      ]));
      users.classList.add('kpi-users');
      kpis.append(users, kpi(t('Активных подписок'), h('a', {href: '#users/active', text: String(d.active_cached)}), null, split([
        [t('пробные'), d.trial_cached, 'trial'],
        [t('истекают за 3 дня'), d.expiring, 'expiring', 'warn'],
      ])));
      // append(null) вставил бы текст «null»: карточку выручки добавляем, только если она есть.
      if (analytics.status === 'fulfilled') kpis.append(kpi(t('Выручка за 30 дней'), rub(analytics.value.days_30_rub), t('Оплаченных записей') + ': ' + analytics.value.payments_30));
    } else {
      panelBadge.hidden = true;
      signals = null;
      showExpiring(null);
      kpis.append(muted(t('Не удалось загрузить состояние пользователей и панели.')));
    }
    showAttention();
    // Выручка не загрузилась — две карточки без пустой колонки справа.
    kpis.classList.toggle('pair', kpis.children.length === 2);
    if (analytics.status === 'fulfilled') {
      const d = analytics.value;
      sales.replaceChildren(
        h('div', {class: 'tiles'},
          tile(t('Сегодня'), rub(d.today_rub), t('оплат: ') + d.payments_today),
          tile(t('7 дней'), rub(d.days_7_rub), t('оплат: ') + d.payments_7),
          tile(t('30 дней'), rub(d.days_30_rub), t('оплат: ') + d.payments_30)),
        chart.status === 'fulfilled' && chart.value ? chart.value : '',
        h('dl', {class: 'kv'},
          h('dt', {text: t('Конверсия за всё время'), title: t('Доля пользователей бота, которые хоть раз платили.')}), h('dd', {text: Number(d.conversion).toFixed(1) + '%'}),
          h('dt', {text: t('Популярный срок за всё время')}), h('dd', {text: d.popular_months ? d.popular_months + t(' мес.') : '—'})),
        Object.keys(d.methods || {}).length ? h('div', {class: 'sub'}, text('h3', t('Оплат по способам за всё время')), methodBars(d.methods, 5)) : '');
    } else sales.replaceChildren(muted(t('Не удалось загрузить выручку.')));
    if (counts.status === 'fulfilled') setPending(counts.value);
    else attention.prepend(muted(t('Не удалось загрузить заявки.')));
  }

  // Ресурсы сервера плитками: память со шкалой, процессор, нагрузка.
  function resourceTiles(r) {
    if (!r || !r.cores) return '';
    const memory = h('div', {class: 'tile'}, h('span', {text: r.memory_scope === 'container' ? t('Память контейнера') : t('Память процесса')}),
      h('b', {text: bytesShort(r.memory_used) + (r.memory_limit ? t(' из ') + bytesShort(r.memory_limit) : '')}));
    if (r.memory_limit) {
      const share = Math.min(100, r.memory_used / r.memory_limit * 100);
      memory.append(h('div', {class: 'meter' + (share > 85 ? ' bad' : '')}, h('i', {style: {width: share.toFixed(1) + '%'}})));
    }
    return h('div', {class: 'tiles'}, memory,
      tile(t('Процессор'), r.cpu_percent === null || r.cpu_percent === undefined ? t('ядер: ') + r.cores : Number(r.cpu_percent).toFixed(1) + '%',
        r.cpu_percent === null || r.cpu_percent === undefined ? null : t('ядер: ') + r.cores),
      r.load_avg ? tile(t('Нагрузка ВМ (1, 5, 15 мин)'), r.load_avg) : null);
  }
  const bytesShort = value => {
    const n = Number(value) || 0;
    if (n >= GIB) return gigabytes(n);
    return Math.round(n / 1048576).toLocaleString(adminLocale) + t(' МБ');
  };
  const panelModeName = mode => ({local: t('На этом сервере'), remote: t('Удалённая')}[mode] || mode || '—');
  const databaseName = kind => ({sqlite: 'SQLite', postgres: 'PostgreSQL'}[kind] || kind || '—');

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
        tile(t('База'), databaseName(d.database)), tile(t('Режим панели'), panelModeName(d.panel_mode)), tile(t('Способы оплаты'), d.methods || '—'),
        tile(t('Пользователей в панели'), d.panel_available ? d.panel_users : t('Статистика панели недоступна.'))),
      resourceTiles(d.resources));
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
