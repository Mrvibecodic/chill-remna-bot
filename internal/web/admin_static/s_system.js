'use strict';
// Система: журнал панели, обновления, Mini App, кабинет пользователей,
// резервные копии, торрент-блокер, почта.

// Скачивание файла, который сервер отдаёт на POST с CSRF.
async function downloadPost(path, filename) {
  const response = await fetch(path, {method: 'POST', credentials: 'same-origin', cache: 'no-store', headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF}});
  if (!response.ok) throw Error('download failed');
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

{
  // Журнал запросов к панели.
  const panelLogBody = h('div', {class: 'log'});
  const panelLogRefresh = button(t('Обновить'), null, 'btn sec');
  const panelLogClear = button(t('Очистить журнал'), null, 'btn sec danger-text');
  const panelLogCard = toolGroup(t('Запросы к панели'), t('Последние запросы; параметры запроса и текст ошибок скрыты.'), [panelLogRefresh, panelLogClear], panelLogBody);
  const panelLogErrorLabels = new Map([['canceled', 'Запрос отменён'], ['timeout', 'Тайм-аут соединения'], ['dns', 'Ошибка DNS'], ['tls', 'Ошибка TLS'], ['refused', 'Соединение отклонено'], ['network', 'Сетевая ошибка']]);
  async function loadPanelLog() {
    const d = await request('/api/admin/panel-log');
    panelLogBody.replaceChildren();
    panelLogClear.disabled = !d.available;
    if (!d.available) {
      panelLogBody.append(muted(t('Панель не настроена.')));
      return;
    }
    if (!d.items.length) {
      panelLogBody.append(muted(t('Журнал пуст.')));
      return;
    }
    for (const entry of d.items) {
      const status = entry.failed ? t(panelLogErrorLabels.get(entry.error_kind) || 'Ошибка соединения') : entry.status;
      panelLogBody.append(h('div', {class: 'log-row' + (entry.failed || Number(entry.status) >= 400 ? ' bad' : '')},
        h('span', {class: 'mono', text: new Date(entry.time).toLocaleString(document.documentElement.lang)}),
        h('span', {class: 'mono', text: entry.method + ' ' + entry.path}),
        h('b', {text: String(status)}), h('span', {class: 'muted', text: entry.duration_ms + t(' мс')})));
    }
  }
  const reloadPanelLog = () => loadPanelLog().catch(() => { panelLogBody.textContent = t('Не удалось загрузить журнал.'); });
  panelLogRefresh.onclick = reloadPanelLog;
  panelLogClear.onclick = async () => {
    if (!await uiConfirm(t('Очистить журнал запросов к панели?'), {ok: t('Очистить'), danger: true})) return;
    panelLogClear.disabled = true;
    try {
      await request('/api/admin/panel-log/clear', {});
      await loadPanelLog();
    } catch (_) {
      panelLogBody.textContent = t('Не удалось очистить журнал.');
      panelLogClear.disabled = false;
    }
  };
  section({id: 'panel-log', group: 'system', title: 'Журнал панели', icon: 'list', cards: [panelLogCard], load: reloadPanelLog});
}

