'use strict';
// Доступ к боту: режим, приглашения, белый список, список блокировок.

// Итог частичного изменения белого списка (раздел и карточка пользователя).
const whitelistPartialMessage = 'Изменения применены частично. Проверьте текущий белый список.';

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
  const inviteNote = h('input', {maxLength: 200, autocomplete: 'off', placeholder: t('Например, Саша с работы')});
  const inviteCreate = button(t('Создать приглашение'), null, 'btn');
  const inviteList = h('div', {class: 'list'});
  const invitesCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Создать приглашение'), null, fields(field(t('Срок в днях (0 — без ограничения)'), inviteDays), field(t('Число использований (0 — без ограничения)'), inviteUses)),
      field(t('Кому выдано'), inviteNote, t('Видно только в кабинете.')),
      h('div', {class: 'actions'}, inviteCreate))),
    h('div', {class: 'col'}, card(inviteList)));
  async function loadInvites() {
    const d = await request('/api/admin/invites');
    inviteList.replaceChildren();
    for (const inv of d.items || []) {
      const ended = inv.Revoked ? t('отозвано') : inv.ExpiresAt && new Date(inv.ExpiresAt) <= new Date() ? t('срок истёк')
        : inv.MaxUses > 0 && inv.Used >= inv.MaxUses ? t('использовано') : '';
      const info = h('div', {class: 'row-main'},
        h('b', {text: inv.Code + (inv.Note ? ' · ' + inv.Note : '')}),
        h('span', {class: ended ? 'pill mut' : 'pill good', text: ended || t('действует')}),
        h('span', {class: 'muted', text: t('Использовано: ') + inv.Used + '/' + (inv.MaxUses || '∞') + t(' · срок: ') + (inv.ExpiresAt ? dateTime(inv.ExpiresAt) : t('без ограничения'))}));
      const controls = h('div', {class: 'actions'});
      if (d.bot_username && !ended) controls.append(copyButton(t('Скопировать ссылку'), 'https://t.me/' + encodeURIComponent(d.bot_username) + '?start=inv_' + encodeURIComponent(inv.Code)));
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
      controls.append(button(t('Использования'), () => showHistoryPage(t('Номер страницы использований'),
        '/api/admin/invites/' + encodeURIComponent(inv.Code) + '/uses?page=', u => personName(u.user || {id: u.id}) + ' (' + u.id + ') · ' + dateTime(u.created_at), t('Не удалось загрузить список.')), 'btn sec sm'));
      inviteList.append(h('div', {class: 'row'}, info, controls));
    }
    if (!(d.items || []).length) inviteList.append(muted(t('Приглашений нет.')));
  }
  inviteCreate.onclick = async () => {
    if (!filledNumbers(inviteDays, inviteUses)) return;
    inviteCreate.disabled = true;
    let d;
    try {
      d = await request('/api/admin/invites', {days: Number(inviteDays.value), uses: Number(inviteUses.value), note: inviteNote.value.trim()});
    } catch (e) {
      uiAlert(t('Не удалось создать приглашение.'));
      return;
    } finally {
      inviteCreate.disabled = false;
    }
    inviteNote.value = '';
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
  const whitePages = pager(() => reloadWhitelist(), {caption: (page, total) => t('Страница ') + (page + 1) + t(' · зарегистрированных ') + total});
  const whiteCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Добавить ID'), null, field(t('ID через пробел или запятую'), whiteInput), h('div', {class: 'actions'}, whiteAdd, h('div', {class: 'sp'}), whiteClear))),
    h('div', {class: 'col'}, card(whiteItems, whitePages.el)));
  const whiteSeq = sequence();
  async function loadWhitelist() {
    const current = whiteSeq(), page = whitePages.page;
    let d;
    try {
      d = await request('/api/admin/whitelist?page=' + page);
    } catch (e) {
      if (current()) throw e;
      return;
    }
    if (!current()) return;
    whiteItems.replaceChildren();
    const users = (d.users || []).map(u => ({id: u.id, label: personName(u)}));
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
    whitePages.show(page, d.total);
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
  section({id: 'whitelist', group: 'users', title: 'Белый список', icon: 'shield', cards: [whiteCard], load: reloadWhitelist});
}

{
  // Список блокировок.
  const blockFile = h('input', {type: 'file', accept: '.txt,text/plain'});
  const blockUpload = button(t('Загрузить'), null, 'btn');
  const blockCount = statusLine();
  const blockResult = h('div');
  const blockClear = button(t('Очистить список'), null, 'btn sec danger-text');
  const blockCard = group(t('Список блокировок'), t('Кого не пускать в бота, мини-апп и кабинет, даже если человек ещё ни разу не заходил. Клиента с действующей подпиской бот пустит и сообщит вам.'),
    blockCount,
    field(t('Файл .txt'), blockFile, t('На каждой строке Telegram ID, после # — причина, её можно не писать. Новый файл дополняет список.')),
    blockResult,
    h('div', {class: 'actions'}, blockUpload, h('div', {class: 'sp'}), blockClear));
  async function loadBlocklist() {
    const d = await request('/api/admin/blocklist');
    blockCount.textContent = t('В списке ID: ') + d.count;
    blockClear.disabled = !d.count;
  }
  const reloadBlocklist = () => loadBlocklist().catch(() => { blockCount.textContent = t('Не удалось загрузить список блокировок.'); });
  blockFile.onchange = () => blockResult.replaceChildren();
  blockUpload.onclick = async () => {
    const file = blockFile.files[0];
    if (!file || file.size > 5 << 20) {
      uiAlert(t('Выберите txt-файл размером до 5 МБ.'));
      return;
    }
    blockUpload.disabled = true;
    blockResult.replaceChildren();
    try {
      const d = await upload('/api/admin/blocklist/import', file, 'text/plain');
      blockFile.value = '';
      blockResult.append(text('p', t('Добавлено: ') + d.added + t('. Уже были в списке или заблокированы: ') + d.known + t('. Строк без ID пропущено: ') + d.skipped + '.'));
      if (d.registered.length) {
        blockResult.append(text('p', t('Уже пользуются ботом: ') + d.registered.length + t('. Их загрузка не заблокировала — решите по каждому в карточке.')),
          h('div', {class: 'list'}, ...d.registered.map(u => h('div', {class: 'row'}, personLink(u), muted(u.id)))));
      }
    } catch (e) {
      blockResult.append(text('p', e.status === 400 ? t('В файле нет ни одного Telegram ID.') : t('Не удалось загрузить файл.')));
    } finally {
      blockUpload.disabled = false;
    }
    await reloadBlocklist();
  };
  blockClear.onclick = async () => {
    if (!await uiConfirm(t('Очистить список блокировок? Кто уже пытался зайти и заблокирован, останется заблокированным.'), {ok: t('Очистить'), danger: true})) return;
    try {
      await request('/api/admin/blocklist/clear', {confirm: true});
      blockResult.replaceChildren();
    } catch (e) {
      uiAlert(t('Операция не выполнена.'));
    }
    await reloadBlocklist();
  };
  section({id: 'blocklist', group: 'users', title: 'Список блокировок', icon: 'block', cards: [blockCard], load: reloadBlocklist});
}
