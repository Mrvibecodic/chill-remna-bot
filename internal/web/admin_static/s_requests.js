'use strict';
// Заявки на доступ: кабинет и ручные переводы.

{
  const accessRequestSections = {cabinet: 'Доступ в кабинет', p2p: 'Доступ к ручным переводам'};
  const kindTabs = h('div', {class: 'seg', role: 'tablist', 'aria-label': t('Тип заявки')});
  // Счётчик вида заявки среди общих счётчиков меню.
  const pendingKey = {cabinet: 'cabinet', p2p: 'p2p_access'};
  let kind = 'cabinet';
  let shownTotal = 0;
  const refresh = button(t('Обновить'), null, 'btn sec');
  const list = h('div', {class: 'list'});
  const status = statusLine();
  const pages = pager(() => loadAccessRequests(), {caption: () => ''});
  const requestsCard = card(h('div', {class: 'toolbar'}, kindTabs, refresh), status, list, pages.el);
  // Число ждущих на вкладке — из общих счётчиков меню.
  const tabCounts = {};
  on('pending', counts => {
    for (const [value, key] of Object.entries(pendingKey)) {
      const badge = tabCounts[value];
      if (badge) {
        badge.textContent = counts[key] ? String(counts[key]) : '';
        badge.hidden = !counts[key];
      }
    }
  });
  for (const [value, label] of Object.entries(accessRequestSections)) {
    tabCounts[value] = h('span', {class: 'cnt', hidden: true});
    const tab = h('button', {type: 'button', role: 'tab', 'aria-selected': String(value === kind)}, h('span', {text: t(label)}), tabCounts[value]);
    tab.onclick = () => {
      kind = value;
      for (const x of kindTabs.children) x.setAttribute('aria-selected', String(x === tab));
      pages.page = 0;
      loadAccessRequests();
    };
    kindTabs.append(tab);
  }
  const seq = sequence();
  async function loadAccessRequests() {
    const current = seq();
    const requestKind = kind, requestPage = pages.page;
    pages.busy();
    status.textContent = t('Загрузка…');
    list.replaceChildren();
    try {
      const data = await request('/api/admin/access-requests?kind=' + encodeURIComponent(requestKind) + '&page=' + requestPage);
      if (!current()) return;
      if (!data.items.length && requestPage > 0) {
        pages.page = Math.max(0, Math.min(requestPage - 1, Math.ceil(data.total / 20) - 1));
        await loadAccessRequests();
        return;
      }
      shownTotal = data.total;
      setPending({[pendingKey[requestKind]]: data.total});
      status.textContent = data.total ? t('Ожидают решения: ') + data.total : t('Нет заявок.');
      pages.show(requestPage, data.total);
      for (const item of data.items) {
        const person = {id: item.user_id, name: item.name, username: item.username, email: item.email};
        const decisionButtons = [];
        const actions = h('div', {class: 'actions'}, button(t('Карточка'), () => openUser(item.user_id).catch(() => uiAlert(t('Не удалось открыть карточку.'))), 'btn sec sm'));
        for (const enabled of [true, false]) {
          const action = enabled ? t('Одобрить') : t('Отклонить');
          const decision = button(action, null, enabled ? 'btn sm' : 'btn sec sm danger-text');
          decisionButtons.push(decision);
          decision.onclick = async () => {
            if (!await uiConfirm(action + t(' заявку пользователя ') + personName(person) + '?', {ok: action, danger: !enabled})) return;
            for (const b of decisionButtons) b.disabled = true;
            try {
              await request('/api/admin/access-requests/decide', {kind: requestKind, user_id: item.user_id, requested_at: item.requested_at, approve: enabled});
            } catch (error) {
              if (error.data?.decided) {
                uiAlert(t('Заявку уже обработали. Список обновлён.'));
              } else {
                status.textContent = t('Не удалось сохранить решение.');
                for (const b of decisionButtons) b.disabled = false;
                return;
              }
            }
            await loadAccessRequests().catch(() => { status.textContent = t('Решение сохранено, но список не обновился.'); });
          };
          actions.append(decision);
        }
        // Откуда человек: кто пригласил, по какому приглашению, когда пришёл.
        const origin = h('span', {class: 'req-origin'});
        if (item.referrer) origin.append(t('пригласил '), personLink(item.referrer));
        if (item.invite) origin.append((item.referrer ? ' · ' : '') + t('приглашение ') + item.invite);
        if (!item.referrer && !item.invite) origin.append(t('пришёл сам'));
        if (item.joined_at) origin.append(' · ' + t('в боте с ') + dateOnly(item.joined_at));
        list.append(h('div', {class: 'row'}, h('div', {class: 'urow-flat'}, avatar(personName(person)), h('div', {class: 'row-main'}, h('b', {text: personName(person)}),
          h('span', {class: 'muted', text: personNote(person) + ' · ' + t('заявка ') + dateTime(item.requested_at)}), origin)), actions));
      }
    } catch (_) {
      if (current()) {
        status.textContent = t('Не удалось загрузить заявки.');
        pages.fail(requestPage);
      }
    }
  }
  refresh.onclick = loadAccessRequests;
  reloadOnPending('requests', counts => counts[pendingKey[kind]] !== shownTotal, loadAccessRequests);
  section({id: 'requests', group: 'users', title: 'Заявки на доступ', icon: 'inbox', cards: [requestsCard], load: loadAccessRequests, reloadOnOpen: true});
}