{
  // Обновления: версия и запуск — одна карточка, настройки уведомлений — другая.
  const shortBuild = v => (/^[0-9a-f]{40}$/i.test(v || '') ? v.slice(0, 7) : (v || t('неизвестно')));
  const updatesOn = checkbox(t('Уведомлять о новых версиях'));
  const updatesChannel = h('select', {}, option('stable', t('Стабильный')), option('dev', t('Разработка')));
  const updatesMessage = statusLine();
  const updatesSave = button(t('Сохранить'), null, 'btn');
  const updatesSettingsCard = group(t('Уведомления'), t('Канал задаёт, откуда берутся проверка и установка.'), updatesOn.wrap, field(t('Канал обновлений'), updatesChannel), h('div', {class: 'actions'}, updatesSave, updatesMessage));

  const updatesCurrent = h('b', {class: 'mono', text: '…'});
  const updatesCheck = button(t('Проверить обновления'), null, 'btn sec');
  const updatesStart = button(t('Запустить обновление'), null, 'btn');
  const updatesCheckResult = h('div', {role: 'status'});
  const updatesLast = h('p', {class: 'muted'});
  const updatesVersionCard = group(t('Версия'), null,
    h('dl', {class: 'kv'}, h('dt', {text: t('Установлена сборка')}), h('dd', {}, updatesCurrent)),
    updatesLast, updatesCheckResult, h('div', {class: 'actions'}, updatesCheck, updatesStart));

  // Итог обновления словами: done — новая сборка, same_version — перезапуск на
  // прежней, failed и no_restart — подробности приходят в Telegram.
  const updateResultText = last => ({
    done: [t('Обновление установлено.'), 'good'],
    same_version: [t('Бот перезапущен, сборка не изменилась.'), 'warn'],
    failed: [t('Обновление не удалось. Подробности в Telegram.'), 'bad'],
    no_restart: [t('Образ скачан, но бот не перезапустился. Подробности в Telegram.'), 'warn'],
  })[last.status] || [t('Обновление завершено.'), 'warn'];
  const showLast = last => {
    if (!last) {
      updatesLast.textContent = '';
      return;
    }
    const at = new Date(last.at).toLocaleString(document.documentElement.lang);
    const outcome = {done: t('установлено'), same_version: t('перезапуск без смены сборки'), failed: t('не удалось'), no_restart: t('бот не перезапустился')}[last.status] || t('завершено');
    updatesLast.textContent = t('Последнее обновление: ') + outcome + ' · ' + at;
  };

  let updatesWatch = null;
  const setBusy = busy => {
    updatesCheck.disabled = busy;
    updatesStart.disabled = busy;
  };
  const progress = message => updatesCheckResult.replaceChildren(h('p', {}, h('span', {class: 'pill warn', text: t('Идёт обновление')}), ' ', text('span', message)));
  // Следит за обновлением до итога: пока бот отвечает и обновление идёт —
  // скачивание; не отвечает — перезапуск; ответил с другим итогом или сборкой —
  // готово. Сеанс переживает перезапуск, поэтому вход не нужен.
  async function watchUpdate(before) {
    const token = {};
    updatesWatch = token;
    setBusy(true);
    const lastKey = JSON.stringify(before.last || null);
    const deadline = Date.now() + 15 * 60 * 1000;
    let restarted = false;
    progress(t('Скачивается новая версия. Не закрывайте страницу — итог появится здесь.'));
    try {
      while (updatesWatch === token && Date.now() < deadline) {
        await new Promise(resolve => setTimeout(resolve, 3000));
        let d;
        try {
          d = await request('/api/admin/updates');
        } catch (e) {
          if (e.status === 401 || e.status === 403) {
            updatesCheckResult.replaceChildren(h('p', {}, text('span', t('Бот перезапущен, сеанс завершён. Войдите снова — итог будет в этом разделе.'))),
              h('div', {class: 'actions'}, button(t('Войти снова'), () => location.reload(), 'btn sec')));
            return;
          }
          restarted = true;
          progress(t('Бот перезапускается. Кабинет переподключится сам.'));
          continue;
        }
        if (d.running) {
          progress(restarted ? t('Бот перезапускается. Кабинет переподключится сам.') : t('Скачивается новая версия. Не закрывайте страницу — итог появится здесь.'));
          continue;
        }
        const finished = JSON.stringify(d.last || null) !== lastKey || (d.current && d.current !== before.current);
        if (!finished) continue;
        updatesCurrent.textContent = shortBuild(d.current);
        showLast(d.last);
        const [message, tone] = d.last ? updateResultText(d.last) : [t('Обновление установлено.'), 'good'];
        const result = h('p', {}, h('span', {class: 'pill ' + tone, text: message}));
        if (d.current !== before.current) result.append(' ', text('span', shortBuild(before.current) + ' → ' + shortBuild(d.current)));
        updatesCheckResult.replaceChildren(result);
        // Страница загружена прежней версией: новая подтянется перезагрузкой.
        if (d.current !== before.current) updatesCheckResult.append(h('div', {class: 'actions'}, button(t('Перезагрузить кабинет'), () => location.reload(), 'btn sec')));
        return;
      }
      if (updatesWatch === token) updatesCheckResult.replaceChildren(h('p', {}, h('span', {class: 'pill warn', text: t('Нет итога за 15 минут.')}), ' ', text('span', t('Проверьте сообщение в Telegram.'))));
    } finally {
      if (updatesWatch === token) {
        updatesWatch = null;
        setBusy(false);
      }
    }
  }

  let updatesState = null;
  const loadUpdates = gatedLoad('loadUpdates', async () => {
    const d = await request('/api/admin/updates');
    updatesState = d;
    updatesOn.input.checked = d.enabled;
    updatesChannel.value = d.channel;
    updatesMessage.textContent = d.channel_chosen ? '' : t('Выберите канал перед проверкой и установкой обновлений.');
    updatesCurrent.textContent = shortBuild(d.current);
    showLast(d.last);
    // Страницу открыли (или перезагрузили), пока обновление идёт.
    if (d.running && !updatesWatch) watchUpdate(d);
  });
  needsLoad('loadUpdates', updatesSave);
  updatesSave.onclick = async () => {
    updatesSave.disabled = true;
    try {
      await request('/api/admin/updates', {enabled: updatesOn.input.checked, channel: updatesChannel.value});
    } catch (e) {
      updatesMessage.textContent = t('Не удалось сохранить настройки.');
      updatesSave.disabled = false;
      return;
    }
    try {
      await loadUpdates();
      updatesMessage.textContent = t('Настройки сохранены.');
    } catch (_) {
      updatesMessage.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      updatesSave.disabled = false;
    }
  };
  updatesCheck.onclick = async () => {
    updatesCheck.disabled = true;
    updatesCheckResult.textContent = t('Проверка…');
    try {
      const d = await request('/api/admin/updates/check');
      updatesCheckResult.replaceChildren(
        h('p', {}, h('span', {class: d.up_to_date ? 'pill good' : 'pill warn', text: d.up_to_date ? t('Установлена актуальная сборка.') : t('Доступен новый релиз.')}),
          ' ', text('span', d.up_to_date ? '' : shortBuild(d.current) + ' → ' + shortBuild(d.latest))));
      const changes = h('ul');
      for (const change of d.changes || []) changes.append(text('li', change));
      if ((d.changes || []).length) updatesCheckResult.append(changes);
      emit('update-check', d);
    } catch (e) {
      updatesCheckResult.textContent = t('Не удалось проверить обновления. Проверьте выбранный канал и соединение.');
    } finally {
      if (!updatesWatch) updatesCheck.disabled = false;
    }
  };
  updatesStart.onclick = async () => {
    if (!await uiConfirm(t('Запустить обновление? Бот и кабинет могут временно отключиться. Результат придёт в Telegram.'), {ok: t('Запустить')})) return;
    updatesStart.disabled = true;
    // Состояние до запуска: по нему видно, что итог — новый, а не прежний.
    let before = updatesState;
    try {
      before = await request('/api/admin/updates');
    } catch (_) { /* остаётся загруженное с раздела */ }
    try {
      await request('/api/admin/updates/start', {confirm: true});
    } catch (e) {
      updatesCheckResult.textContent = t('Не удалось запустить обновление: проверьте канал, доступность обновления и другую запущенную операцию.');
      updatesStart.disabled = false;
      return;
    }
    watchUpdate(before || {});
  };
  section({id: 'updates', group: 'system', title: 'Обновления', icon: 'refresh', cards: [columns([updatesVersionCard], [updatesSettingsCard])],
    load: () => loadUpdates().catch(() => { updatesMessage.textContent = t('Не удалось загрузить настройки.'); })});
}

