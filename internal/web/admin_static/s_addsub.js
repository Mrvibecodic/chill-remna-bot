'use strict';
// Общие настройки доп-подписки, массовая синхронизация, кошелёк.

{
  const addSubBody = h('div', {class: 'form'});
  const addSubStatus = statusLine();
  const addSubSave = button(t('Сохранить'), null, 'btn');
  const addSubSyncState = muted('');
  const addSubSyncRefresh = button(t('Обновить состояние'), null, 'btn sec sm');
  const syncButtons = h('div', {class: 'actions'});
  const addSubCard = columns([group(t('Настройки доп-подписки'), null, addSubBody, addSubStatus, h('div', {class: 'actions'}, addSubSave))],
    [toolGroup(t('Массовая синхронизация'), null, [addSubSyncRefresh], addSubSyncState, syncButtons)]);
  // Поля формы пересобираются при каждой загрузке: список сквадов берётся из панели.
  let addSubForm = null;
  const loadAddSub = gatedLoad('loadAddSub', async () => {
    const d = await request('/api/admin/addsub');
    const enabled = checkbox(t('Включена'), d.enabled);
    const traffic = h('input', {type: 'number', min: '0', max: '1000000', inputMode: 'numeric', value: String(d.traffic_gb)});
    const name = h('input', {value: d.name});
    const description = h('textarea', {rows: 3});
    description.value = d.description;
    const body = [enabled.wrap, fields(field(t('Название'), name), field(t('Трафик, ГБ (0 — безлимит)'), traffic)), field(t('Описание'), description)];
    let checks = null;
    try {
      const live = await request('/api/admin/trial/squads');
      if (live.internal_known) {
        const box = h('div');
        body.push(h('span', {class: 'field-label', text: t('Внутренние сквады')}), box);
        checks = squadChecks(box, live.internal, d.squads || []);
        const gone = (d.squads || []).filter(id => !(id in (live.internal || {})));
        if (gone.length) body.push(muted(t('Удалённые в панели сквады будут сняты: ') + gone.join(', ')));
      } else body.push(muted(t('Сквады панели недоступны; сохранённый список останется прежним.')));
    } catch (e) {
      body.push(muted(t('Сквады панели недоступны; сохранённый список останется прежним.')));
    }
    addSubBody.replaceChildren(...body);
    addSubForm = {enabled: enabled.input, traffic, name, description, checks};
  });
  needsLoad('loadAddSub', addSubSave);
  addSubSave.onclick = async () => {
    const f = addSubForm;
    if (!filledNumbers(f.traffic)) return;
    const q = {enabled: f.enabled.checked, traffic_gb: Number(f.traffic.value), name: f.name.value, description: f.description.value};
    if (f.checks !== null) q.squads = checkedIds(f.checks);
    await saveThenReload({button: addSubSave, status: addSubStatus, save: () => request('/api/admin/addsub', q), reload: loadAddSub,
      fail: t('Не удалось сохранить настройки.')});
  };
  for (const [only, label] of [[true, 'Обновить существующие'], [false, 'Создать или обновить для всех']]) {
    const b = button(t(label), null, 'btn sec');
    b.onclick = async () => {
      if (!await uiConfirm(t(label) + t(' доп-подписки? Операция изменит данные пользователей в панели.'))) return;
      b.disabled = true;
      try {
        await request('/api/admin/addsub/sync', {confirm: true, only_existing: only});
        await loadAddSubSync();
        uiAlert(t('Синхронизация запущена. Итог придёт администратору в Telegram.'));
      } catch (e) {
        uiAlert(t('Не удалось запустить: проверьте подключение, включение доп-подписок и уже выполняющуюся синхронизацию.'));
      } finally {
        b.disabled = false;
      }
    };
    syncButtons.append(b);
  }
  async function loadAddSubSync() {
    const d = await request('/api/admin/addsub/sync');
    addSubSyncState.textContent = d.running ? t('Синхронизация выполняется.') : t('Синхронизация не выполняется. Итоги отправляются администратору в Telegram.');
  }
  const reloadSync = () => loadAddSubSync().catch(() => { addSubSyncState.textContent = t('Не удалось получить состояние.'); });
  addSubSyncRefresh.onclick = reloadSync;
  section({id: 'addsub', group: 'sales', title: 'Допподписка', icon: 'box', cards: [addSubCard], loads: [
    () => loadAddSub().catch(() => { addSubStatus.textContent = t('Не удалось загрузить настройки.'); }),
    reloadSync,
  ]});
}

{
  // Кошелёк: остаток на балансах, пополнение, прогноз.
  const walletTiles = h('div', {class: 'tiles'});
  const walletFields = {};
  const walletSwitches = switches();
  for (const [key, label] of [['topup', 'Разрешить пополнение'], ['hide_forecast', 'Скрыть прогноз расхода баланса']]) {
    const c = checkbox(t(label));
    walletSwitches.append(c.wrap);
    walletFields[key] = c.input;
  }
  const walletStatus = statusLine();
  const walletSave = button(t('Сохранить'), null, 'btn');
  const walletCard = card('', walletTiles, walletSwitches, walletStatus, h('div', {class: 'actions'}, walletSave));
  const loadWallet = gatedLoad('loadWallet', async () => {
    const d = await request('/api/admin/wallet');
    const k = BigInt(d.held_kopecks), abs = k < 0n ? -k : k;
    walletTiles.replaceChildren(tile(t('Остаток на балансах'), (k < 0n ? '-' : '') + abs / 100n + ',' + String(abs % 100n).padStart(2, '0') + ' ₽'),
      tile(t('Пользователей с балансом'), d.holders));
    for (const [key, input] of Object.entries(walletFields)) input.checked = !!d[key];
  });
  needsLoad('loadWallet', walletSave);
  walletSave.onclick = () => saveThenReload({button: walletSave, status: walletStatus, reload: loadWallet,
    save: () => request('/api/admin/wallet', {topup: walletFields.topup.checked, hide_forecast: walletFields.hide_forecast.checked}),
    fail: t('Не удалось сохранить настройки кошелька.')});
  section({id: 'wallet', narrow: true, group: 'sales', title: 'Кошелёк', icon: 'wallet', cards: [walletCard],
    load: () => loadWallet().catch(() => { walletStatus.textContent = t('Не удалось загрузить кошелёк.'); })});
}
