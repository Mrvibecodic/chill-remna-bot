'use strict';
// Доступ к боту: режим, приглашения, белый список.

{
  const accessSelect = h('select', {'aria-label': t('Режим доступа')},
    option('public', t('Открыт всем')), option('invite', t('По приглашениям')), option('whitelist', t('Белый список')));
  const keep = checkbox(t('Сохранить доступ существующим пользователям при закрытии'));
  const accessSave = button(t('Применить режим'), null, 'btn');
  const ref = checkbox(t('Реферальная ссылка открывает доступ (режим «По приглашениям»)'));
  ref.input.disabled = true;
  const refAccessNote = h('small', {class: 'muted'});
  const accessStatus = statusLine();
  const accessCard = columns([group(t('Режим доступа'), null, field(t('Режим'), accessSelect), keep.wrap, accessStatus, h('div', {class: 'actions'}, accessSave))],
    [group(t('Рефералы'), null, ref.wrap, refAccessNote)]);
  function showRefAccessNote(d) {
    refAccessNote.textContent = d.ref_access && !d.referral_enabled
      ? t('Рефералка выключена — настройка не действует, пока её не включить.')
      : t('Новичок по ссылке человека с доступом получает доступ сам. Ссылка администратора вход не открывает.');
  }
  const loadAccess = gatedLoad('loadAccess', async () => {
    const d = await request('/api/admin/access-mode');
    accessSelect.value = d.mode;
    ref.input.checked = !!d.ref_access;
    ref.input.disabled = false;
    showRefAccessNote(d);
    emit('access-mode', d.mode);
  });
  needsLoad('loadAccess', accessSave);
  ref.input.onchange = async () => {
    const want = ref.input.checked;
    ref.input.disabled = true;
    try {
      await request('/api/admin/access-mode/ref', {enabled: want});
    } catch (e) {
      ref.input.checked = !want;
      uiAlert(t('Не удалось сохранить настройку.'));
    }
    try {
      await loadAccess();
    } catch (e) {
      refAccessNote.textContent = t('Не удалось обновить состояние. Обновите страницу.');
    }
  };
  accessSave.onclick = async () => {
    if (!await uiConfirm(t('Изменить режим доступа к боту? Проверьте, сохранять ли доступ существующим пользователям.'))) return;
    accessSave.disabled = true;
    let d;
    try {
      d = await request('/api/admin/access-mode', {mode: accessSelect.value, keep_existing: keep.input.checked, confirm: true});
    } catch (e) {
      uiAlert(t('Не удалось подтвердить изменение. Проверьте режим и белый список в боте.'));
      accessSave.disabled = false;
      return;
    }
    uiAlert(t('Режим изменён. Доступ сохранён пользователям: ') + d.granted);
    await loadAccess().catch(() => { accessStatus.textContent = t('Режим изменён, но состояние не обновилось. Обновите страницу.'); });
    accessSave.disabled = false;
  };
  section({id: 'access', group: 'users', title: 'Режим доступа', icon: 'key', cards: [accessCard],
    load: () => loadAccess().catch(() => { accessStatus.textContent = t('Не удалось загрузить режим доступа.'); })});
}

{
  // Приглашения.
  const inviteDays = h('input', {type: 'number', min: '0', value: '0', inputMode: 'numeric', 'aria-label': t('Срок в днях')});
  const inviteUses = h('input', {type: 'number', min: '0', value: '0', inputMode: 'numeric', 'aria-label': t('Число использований')});
  const inviteCreate = button(t('Создать приглашение'), null, 'btn');
  const inviteList = h('div', {class: 'list'});
  const invitesCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Создать приглашение'), null, fields(field(t('Срок в днях (0 — без ограничения)'), inviteDays), field(t('Число использований (0 — без ограничения)'), inviteUses)),
      h('div', {class: 'actions'}, inviteCreate))),
    h('div', {class: 'col'}, card('', inviteList)));
  async function loadInvites() {
    const d = await request('/api/admin/invites');
    inviteList.replaceChildren();
    for (const inv of d.items || []) {
      const info = h('div', {class: 'row-main'},
        h('b', {text: inv.Code}),
        h('span', {class: inv.Revoked ? 'pill mut' : 'pill good', text: inv.Revoked ? t('отозвано') : t('действует или срок истёк')}),
        h('span', {class: 'muted', text: t('Использовано: ') + inv.Used + '/' + (inv.MaxUses || '∞') + t(' · срок: ') + (inv.ExpiresAt || t('без ограничения'))}));
      if (d.bot_username) {
        info.append(h('a', {href: 'https://t.me/' + encodeURIComponent(d.bot_username) + '?start=inv_' + encodeURIComponent(inv.Code), target: '_blank', rel: 'noopener noreferrer', text: t('Ссылка')}));
      }
      const controls = h('div', {class: 'actions'});
      for (const [action, label] of [['revoke', 'Отозвать'], ['delete', 'Удалить']]) {
        controls.append(button(t(label), async () => {
          if (!await uiConfirm(t(label) + t(' приглашение ') + inv.Code + '?', {ok: t(label), danger: true})) return;
          try {
            await request('/api/admin/invites/' + encodeURIComponent(inv.Code) + '/' + action, {confirm: true});
            await loadInvites();
          } catch (e) {
            uiAlert(t('Операция не выполнена.'));
          }
        }, 'btn sec sm' + (action === 'delete' ? ' danger-text' : '')));
      }
      controls.append(button(t('Использования'), async () => {
        try {
          const raw = await uiPrompt(t('Номер страницы использований'), '1');
          if (raw === null) return;
          const page = Number(raw) - 1;
          if (!Number.isInteger(page) || page < 0) throw Error('invalid page');
          const x = await request('/api/admin/invites/' + encodeURIComponent(inv.Code) + '/uses?page=' + page);
          uiAlert(t('Всего: ') + x.total + '\n' + x.items.map(u => u.id + ' · ' + u.created_at).join('\n'));
        } catch (e) {
          uiAlert(t('Не удалось загрузить список.'));
        }
      }, 'btn sec sm'));
      inviteList.append(h('div', {class: 'row'}, info, controls));
    }
    if (!(d.items || []).length) inviteList.append(muted(t('Приглашений нет.')));
  }
  inviteCreate.onclick = async () => {
    if (!filledNumbers(inviteDays, inviteUses)) return;
    inviteCreate.disabled = true;
    let d;
    try {
      d = await request('/api/admin/invites', {days: Number(inviteDays.value), uses: Number(inviteUses.value)});
    } catch (e) {
      uiAlert(t('Не удалось создать приглашение.'));
      return;
    } finally {
      inviteCreate.disabled = false;
    }
    uiAlert(t('Создано: ') + (d.link || d.invite?.Code || ''));
    await loadInvites().catch(() => { inviteList.textContent = t('Приглашение создано, но список не обновился. Обновите страницу.'); });
  };
  section({id: 'invites', group: 'users', title: 'Приглашения', icon: 'ticket', cards: [invitesCard],
    load: () => loadInvites().catch(() => { inviteList.textContent = t('Не удалось загрузить приглашения.'); })});
}