{
  // Mini App и кабинет пользователей.
  const miniAdminEnabled = checkbox(t('Показывать Mini App в боте'));
  const miniAdminStatus = statusLine();
  const miniAdminSave = button(t('Сохранить'), null, 'btn');
  const miniAdminCard = group(t('Mini App'), null, miniAdminEnabled.wrap, miniAdminStatus, h('div', {class: 'actions'}, miniAdminSave));
  const loadMiniAdmin = gatedLoad('loadMiniAdmin', async () => {
    const d = await request('/api/admin/miniapp');
    miniAdminEnabled.input.checked = d.enabled;
    miniAdminStatus.textContent = d.url ? t('Адрес: ') + d.url : t('Публичный адрес не настроен; кнопка запуска не появится.');
  });
  needsLoad('loadMiniAdmin', miniAdminSave);
  miniAdminSave.onclick = async () => {
    miniAdminSave.disabled = true;
    await saveThenReload(() => request('/api/admin/miniapp', {enabled: miniAdminEnabled.input.checked}), loadMiniAdmin, t('Не удалось сохранить настройки.'));
    miniAdminSave.disabled = false;
  };

  const userCabFields = {};
  const userCabCard = group(t('Кабинет пользователей'), null);
  const userCabSwitches = switches();
  for (const [key, label] of [['enabled', 'Включён'], ['anti_fp', 'Антифингерпринт'], ['tg_login_new', 'Новый вход Telegram'], ['chat_all', 'Показывать чат до входа']]) {
    const c = checkbox(t(label));
    userCabSwitches.append(c.wrap);
    userCabFields[key] = c.input;
  }
  const approval = h('select');
  for (const [v, label] of [['off', 'Не требуется'], ['tg', 'Только Telegram'], ['email', 'Только почта'], ['all', 'Telegram и почта']]) approval.append(option(v, t(label)));
  const userCabGrid = fields(field(t('Одобрение новых входов'), approval));
  userCabFields.approval = approval;
  for (const [key, label] of [['path', 'Путь кабинета'], ['title', 'Название страницы'], ['description', 'Описание'], ['favicon', 'Адрес иконки'], ['chat_src', 'Адрес скрипта чата поддержки']]) {
    const i = h('input', {type: 'text'});
    userCabGrid.append(field(t(label), i));
    userCabFields[key] = i;
  }
  const userCabStatus = statusLine();
  const userCabSave = button(t('Сохранить'), null, 'btn');
  const userCabRevoke = button(t('Завершить все сеансы клиентов'), null, 'btn sec danger-text');
  userCabCard.append(userCabSwitches, userCabGrid, userCabStatus, h('div', {class: 'actions'}, userCabSave, userCabRevoke));
  const loadUserCab = gatedLoad('loadUserCab', async () => {
    const d = await request('/api/admin/user-cabinet');
    for (const [k, i] of Object.entries(userCabFields)) {
      if (i.type === 'checkbox') i.checked = !!d[k];
      else i.value = d[k] || '';
    }
    userCabStatus.textContent = t('Настройки относятся к кабинету клиентов; доступ в админку задаётся в боте.');
  });
  needsLoad('loadUserCab', userCabSave);
  userCabSave.onclick = async () => {
    const q = {};
    for (const [k, i] of Object.entries(userCabFields)) q[k] = i.type === 'checkbox' ? i.checked : i.value;
    userCabSave.disabled = true;
    try {
      await request('/api/admin/user-cabinet', q);
    } catch (e) {
      userCabStatus.textContent = t('Не удалось сохранить настройки. Проверьте адрес скрипта чата.');
      userCabSave.disabled = false;
      return;
    }
    try {
      await loadUserCab();
      userCabStatus.textContent = t('Настройки сохранены.');
    } catch (_) {
      userCabStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      userCabSave.disabled = false;
    }
  };
  userCabRevoke.onclick = async () => {
    if (!await uiConfirm(t('Завершить все сеансы пользовательского кабинета и Mini App? Пользователям придётся войти снова.'), {ok: t('Завершить'), danger: true})) return;
    userCabRevoke.disabled = true;
    try {
      await request('/api/admin/user-cabinet/revoke', {confirm: true});
      userCabStatus.textContent = t('Сеансы клиентов отозваны.');
    } catch (e) {
      userCabStatus.textContent = t('Не удалось отозвать сеансы.');
    } finally {
      userCabRevoke.disabled = false;
    }
  };
  section({id: 'client-apps', group: 'system', title: 'Мини-приложение и кабинет', icon: 'phone', cards: [columns([userCabCard], [miniAdminCard])], loads: [
    () => loadMiniAdmin().catch(() => { miniAdminStatus.textContent = t('Не удалось загрузить настройки.'); }),
    () => loadUserCab().catch(() => { userCabStatus.textContent = t('Не удалось загрузить настройки.'); }),
  ]});
}

