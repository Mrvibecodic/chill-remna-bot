'use strict';
// База данных: перенос между SQLite и PostgreSQL, перенастройка базы и панели.

{
  const databaseRefresh = button(t('Проверить состояние базы'), null, 'btn sec');
  const databaseEditor = h('div');
  const databaseMessage = statusLine();
  databaseMessage.tabIndex = -1;
  const reconfigureSummary = text('summary', t('Перенастроить базу и панель'));
  const reconfigureMessage = statusLine();
  const reconfigureEditor = h('div');
  const reconfigurePanel = h('details', {class: 'group'}, reconfigureSummary, reconfigureMessage, reconfigureEditor);
  const databaseCard = toolGroup(t('Рабочая база'), null, [databaseRefresh], databaseMessage, databaseEditor, reconfigurePanel);
  const databaseLabels = {sqlite: 'SQLite', postgres: 'PostgreSQL'};
  let databaseTimer, databaseDeadline = 0, databaseSubmitPending = false, databaseReconfiguring = false;
  const databaseSeq = sequence();
  let reconfigureCurrent = () => false;
  const reconfigureSeq = sequence();
  function watchDatabaseMigration() {
    clearTimeout(databaseTimer);
    if (Date.now() < databaseDeadline) databaseTimer = setTimeout(loadAdminDatabase, 4000);
  }
  function discardReconfigure() {
    reconfigureCurrent = reconfigureSeq();
    reconfigureEditor.replaceChildren();
    reconfigureMessage.textContent = '';
  }
  function startDatabaseWatch(reconfigure) {
    databaseSeq();
    databaseRefresh.disabled = false;
    databaseReconfiguring = reconfigure;
    reconfigurePanel.open = false;
    reconfigurePanel.hidden = true;
    discardReconfigure();
    databaseEditor.replaceChildren();
    databaseMessage.textContent = reconfigure ? t('Перенастройка запущена. Сначала проверяется подключение к панели.')
      : t('Перенос запущен. Кабинет и обработка платежей могут быть временно недоступны.');
    if (reconfigure) databaseMessage.focus({preventScroll: true});
    databaseDeadline = Date.now() + 11 * 60 * 1000;
    watchDatabaseMigration();
  }
  async function loadAdminDatabase() {
    clearTimeout(databaseTimer);
    const current = databaseSeq();
    databaseRefresh.disabled = true;
    try {
      const info = await request('/api/admin/database');
      if (!current()) return;
      const currentName = databaseLabels[info.kind];
      if (!currentName) {
        databaseMessage.textContent = t('Рабочая база не обнаружена.');
        databaseEditor.replaceChildren();
        return;
      }
      const progress = {waiting: t('Ожидаем завершения активных операций.'), checking_panel: t('Проверяется подключение к панели.'),
        provisioning: t('Запускается PostgreSQL через Docker Compose.'), copying: t('Идёт перенос базы данных.')}[info.stage];
      if (progress) {
        databaseMessage.textContent = progress;
        databaseEditor.replaceChildren();
        reconfigurePanel.hidden = true;
        databaseDeadline ||= Date.now() + 11 * 60 * 1000;
        watchDatabaseMigration();
        return;
      }
      const stages = {
        done: databaseReconfiguring ? t('Настройки базы и панели сохранены.') : t('Операция завершена.'),
        failed: t('Операция не завершилась. Бот продолжает использовать прежнюю базу.'),
        busy: t('Активные операции не успели завершиться. Операция не начата.'),
        changed: t('Рабочая база изменилась. Операция отменена.'),
        copied: t('Данные скопированы в целевую базу, но бот продолжает использовать прежнюю. Проверьте доступ к каталогу данных перед повтором.'),
        panel_failed: t('Проверка подключения к панели не прошла. Бот продолжает использовать прежнюю базу и панель.'),
        provision_failed: t('Не удалось подготовить PostgreSQL через Docker Compose. Бот продолжает использовать прежнюю базу и панель.'),
      };
      databaseMessage.textContent = t('Текущая база: ') + currentName + '.' + (stages[info.stage] ? ' ' + stages[info.stage] : '');
      databaseDeadline = 0;
      if (databaseReconfiguring && info.stage === 'done') emit('panel-reload');
      databaseReconfiguring = false;
      reconfigurePanel.hidden = false;
      const targetKind = info.kind === 'sqlite' ? 'postgres' : 'sqlite';
      const targetName = databaseLabels[targetKind];
      const form = h('form', {class: 'form sub'}, text('h3', t('Перенос базы')), muted(t('Перенос заменит данные в целевой базе. Исходная база останется доступна для восстановления.')));
      const dsn = h('input');
      if (targetKind === 'postgres') {
        Object.assign(dsn, {type: 'password', autocomplete: 'new-password', maxLength: 2048, required: !info.postgres_configured,
          placeholder: info.postgres_configured ? t('Оставьте пустым, чтобы использовать DATABASE_URL') : t('postgresql://пользователь:пароль@хост/база')});
        form.append(field(t('Адрес PostgreSQL'), dsn));
      }
      const migrate = h('button', {class: 'btn', type: 'submit', text: t('Перенести в ') + targetName});
      form.append(h('div', {class: 'actions'}, migrate));
      databaseEditor.replaceChildren(form);
      form.onsubmit = async event => {
        event.preventDefault();
        if (databaseSubmitPending) return;
        if (!await uiConfirm(t('Перенести рабочую базу из ') + currentName + t(' в ') + targetName + t('? Содержимое целевой базы будет заменено.'), {danger: true})) return;
        databaseSubmitPending = true;
        migrate.disabled = true;
        try {
          await request('/api/admin/database', {expected: info.kind, kind: targetKind, dsn: dsn.value.trim(), confirm: true});
          dsn.value = '';
          startDatabaseWatch(false);
        } catch (_) {
          databaseMessage.textContent = t('Не удалось подтвердить запуск. Проверьте состояние базы перед повтором.');
        } finally {
          databaseSubmitPending = false;
          migrate.disabled = false;
        }
      };
    } catch (_) {
      if (!current()) return;
      if (Date.now() < databaseDeadline) {
        databaseMessage.textContent = databaseReconfiguring ? t('Перенастройка выполняется или сервер временно недоступен.') : t('Перенос выполняется или сервер временно недоступен.');
        watchDatabaseMigration();
      } else {
        databaseMessage.textContent = t('Состояние базы недоступно. Проверьте соединение и обновите статус.');
      }
    } finally {
      if (current()) databaseRefresh.disabled = false;
    }
  }
  databaseRefresh.onclick = loadAdminDatabase;

  function panelAddressKey(value) {
    try {
      const address = new URL(value.includes('://') ? value : 'https://' + value);
      const path = address.pathname.replace(/\/+$/, '').replace(/\/api$/, '').replace(/\/+$/, '');
      return address.origin + path;
    } catch (_) {
      return '';
    }
  }
  function renderReconfigureForm(database, panel, isCurrent) {
    const form = h('form', {class: 'form'});
    const addField = (title, control) => {
      const label = field(title, control);
      form.append(label);
      return label;
    };
    const select = (title, options, current) => {
      const s = h('select');
      for (const [value, name] of options) s.append(option(value, name));
      s.value = current;
      return {select: s, label: addField(title, s)};
    };
    const input = (type, limit = 4096) => {
      const f = h('input', {type, maxLength: limit});
      if (type === 'password') f.autocomplete = 'new-password';
      return f;
    };
    const show = (label, f, visible) => {
      label.hidden = !visible;
      f.disabled = !visible;
    };
    const kind = select(t('База данных'), Object.entries(databaseLabels), database.kind).select;
    const provisionBox = checkbox(t('Развернуть PostgreSQL через Docker Compose'));
    const provision = provisionBox.input, provisionLabel = provisionBox.wrap;
    form.append(provisionLabel);
    const dsn = input('password', 2048);
    const dsnLabel = addField(t('Адрес PostgreSQL'), dsn);
    const dsnHint = h('small');
    dsnLabel.append(dsnHint);
    const mode = select(t('Размещение панели'), [['local', t('Локальная')], ['remote', t('Удалённая')]], panel.local ? 'local' : 'remote').select;
    const installSel = select(t('Тип установки'), [['docs', t('По документации Remnawave')], ['egames', 'eGames']], panel.install_type === 'egames' ? 'egames' : 'docs');
    const install = installSel.select;
    const address = input('text');
    address.value = panel.local ? '' : panel.url || '';
    address.placeholder = 'https://panel.example.org';
    const addressLabel = addField(t('Адрес панели'), address);
    const token = input('password');
    const tokenLabel = addField(t('Токен API панели'), token);
    const tokenHint = h('small');
    tokenLabel.append(tokenHint);
    const key = input('password');
    const keyLabel = addField(t('Ключ прокси'), key);
    const cookie = input('password');
    const cookieLabel = addField(t('Cookie панели'), cookie);
    const envKey = muted(t('Ключ прокси задан в окружении.'));
    const submit = h('button', {class: 'btn', type: 'submit', text: t('Проверить и применить')});
    const cancel = button(t('Отмена'), null, 'btn sec');
    form.append(envKey, h('div', {class: 'actions'}, submit, cancel));
    const originalAddress = panelAddressKey(panel.url || '');
    function updateFields() {
      const postgres = kind.value === 'postgres';
      const canProvision = postgres && database.kind === 'sqlite' && database.postgres_provision_available;
      show(provisionLabel, provision, canProvision);
      const willProvision = canProvision && provision.checked;
      if (willProvision) dsn.value = '';
      show(dsnLabel, dsn, postgres && !willProvision);
      dsn.required = !dsn.disabled && database.kind !== 'postgres' && !database.postgres_configured;
      dsnHint.textContent = database.kind === 'postgres' ? t('Пустое поле сохраняет текущее подключение. Другой адрес переносит данные в указанную базу.')
        : database.postgres_configured ? t('Пустое поле использует DATABASE_URL.') : t('Укажите URL подключения к PostgreSQL.');
      const remote = mode.value === 'remote';
      show(installSel.label, install, remote);
      show(addressLabel, address, remote);
      address.required = remote;
      const samePanel = remote
        ? !panel.local && originalAddress !== '' && panelAddressKey(address.value.trim()) === originalAddress && (panel.install_type || 'docs') === install.value
        : panel.local;
      token.required = !samePanel || !panel.token_set;
      tokenHint.textContent = token.required ? t('Введите токен для выбранной панели.') : t('Пустое поле сохраняет текущий токен.');
      const docs = remote && install.value === 'docs';
      show(keyLabel, key, docs && !panel.api_key_from_env);
      show(cookieLabel, cookie, remote && install.value === 'egames');
      envKey.hidden = !docs || !panel.api_key_from_env;
      key.placeholder = samePanel && panel.api_key_set ? t('Пустое поле сохраняет текущий ключ') : '';
      cookie.placeholder = samePanel && panel.cookie_set ? t('Пустое поле сохраняет текущую cookie') : '';
    }
    kind.onchange = provision.onchange = mode.onchange = install.onchange = address.oninput = updateFields;
    updateFields();
    cancel.onclick = () => {
      reconfigurePanel.open = false;
      discardReconfigure();
      reconfigureSummary.focus();
    };
    form.onsubmit = async event => {
      event.preventDefault();
      if (databaseSubmitPending || !isCurrent()) return;
      const connection = dsn.disabled ? '' : dsn.value.trim();
      const provisionPostgres = !provision.disabled && provision.checked;
      const changesDatabase = database.kind !== kind.value || connection !== '';
      const question = t('Проверить подключение к панели и применить настройки?') + (provisionPostgres ? t(' Docker Compose запустит PostgreSQL на сервере.') : '') +
        (changesDatabase ? t(' При переносе данные в целевой базе ') + databaseLabels[kind.value] + t(' будут заменены.') : '');
      if (!await uiConfirm(question)) return;
      databaseSubmitPending = true;
      submit.disabled = cancel.disabled = true;
      reconfigureMessage.textContent = t('Запуск перенастройки…');
      try {
        await request('/api/admin/reconfigure', {
          expected: database.kind, kind: kind.value, dsn: connection, confirm: true, provision_postgres: provisionPostgres,
          panel: {mode: mode.value, install_type: install.disabled ? '' : install.value, base_url: address.disabled ? '' : address.value.trim(),
            api_token: token.value.trim(), api_key: key.disabled ? '' : key.value.trim(), cookie: cookie.disabled ? '' : cookie.value.trim()},
        });
        startDatabaseWatch(true);
      } catch (_) {
        if (isCurrent()) reconfigureMessage.textContent = t('Не удалось запустить перенастройку. Проверьте настройки подключения и состояние базы.');
      } finally {
        databaseSubmitPending = false;
        submit.disabled = cancel.disabled = false;
      }
    };
    reconfigureEditor.replaceChildren(form);
  }
  async function loadReconfigure() {
    const isCurrent = reconfigureCurrent = reconfigureSeq();
    reconfigureMessage.textContent = t('Загрузка текущих настроек…');
    reconfigureEditor.replaceChildren();
    try {
      const [database, panel] = await Promise.all([request('/api/admin/database'), request('/api/admin/panel')]);
      if (!reconfigurePanel.open || !isCurrent()) return;
      if (!databaseLabels[database.kind]) throw Error('active database unavailable');
      reconfigureMessage.textContent = '';
      renderReconfigureForm(database, panel, isCurrent);
    } catch (_) {
      if (!reconfigurePanel.open || !isCurrent()) return;
      reconfigureMessage.textContent = t('Не удалось загрузить текущие настройки.');
      reconfigureEditor.replaceChildren(button(t('Повторить загрузку'), loadReconfigure, 'btn sec'));
    }
  }
  reconfigurePanel.ontoggle = () => {
    if (reconfigurePanel.open) loadReconfigure();
    else discardReconfigure();
  };
  section({id: 'database', narrow: true, group: 'system', title: 'База данных', icon: 'db', cards: [databaseCard], load: loadAdminDatabase, reloadOnOpen: true});
}
