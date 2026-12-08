'use strict';
// Заявки на доступ: кабинет и ручные переводы.

{
  const accessRequestSections = {cabinet: 'Доступ в кабинет', p2p: 'Доступ к ручным переводам'};
  const kindTabs = h('div', {class: 'seg', role: 'tablist', 'aria-label': t('Тип заявки')});
  let kind = 'cabinet';
  const refresh = button(t('Обновить'), null, 'btn sec');
  const list = h('div', {class: 'list'});
  const status = statusLine();
  const prev = button(t('Назад'), null, 'btn sec sm'), next = button(t('Вперёд'), null, 'btn sec sm');
  const requestsCard = card('', h('div', {class: 'toolbar'}, kindTabs, refresh), status, list, h('div', {class: 'pager'}, h('span'), h('div', {class: 'pager-buttons'}, prev, next)));
  for (const [value, label] of Object.entries(accessRequestSections)) {
    const tab = h('button', {type: 'button', role: 'tab', text: t(label), 'aria-selected': String(value === kind)});
    tab.onclick = () => {
      kind = value;
      for (const x of kindTabs.children) x.setAttribute('aria-selected', String(x === tab));
      page = 0;
      loadAccessRequests();
    };
    kindTabs.append(tab);
  }
  let page = 0;
  const seq = sequence();
  async function loadAccessRequests() {
    const current = seq();
    const requestKind = kind, requestPage = page;
    prev.disabled = next.disabled = true;
    status.textContent = t('Загрузка…');
    list.replaceChildren();
    try {
      const data = await request('/api/admin/access-requests?kind=' + encodeURIComponent(requestKind) + '&page=' + requestPage);
      if (!current()) return;
      if (!data.items.length && requestPage > 0) {
        page = Math.max(0, Math.min(requestPage - 1, Math.ceil(data.total / 20) - 1));
        await loadAccessRequests();
        return;
      }
      emit('access-requests-count', {kind: requestKind, total: data.total});
      status.textContent = data.total ? t('Ожидают решения: ') + data.total : t('Нет заявок.');
      prev.disabled = requestPage === 0;
      next.disabled = (requestPage + 1) * 20 >= data.total;
      for (const item of data.items) {
        const name = item.name || (item.username ? '@' + item.username : item.user_id);
        const when = new Date(item.requested_at).toLocaleString(document.documentElement.lang);
        const decisionButtons = [];
        const actions = h('div', {class: 'actions'}, button(t('Карточка'), () => openUser(item.user_id).catch(() => uiAlert(t('Не удалось открыть карточку.'))), 'btn sec sm'));
        for (const enabled of [true, false]) {
          const action = enabled ? t('Одобрить') : t('Отклонить');
          const decision = button(action, null, enabled ? 'btn sm' : 'btn sec sm danger-text');
          decisionButtons.push(decision);
          decision.onclick = async () => {
            if (!await uiConfirm(action + t(' заявку пользователя ') + item.user_id + '?', {ok: action, danger: !enabled})) return;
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
        list.append(h('div', {class: 'row'}, h('div', {class: 'urow-flat'}, avatar(name), h('div', {class: 'row-main'}, h('b', {text: name}),
          h('span', {class: 'muted', text: t('ID ') + item.user_id + ' · ' + when}))), actions));
      }
    } catch (_) {
      if (current()) {
        status.textContent = t('Не удалось загрузить заявки.');
        prev.disabled = requestPage === 0;
      }
    }
  }
  refresh.onclick = loadAccessRequests;
  prev.onclick = () => { if (page > 0) { page--; loadAccessRequests(); } };
  next.onclick = () => { page++; loadAccessRequests(); };
  section({id: 'requests', group: 'users', title: 'Заявки на доступ', icon: 'inbox', cards: [requestsCard], load: loadAccessRequests, reloadOnOpen: true});
}