// Резервные копии: расписание, пароль, скачивание, восстановление.
const backupCard = group(t('Резервные копии'), null);
const backupMessage = statusLine();
{
  const backupState = muted('');
  const backupInterval = h('select');
  for (const hours of [0, 1, 2, 4, 6, 12, 24]) backupInterval.append(option(String(hours), hours ? t('Каждые ') + hours + t(' ч') : t('Выключено')));
  const backupSave = button(t('Сохранить расписание'), null, 'btn');
  const backupPassword = h('input', {type: 'password', autocomplete: 'new-password'});
  const backupPasswordSave = button(t('Изменить пароль'), null, 'btn sec');
  const backupDownload = button(t('Скачать зашифрованную копию'), null, 'btn sec');
  const backupPasswordStatus = statusLine();
  const backupPasswordCard = group(t('Пароль резервных копий'), t('Старые копии сохраняют прежний пароль.'),
    h('div', {class: 'field-row'}, field(t('Новый пароль резервных копий'), backupPassword, t('От 8 до 128 символов.')), backupPasswordSave), backupPasswordStatus);
  backupCard.append(backupState, h('div', {class: 'inline-form'}, field(t('Расписание'), backupInterval), backupSave), backupMessage, h('div', {class: 'actions'}, backupDownload));
  const loadBackup = gatedLoad('loadBackup', async () => {
    const d = await request('/api/admin/backup');
    backupInterval.value = String(d.hours);
    backupState.textContent = t('Пароль: ') + (d.password_set ? t('задан') : t('не задан')) + t(' · получатель: ') + (d.chat_id === '0' ? t('администратор') : d.chat_id) +
      (d.bot_set ? t(' · отправитель: ') + (d.bot_name || t('отдельный бот')) : t(' · отправитель: текущий бот')) + t(' · последняя копия: ') + (d.last_at || t('нет'));
    showSecret(backupPassword, d.password_set);
    emit('backup-loaded', d);
  });
  needsLoad('loadBackup', backupSave);
  backupSave.onclick = async () => {
    backupSave.disabled = true;
    try {
      await request('/api/admin/backup', {hours: Number(backupInterval.value)});
    } catch (e) {
      backupMessage.textContent = t('Не удалось сохранить расписание.');
      backupSave.disabled = false;
      return;
    }
    try {
      await loadBackup();
      backupMessage.textContent = t('Расписание сохранено.');
    } catch (_) {
      backupMessage.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      backupSave.disabled = false;
    }
  };
  backupPasswordSave.onclick = async () => {
    backupPasswordSave.disabled = true;
    try {
      await request('/api/admin/backup', {password: backupPassword.value});
      backupPasswordStatus.textContent = t('Пароль изменён. Старые копии сохраняют прежний пароль.');
      await loadBackup().catch(() => {});
    } catch (e) {
      backupPasswordStatus.textContent = t('Не удалось сохранить пароль. Требуется от 8 до 128 символов.');
    } finally {
      backupPassword.value = '';
      backupPasswordSave.disabled = false;
    }
  };
  backupDownload.onclick = async () => {
    backupDownload.disabled = true;
    backupMessage.textContent = t('Создание копии…');
    try {
      await downloadPost('/api/admin/backup/download', 'chill-remna-backup.bak');
      backupMessage.textContent = t('Копия создана. Для восстановления понадобится установленный пароль.');
    } catch (e) {
      backupMessage.textContent = t('Не удалось создать копию. Проверьте пароль и состояние другой операции.');
    } finally {
      backupDownload.disabled = false;
    }
  };
  // Автопродление после восстановления.
  const restoreAutoPayBox = h('div');
  backupCard.insertBefore(restoreAutoPayBox, backupMessage);
  on('backup-loaded', d => {
    restoreAutoPayBox.replaceChildren();
    if (!d.autopay_held) return;
    restoreAutoPayBox.className = 'sub notice';
    restoreAutoPayBox.append(text('p', t('После восстановления автопродление приостановлено. Проверьте актуальность согласий пользователей на списания.')),
      text('p', d.restore_synced ? t('Сроки сверены с панелью.') : t('Сроки ещё не сверены с панелью: списания будут ждать проверки.')));
    if (!d.restore_token) {
      restoreAutoPayBox.append(text('p', t('Не удалось определить время восстановления.')));
      return;
    }
    const enable = button(t('Разрешить автопродление'), null, 'btn');
    restoreAutoPayBox.append(h('div', {class: 'actions'}, enable));
    enable.onclick = async () => {
      if (!await uiConfirm(t('Разрешить автопродление после восстановления? Проверьте согласия пользователей на списания.'))) return;
      enable.disabled = true;
      try {
        const result = await request('/api/admin/backup/restore/autopay', {token: d.restore_token, confirm: true});
        await loadBackup();
        backupMessage.textContent = result.synced ? t('Автопродление разрешено.') : t('Автопродление разрешено и ожидает сверки сроков с панелью.');
      } catch (e) {
        backupMessage.textContent = t('Не удалось разрешить автопродление. Проверьте состояние восстановления и обновите страницу.');
      } finally {
        enable.disabled = false;
      }
    };
  });
  // Получатель копий по расписанию и отправка копии.
  const backupChat = h('input', {placeholder: t('ID группы или канала; 0 — администратор')});
  const backupBot = h('input', {type: 'password', autocomplete: 'new-password'});
  const backupUseMain = checkbox(t('Использовать текущего бота вместо отдельного'));
  const backupDestSave = button(t('Сохранить получателя'), null, 'btn');
  const backupDestStatus = statusLine();
  const backupSend = button(t('Создать и отправить копию'), null, 'btn sec');
  backupDownload.after(backupSend);
  const backupDestCard = group(t('Получатель по расписанию'), t('При изменении получателя бот отправит проверочное сообщение.'),
    fields(field(t('Получатель резервных копий'), backupChat), field(t('Новый токен отдельного бота (необязательно)'), backupBot)), backupUseMain.wrap, backupDestStatus, h('div', {class: 'actions'}, backupDestSave));
  on('backup-loaded', d => {
    backupChat.value = d.chat_id;
    showSecret(backupBot, d.bot_set, d.bot_hint);
  });
  needsLoad('loadBackup', backupDestSave);
  backupDestSave.onclick = async () => {
    const id = backupChat.value.trim();
    if (!/^(0|-[1-9][0-9]*)$/.test(id)) {
      backupDestStatus.textContent = t('Введите 0 или отрицательный ID группы либо канала.');
      return;
    }
    if (!await uiConfirm(t('Сохранить получателя и отправить проверочное сообщение?'))) return;
    const q = {chat_id: id, confirm: true};
    if (backupUseMain.input.checked) q.token = '';
    else if (backupBot.value) q.token = backupBot.value;
    backupDestSave.disabled = true;
    try {
      await request('/api/admin/backup/destination', q);
    } catch (e) {
      backupDestStatus.textContent = t('Не удалось проверить получателя или сохранить настройки.');
      backupBot.value = '';
      backupDestSave.disabled = false;
      return;
    }
    backupBot.value = '';
    backupUseMain.input.checked = false;
    try {
      await loadBackup();
      backupDestStatus.textContent = t('Получатель сохранён.');
    } catch (_) {
      backupDestStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      backupDestSave.disabled = false;
    }
  };
  backupSend.onclick = async () => {
    if (!await uiConfirm(t('Создать резервную копию и отправить настроенному получателю?'))) return;
    backupSend.disabled = true;
    try {
      await request('/api/admin/backup/send', {});
      backupMessage.textContent = t('Создание запущено. Результат придёт администратору в Telegram.');
    } catch (e) {
      backupMessage.textContent = t('Не удалось запустить создание. Проверьте пароль и другую операцию.');
    } finally {
      backupSend.disabled = false;
    }
  };
  const restoreFile = h('input', {type: 'file', accept: '.bak'});
  const restorePass = h('input', {type: 'password', autocomplete: 'off'});
  const restorePreview = button(t('Проверить архив'), null, 'btn sec');
  const restoreResult = h('div');
  const restoreBox = h('details', {class: 'card fold'}, text('summary', t('Восстановление из копии')),
    muted(t('Перед заменой базы бот отправит защитную копию администратору в Telegram. После успешного восстановления потребуется перезапуск; автоплатежи будут приостановлены.')),
    h('div', {class: 'form'}, field(t('Архив для восстановления'), restoreFile), field(t('Пароль архива'), restorePass), h('div', {class: 'actions'}, restorePreview)), restoreResult);
  restoreFile.onchange = () => restoreResult.replaceChildren();
  restorePreview.onclick = async () => {
    const file = restoreFile.files[0];
    if (!file || file.size > 50 * 1024 * 1024) {
      restoreResult.textContent = t('Выберите архив размером до 50 МБ.');
      return;
    }
    restorePreview.disabled = true;
    restoreResult.textContent = t('Проверка архива…');
    try {
      const form = new FormData();
      form.append('file', file);
      form.append('password', restorePass.value);
      const r = await fetch('/api/admin/backup/restore/preview', {method: 'POST', credentials: 'same-origin', cache: 'no-store', headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF}, body: form});
      if (!r.ok) throw Error('invalid');
      const d = await r.json();
      if (restoreFile.files[0] !== file) return;
      restoreResult.replaceChildren(text('p', t('Копия: ') + d.created_at + t(' · версия: ') + d.app + t(' · база: ') + d.db));
      const kv = h('dl', {class: 'kv'});
      for (const [k, v] of Object.entries(d.rows || {})) kv.append(h('dt', {text: k}), h('dd', {text: String(v)}));
      const apply = button(t('Восстановить базу'), null, 'btn danger');
      restoreResult.append(kv, h('div', {class: 'actions'}, apply));
      apply.onclick = async () => {
        if (restoreFile.files[0] !== file) {
          restoreResult.textContent = t('Файл изменился после проверки. Проверьте его заново.');
          return;
        }
        if (!await uiConfirm(t('Заменить текущую базу данными из этой копии? Бот отправит защитную копию в Telegram и перезапустится.'), {ok: t('Восстановить'), danger: true})) return;
        apply.disabled = true;
        try {
          await request('/api/admin/backup/restore/apply', {nonce: d.nonce, confirm: true});
          restoreResult.textContent = t('Восстановление запущено. Результат придёт в Telegram; связь с кабинетом может прерваться.');
        } catch (e) {
          restoreResult.textContent = t('Не удалось запустить восстановление. Проверьте состояние бота и заново проверьте архив.');
        }
      };
    } catch (e) {
      restoreResult.textContent = t('Не удалось проверить архив или пароль.');
    } finally {
      restorePass.value = '';
      restorePreview.disabled = false;
    }
  };
  section({id: 'backup', group: 'system', title: 'Бэкапы', icon: 'upload', cards: [columns([backupCard, backupDestCard], [backupPasswordCard, restoreBox])],
    load: () => loadBackup().catch(() => { backupState.textContent = t('Не удалось загрузить настройки резервных копий.'); })});
}