{
  // Белый список.
  const whiteInput = h('textarea', {rows: 4, placeholder: t('ID через пробел или запятую')});
  const whiteAdd = button(t('Добавить ID'), null, 'btn');
  const whiteClear = button(t('Очистить весь список'), null, 'btn sec danger-text');
  const whiteItems = h('div', {class: 'list'});
  const whitePrev = button(t('Назад'), null, 'btn sec sm'), whiteNext = button(t('Вперёд'), null, 'btn sec sm');
  const whitePage = h('span');
  const whiteCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Добавить ID'), null, field(t('ID через пробел или запятую'), whiteInput), h('div', {class: 'actions'}, whiteAdd, h('div', {class: 'sp'}), whiteClear))),
    h('div', {class: 'col'}, card('', whiteItems, h('div', {class: 'pager'}, whitePage, h('div', {class: 'pager-buttons'}, whitePrev, whiteNext)))));
  let whitePageNo = 0, whiteTotal = 0;
  const whiteSeq = sequence();
  async function loadWhitelist() {
    const current = whiteSeq(), page = whitePageNo;
    let d;
    try {
      d = await request('/api/admin/whitelist?page=' + page);
    } catch (e) {
      if (current()) throw e;
      return;
    }
    if (!current()) return;
    whiteTotal = d.total;
    whiteItems.replaceChildren();
    const users = (d.users || []).map(u => ({id: u.id, label: u.name || u.username || u.id}));
    const ids = (d.ids || []).map(id => ({id, label: id + t(' · ожидает регистрации')}));
    for (const item of [...users, ...ids]) {
      const del = button(t('Удалить'), async () => {
        if (!await uiConfirm(t('Убрать ') + item.id + t(' из белого списка?'), {ok: t('Удалить'), danger: true})) return;
        try {
          const result = await request('/api/admin/whitelist/' + encodeURIComponent(item.id) + '/remove', {});
          if (result.partial) uiAlert(t(whitelistPartialMessage));
          await loadWhitelist();
        } catch (e) {
          uiAlert(t('Операция не выполнена или выполнена частично. Проверьте список.'));
        }
      }, 'btn sec sm');
      whiteItems.append(h('div', {class: 'row'}, h('span', {text: item.label + ' · ' + item.id}), del));
    }
    whitePage.textContent = t('Страница ') + (page + 1) + t(' · зарегистрированных ') + whiteTotal;
    whitePrev.disabled = page === 0;
    whiteNext.disabled = (page + 1) * 20 >= whiteTotal;
  }
  const reloadWhitelist = () => loadWhitelist().catch(() => { whiteItems.textContent = t('Не удалось загрузить белый список.'); });
  whiteAdd.onclick = async () => {
    whiteAdd.disabled = true;
    try {
      const d = await request('/api/admin/whitelist/add', {ids: whiteInput.value});
      if (d.partial) {
        uiAlert(t(whitelistPartialMessage));
      } else {
        uiAlert(t('Обработано ID: ') + d.count);
        whiteInput.value = '';
      }
      await loadWhitelist();
    } catch (e) {
      uiAlert(t('Операция не выполнена или выполнена частично. Проверьте список.'));
    } finally {
      whiteAdd.disabled = false;
    }
  };
  whiteClear.onclick = async () => {
    if (!await uiConfirm(t('Очистить весь белый список, включая ожидающие ID?'), {ok: t('Очистить'), danger: true})) return;
    try {
      const result = await request('/api/admin/whitelist/clear', {confirm: true});
      if (result.partial) uiAlert(t(whitelistPartialMessage));
      await loadWhitelist();
    } catch (e) {
      uiAlert(t('Операция не выполнена или выполнена частично. Проверьте список.'));
    }
  };
  whitePrev.onclick = () => { if (whitePageNo > 0) { whitePageNo--; reloadWhitelist(); } };
  whiteNext.onclick = () => { whitePageNo++; reloadWhitelist(); };
  section({id: 'whitelist', group: 'users', title: 'Белый список', icon: 'shield', cards: [whiteCard], load: reloadWhitelist});
}