{
  // Торрент-блокер.
  const torAdmin = checkbox(t('Уведомлять администратора')), torUser = checkbox(t('Уведомлять пользователя'));
  const torLimit = h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric'});
  const torStatus = statusLine();
  const torSave = button(t('Сохранить'), null, 'btn');
  const torrentCounts = muted('');
  const torList = h('div', {class: 'list'});
  const torPrev = button(t('Назад'), null, 'btn sec sm'), torNext = button(t('Вперёд'), null, 'btn sec sm');
  const torPageText = h('span');
  torPrev.disabled = torNext.disabled = true;
  const torText = h('textarea', {rows: 5, maxLength: 4096, 'aria-label': t('Текст о снятии блокировки')});
  const torTextSave = button(t('Сохранить текст'), null, 'btn');
  const torTextInfo = statusLine();
  const torIP = h('input', {placeholder: t('IP-адрес')});
  const torUnblock = button(t('Разблокировать IP'), null, 'btn sec');
  const torPanelIDHelp = muted(t('Для исключения скопируйте числовой ID из карточки пользователя в Remnawave.'));
  torPanelIDHelp.id = 'torrent-panel-id-help';
  const torPanelUserID = h('input', {inputMode: 'numeric', 'aria-describedby': torPanelIDHelp.id});
  const torIgnore = button(t('Добавить пользователя в исключения'), null, 'btn sec');
  const torActionStatus = statusLine();
  const torrentCards = [
    columns([
      group(t('Настройки'), null, switches(torAdmin.wrap, torUser.wrap), field(t('Автоблокировка после нарушений за 30 дней (0 — выключена)'), torLimit), torStatus, h('div', {class: 'actions'}, torSave)),
      group(t('Сообщение о снятии блокировки'), t('Пустое поле возвращает стандартный текст. При сохранении из веба форматирование Telegram будет снято.'),
        torText, torTextInfo, h('div', {class: 'actions'}, torTextSave)),
    ], [
      group(t('Действия'), null, h('div', {class: 'inline-form'}, field(t('IP для разблокировки'), torIP), torUnblock),
        h('div', {class: 'inline-form'}, field(t('Числовой ID пользователя Remnawave'), torPanelUserID), torIgnore), torPanelIDHelp, torActionStatus),
    ]),
    group(t('Журнал нарушений'), null, torrentCounts, torList, h('div', {class: 'pager'}, torPageText, h('div', {class: 'pager-buttons'}, torPrev, torNext)))];
  let torPage = 0;
  const torSeq = sequence();
  const loadTorrent = gatedLoad('loadTorrent', async () => {
    const data = await request('/api/admin/torrent');
    torAdmin.input.checked = data.notify_admin;
    torUser.input.checked = data.notify_user;
    torLimit.value = String(data.strike_limit);
    torStatus.textContent = data.webhook_configured ? '' : t('Секрет вебхука не настроен: отчёты панели будут отклоняться.');
    torText.value = data.unblock_text || '';
    torTextInfo.textContent = data.has_formatting ? t('Текущий текст содержит форматирование Telegram.') : '';
  });
  needsLoad('loadTorrent', torSave, torTextSave);
  function renderTorrentReport(report) {
    const id = report.user_id;
    const hasUser = typeof id === 'string' && /^-?[1-9][0-9]{0,18}$/.test(id);
    const username = report.username || (hasUser ? id : '—');
    const repeats = report.last_30_days > 1 ? ' ×' + report.last_30_days + t(' за 30 дней') : '';
    const row = h('div', {class: 'row'}, h('div', {class: 'row-main'}, h('b', {text: username + repeats}),
      h('span', {class: 'muted', text: report.created_at + ' · ' + report.ip + ' · ' + report.node + ' · ' + report.block_seconds + t(' сек.')})));
    if (hasUser) {
      const details = button(t('Карточка'), () => openUser(id).catch(() => uiAlert(t('Не удалось открыть карточку.'))), 'btn sec sm');
      details.setAttribute('aria-label', t('Открыть карточку пользователя ') + id);
      row.append(details);
    }
    return row;
  }
  async function loadTorrentReports() {
    const current = torSeq();
    const page = torPage;
    torPrev.disabled = torNext.disabled = true;
    torList.setAttribute('aria-busy', 'true');
    torList.replaceChildren(muted(t('Загрузка…')));
    torPageText.textContent = '';
    const counts = request('/api/admin/torrent/counts').then(
      data => { if (current()) torrentCounts.textContent = t('Всего нарушений: ') + data.total + t(' · за последние 30 дней: ') + data.last_30_days; },
      () => { if (current()) torrentCounts.textContent = t('Не удалось загрузить счётчики нарушений.'); });
    try {
      const {items, total} = await request('/api/admin/torrent/reports?page=' + page);
      if (!current()) return;
      torList.replaceChildren(...items.map(renderTorrentReport));
      if (!items.length) torList.append(muted(t('Записей нет.')));
      torPageText.textContent = t('Страница ') + (page + 1) + t(' · всего ') + total;
      torNext.disabled = (page + 1) * 10 >= total;
    } catch (_) {
      if (current()) torList.textContent = t('Не удалось загрузить журнал.');
    } finally {
      if (current()) {
        torList.setAttribute('aria-busy', 'false');
        torPrev.disabled = page === 0;
      }
    }
    await counts;
  }
  torSave.onclick = async () => {
    if (!torLimit.value || !Number.isSafeInteger(Number(torLimit.value)) || Number(torLimit.value) < 0) {
      torStatus.textContent = t('Введите целое неотрицательное число.');
      return;
    }
    torSave.disabled = true;
    try {
      await request('/api/admin/torrent', {notify_admin: torAdmin.input.checked, notify_user: torUser.input.checked, strike_limit: Number(torLimit.value)});
    } catch (_) {
      torStatus.textContent = t('Не удалось сохранить настройки.');
      torSave.disabled = false;
      return;
    }
    try {
      await loadTorrent();
      if (!torStatus.textContent) torStatus.textContent = t('Настройки сохранены.');
    } catch (_) {
      torStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      torSave.disabled = false;
    }
  };
  torPrev.onclick = () => { if (torPage > 0) { torPage--; return loadTorrentReports(); } };
  torNext.onclick = () => { torPage++; return loadTorrentReports(); };
  torUnblock.onclick = async () => {
    const value = torIP.value.trim();
    if (!value || !await uiConfirm(t('Разблокировать IP ') + value + t(' на нодах?'))) return;
    torUnblock.disabled = true;
    try {
      const result = await request('/api/admin/torrent/actions/unblock', {value, confirm: true});
      torActionStatus.textContent = result.partial ? t('Панель сняла блокировку. Боту не удалось завершить обработку записей или отправить уведомление.') : t('Запрос на разблокировку выполнен.');
      await loadTorrentReports().catch(() => {});
    } catch (_) {
      torActionStatus.textContent = t('Не удалось подтвердить разблокировку. Проверьте панель перед повтором.');
    } finally {
      torUnblock.disabled = false;
    }
  };
  torIgnore.onclick = async () => {
    const value = torPanelUserID.value.trim();
    if (!/^[0-9]{1,64}$/.test(value) || BigInt(value) < 1n || BigInt(value) > 9223372036854775807n) {
      torActionStatus.textContent = t('Введите действительный числовой ID пользователя Remnawave.');
      return;
    }
    if (!await uiConfirm(t('Добавить пользователя Remnawave ') + value + t(' в исключения торрент-блокера?'))) return;
    torIgnore.disabled = true;
    try {
      const result = await request('/api/admin/torrent/actions/ignore', {value, confirm: true});
      torActionStatus.textContent = result.partial ? t('Изменение выполнено частично: обновлено конфигураций ') + result.changed + t('. Проверьте панель.')
        : result.already ? t('Пользователь уже в исключениях.') : t('Обновлено конфигураций: ') + result.changed + '.';
    } catch (_) {
      torActionStatus.textContent = t('Не удалось добавить исключение. Проверьте панель перед повтором.');
    } finally {
      torIgnore.disabled = false;
    }
  };
  torTextSave.onclick = async () => {
    if (!await uiConfirm(t('Сохранить текст? Форматирование Telegram будет снято.'))) return;
    torTextSave.disabled = true;
    try {
      await request('/api/admin/torrent/text', {text: torText.value, confirm: true});
    } catch (e) {
      torTextInfo.textContent = t('Не удалось сохранить текст.');
      torTextSave.disabled = false;
      return;
    }
    try {
      await loadTorrent();
      torTextInfo.textContent = t('Текст сохранён.');
    } catch (_) {
      torTextInfo.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      torTextSave.disabled = false;
    }
  };
  const torTextTest = button(t('Отправить тест в Telegram'), async () => {
    torTextTest.disabled = true;
    try {
      await request('/api/admin/torrent/test', {});
      torTextInfo.textContent = t('Сохранённое сообщение отправлено администратору в Telegram.');
    } catch (e) {
      torTextInfo.textContent = t('Не удалось отправить тест в Telegram.');
    } finally {
      torTextTest.disabled = false;
    }
  }, 'btn sec');
  torTextSave.after(torTextTest);
  section({id: 'torrent', group: 'system', title: 'Торрент-блокер', icon: 'block', cards: torrentCards, loads: [
    () => loadTorrent().catch(() => { torStatus.textContent = t('Не удалось загрузить настройки или журнал.'); }),
    loadTorrentReports,
  ]});
}

{
  // Почта пользовательского кабинета.
  const mailFields = {};
  const mailCard = group(t('Отправка писем'), null);
  const select = (key, choices) => {
    const i = h('select');
    for (const [v, n] of choices) i.append(option(v, t(n)));
    mailFields[key] = i;
    return i;
  };
  const input = key => {
    const i = h('input');
    if (key === 'port') Object.assign(i, {type: 'number', min: '1', max: '65535', inputMode: 'numeric'});
    mailFields[key] = i;
    return i;
  };
  const mailEnabled = checkbox(t('Включить отправку писем'));
  mailFields.enabled = mailEnabled.input;
  const mailMode = select('mode', [['smtp', 'SMTP'], ['api', 'HTTPS API']]);
  const mailPass = h('input', {type: 'password', autocomplete: 'new-password'});
  const mailKey = h('input', {type: 'password', autocomplete: 'new-password'});
  const smtpGroup = h('div', {class: 'sub'}, text('h3', t('SMTP')), fields(
    field(t('SMTP-сервер'), input('host')), field(t('SMTP-порт'), input('port')),
    field(t('Шифрование SMTP'), select('tls', [['starttls', 'STARTTLS'], ['tls', 'TLS'], ['none', 'Без TLS']])),
    field(t('SMTP-пользователь'), input('user')), field(t('Новый пароль SMTP (необязательно)'), mailPass)));
  const apiGroup = h('div', {class: 'sub'}, text('h3', t('HTTPS API')), fields(field(t('HTTPS API URL'), input('api_url')), field(t('Новый ключ API (необязательно)'), mailKey)));
  // Показываются настройки только выбранного способа; значения второго
  // сохраняются как были.
  const showMailMode = () => {
    smtpGroup.hidden = mailMode.value === 'api';
    apiGroup.hidden = mailMode.value !== 'api';
  };
  mailMode.onchange = showMailMode;
  const mailInfo = statusLine();
  const mailSave = button(t('Сохранить'), null, 'btn');
  mailCard.append(mailEnabled.wrap, fields(field(t('Способ доставки'), mailMode), field(t('Адрес отправителя'), input('from')), field(t('Имя отправителя'), input('from_name'))),
    smtpGroup, apiGroup, mailInfo, h('div', {class: 'actions'}, mailSave));
  const loadMail = gatedLoad('loadMail', async () => {
    const d = await request('/api/admin/mail');
    for (const [k, i] of Object.entries(mailFields)) {
      if (i.type === 'checkbox') i.checked = !!d[k];
      else i.value = String(d[k] ?? '');
    }
    showMailMode();
    showSecret(mailPass, d.password_set);
    showSecret(mailKey, d.api_key_set, d.api_key_hint);
    mailInfo.textContent = t('Пароль SMTP: ') + (d.password_set ? t('задан') : t('нет')) + t(' · ключ API: ') + (d.api_key_set ? t('задан') : t('нет')) + ' · ' + (d.ready ? t('настроено') : t('настройка неполная'));
  });
  needsLoad('loadMail', mailSave);
  mailSave.onclick = async () => {
    // Порт проверяет и сервер в любом режиме: неверное значение показываем,
    // а не фокусируем скрытое поле.
    if (!mailFields.port.checkValidity() || !mailFields.port.value.trim()) smtpGroup.hidden = false;
    if (!filledNumbers(...Object.values(mailFields).filter(i => i.type === 'number'))) return;
    const q = {};
    for (const [k, i] of Object.entries(mailFields)) q[k] = i.type === 'checkbox' ? i.checked : i.type === 'number' ? Number(i.value) : i.value;
    if (mailPass.value) q.password = mailPass.value;
    if (mailKey.value) q.api_key = mailKey.value;
    mailSave.disabled = true;
    try {
      await request('/api/admin/mail', q);
    } catch (e) {
      mailInfo.textContent = t('Не удалось сохранить настройки. Проверьте адрес API и порт.');
      mailPass.value = mailKey.value = '';
      mailSave.disabled = false;
      return;
    }
    mailPass.value = mailKey.value = '';
    try {
      await loadMail();
      mailInfo.textContent += t(' Сохранено.');
    } catch (_) {
      mailInfo.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      mailSave.disabled = false;
    }
  };
  const mailTest = button(t('Отправить пробное письмо'), async () => {
    if (!await uiConfirm(t('Отправить пробное письмо на сохранённый адрес отправителя?'))) return;
    mailTest.disabled = true;
    try {
      await request('/api/admin/mail/test', {confirm: true});
      mailInfo.textContent = t('Провайдер принял пробное письмо.');
    } catch (e) {
      mailInfo.textContent = t('Не удалось отправить письмо. Проверьте сохранённые настройки.');
    } finally {
      mailTest.disabled = false;
    }
  }, 'btn sec');
  mailSave.after(mailTest);
  section({id: 'mail', narrow: true, group: 'system', title: 'Почта', icon: 'mail', cards: [mailCard],
    load: () => loadMail().catch(() => { mailInfo.textContent = t('Не удалось загрузить настройки почты.'); })});
}

// Нарушения торрент-блокера в карточке пользователя.
userCardPart('panel', 50, (id, area) => {
  const show = button(t('Показать нарушения'), null, 'btn sec');
  const list = h('div', {class: 'list'});
  const prev = button(t('Назад'), null, 'btn sec sm'), next = button(t('Вперёд'), null, 'btn sec sm');
  const pageLabel = h('span');
  const bar = h('div', {class: 'pager', hidden: true}, pageLabel, h('div', {class: 'pager-buttons'}, prev, next));
  area.append(h('div', {class: 'sub'}, text('h3', t('Нарушения торрент-блокера')), show, list, bar));
  let current = 0;
  async function loadUserTorrent() {
    show.disabled = prev.disabled = next.disabled = true;
    list.textContent = t('Загрузка…');
    try {
      const d = await request('/api/admin/users/' + encodeURIComponent(id) + '/torrent?page=' + current);
      list.replaceChildren();
      if (!d.items.length) list.append(muted(t('Нарушений нет.')));
      for (const r of d.items) list.append(text('p', r.created_at + ' · ' + r.ip + ' · ' + r.node + ' · ' + r.block_seconds + t(' сек.')));
      pageLabel.textContent = t('Страница ') + (current + 1) + t(' · всего ') + d.total;
      bar.hidden = false;
      prev.disabled = current === 0;
      next.disabled = (current + 1) * 10 >= d.total;
    } catch (e) {
      list.textContent = t('Не удалось загрузить нарушения.');
      bar.hidden = true;
    } finally {
      show.disabled = false;
    }
  }
  show.onclick = () => { current = 0; loadUserTorrent(); };
  prev.onclick = () => { if (current > 0) { current--; loadUserTorrent(); } };
  next.onclick = () => { current++; loadUserTorrent(); };
});

{
  // Импорт Remnashop.
  const rsFile = h('input', {type: 'file'});
  const rsPreview = button(t('Проверить дамп'), null, 'btn sec');
  const rsResult = h('div', {class: 'form'});
  const rsCard = card('', muted(t('Дамп проверяется до запуска. Импорт дополняет текущую базу; отчёт придёт администратору в Telegram.')), h('div', {class: 'inline-form'}, field(t('Дамп Remnashop'), rsFile), rsPreview), rsResult);
  rsFile.onchange = () => rsResult.replaceChildren();
  rsPreview.onclick = async () => {
    const file = rsFile.files[0];
    if (!file || file.size > 20 * 1024 * 1024) {
      rsResult.textContent = t('Выберите дамп размером до 20 МБ.');
      return;
    }
    rsPreview.disabled = true;
    rsResult.textContent = t('Проверка…');
    try {
      const r = await fetch('/api/admin/rsimport/preview', {method: 'POST', credentials: 'same-origin', cache: 'no-store',
        headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF, 'Content-Type': 'application/octet-stream'}, body: file});
      if (!r.ok) throw Error('invalid');
      const d = await r.json(), plans = await request('/api/admin/plans');
      if (rsFile.files[0] !== file) return;
      rsResult.replaceChildren(
        text('p', t('Пользователей: ') + d.users + t(' из ') + d.total_users + t(' · без Telegram пропущено: ') + d.skipped_web + t(' · с подпиской: ') + d.with_sub +
          t(' · с балансом: ') + d.with_balance + t(' · промокодов: ') + d.promos + t(' · платежей: ') + d.payments),
        text('p', t('Реферальных связей: ') + d.referrals + t(' · пробных подписок без привязки тарифа: ') + d.trial_subs + t(' · подписок без плана: ') + d.no_plan_subs));
      for (const warning of d.warnings || []) rsResult.append(h('p', {class: 'warn-text', text: t('Предупреждение: ') + warning}));
      const links = {};
      for (const p of d.plans || []) {
        const select = h('select', {}, option('-', t('Не связывать')));
        for (const target of plans.items || []) {
          if (target.Kind !== '') continue;
          select.append(option(target.Code, (target.Name || target.Code) + ' · ' + (target.TrafficGB || t('безлимит')) + t(' ГБ · устройств: ') + (target.DeviceLimit || t('по умолчанию')) +
            t(' · сквады: ') + ((target.IntSquads || []).join(', ') || t('нет')) + (target.ExtSquad ? t(' · внешний: ') + target.ExtSquad : '')));
        }
        links[p.id] = select;
        rsResult.append(field(t('План ') + p.name + ' (#' + p.id + ')' + (p.deleted ? t(' · удалён') : '') + t(' · подписок: ') + p.subscriptions + t(' · трафик: ') +
          (p.traffic_gb || t('безлимит')) + t(' ГБ · устройств: ') + (p.devices || t('по умолчанию')) + t(' · сброс: ') + (p.strategy || '—') + t(' · сквады: ') +
          ((p.internal_squads || []).join(', ') || t('нет')) + (p.external_squad ? t(' · внешний: ') + p.external_squad : ''), select));
      }
      const apply = button(t('Запустить импорт'), null, 'btn');
      rsResult.append(h('div', {class: 'actions'}, apply));
      apply.onclick = async () => {
        if (rsFile.files[0] !== file) {
          rsResult.textContent = t('Файл изменился после проверки. Проверьте его заново.');
          return;
        }
        if (!await uiConfirm(t('Запустить импорт в текущую базу? Операция изменит пользователей и историю платежей.'))) return;
        apply.disabled = true;
        const mapping = {};
        for (const [id, select] of Object.entries(links)) mapping[id] = select.value;
        try {
          await request('/api/admin/rsimport/apply', {nonce: d.nonce, confirm: true, links: mapping});
          rsResult.textContent = t('Импорт запущен. Отчёт придёт в Telegram.');
        } catch (e) {
          rsResult.textContent = t('Не удалось запустить импорт. Проверьте выбранные тарифы и заново проверьте дамп.');
        }
      };
    } catch (e) {
      rsResult.textContent = t('Не удалось проверить дамп.');
    } finally {
      rsPreview.disabled = false;
    }
  };
  section({id: 'rsimport', narrow: true, group: 'system', title: 'Импорт Remnashop', icon: 'upload', cards: [rsCard]});
}

{
  // Журнал административных действий.
  const auditList = h('div', {class: 'log'});
  const auditPrev = button(t('Назад'), null, 'btn sec sm'), auditNext = button(t('Вперёд'), null, 'btn sec sm');
  const auditPageInfo = h('span');
  const auditRefresh = button(t('Обновить'), null, 'btn sec');
  const auditCard = toolGroup(t('Действия администратора'), t('Журнал показывает результат действий в вебе и поддерживаемых действий в Telegram. Для остальных действий Telegram показан факт запроса.'),
    [auditRefresh], auditList, h('div', {class: 'pager'}, auditPageInfo, h('div', {class: 'pager-buttons'}, auditPrev, auditNext)));
  let auditPage = 0;
  const auditSeq = sequence();
  async function loadAudit() {
    const current = auditSeq(), page = auditPage;
    let d;
    try {
      d = await request('/api/admin/audit?page=' + page);
    } catch (e) {
      if (current()) throw e;
      return;
    }
    if (!current()) return;
    auditList.replaceChildren();
    for (const e of d.items || []) {
      const result = e.source === 'telegram' ? {200: t('выполнено'), 207: t('частично выполнено'), 409: t('ошибка')}[e.status] || t('запрошено') : 'HTTP ' + e.status;
      auditList.append(h('div', {class: 'log-row' + (Number(e.status) >= 400 ? ' bad' : '')},
        h('span', {class: 'mono', text: e.created_at}),
        h('b', {text: e.action + (e.target ? t(' · ID ') + e.target : '')}),
        h('span', {class: 'muted', text: (e.source === 'telegram' ? 'Telegram' : t('веб')) + t(' · администратор ') + e.actor_id + ' · ' + result})));
    }
    if (!(d.items || []).length) auditList.append(muted(t('Записей нет.')));
    auditPageInfo.textContent = t('Страница ') + (page + 1) + t(' · всего ') + d.total;
    auditPrev.disabled = page === 0;
    auditNext.disabled = (page + 1) * 20 >= d.total;
  }
  const reloadAudit = () => loadAudit().catch(() => { auditList.textContent = t('Не удалось загрузить журнал.'); });
  auditRefresh.onclick = reloadAudit;
  auditPrev.onclick = () => { if (auditPage > 0) { auditPage--; reloadAudit(); } };
  auditNext.onclick = () => { auditPage++; reloadAudit(); };
  section({id: 'audit', group: 'system', title: 'Аудит', icon: 'shield', cards: [auditCard], load: reloadAudit});
}
