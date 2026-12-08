'use strict';
// Общие настройки доп-подписки, массовая синхронизация, кошелёк.

{
  const addSubBody = h('div', {class: 'form'});
  const addSubSyncState = muted('');
  const addSubSyncRefresh = button(t('Обновить состояние'), null, 'btn sec sm');
  const syncButtons = h('div', {class: 'actions'});
  const addSubCard = columns([group(t('Настройки доп-подписки'), null, addSubBody)],
    [h('section', {class: 'card'}, h('div', {class: 'card-head'}, text('h2', t('Массовая синхронизация')), addSubSyncRefresh), addSubSyncState, syncButtons)]);
  async function loadAddSub() {
    const d = await request('/api/admin/addsub');
    addSubBody.replaceChildren();
    const enabled = checkbox(t('Включена'), d.enabled);
    const traffic = h('input', {type: 'number', min: '0', max: '1000000', inputMode: 'numeric', value: String(d.traffic_gb)});
    const name = h('input', {value: d.name});
    const description = h('textarea', {rows: 3});
    description.value = d.description;
    addSubBody.append(enabled.wrap, fields(field(t('Название'), name), field(t('Трафик, ГБ (0 — безлимит)'), traffic)), field(t('Описание'), description));
    let checks = null;
    try {
      const live = await request('/api/admin/trial/squads');
      if (live.internal_known) {
        addSubBody.append(h('span', {class: 'field-label', text: t('Внутренние сквады')}));
        checks = squadChecks(addSubBody, live.internal, d.squads || []);
        const gone = (d.squads || []).filter(id => !(id in (live.internal || {})));
        if (gone.length) addSubBody.append(muted(t('Удалённые в панели сквады будут сняты: ') + gone.join(', ')));
      } else addSubBody.append(muted(t('Сквады панели недоступны; сохранённый список останется прежним.')));
    } catch (e) {
      addSubBody.append(muted(t('Сквады панели недоступны; сохранённый список останется прежним.')));
    }
    const save = button(t('Сохранить'), null, 'btn');
    save.onclick = async () => {
      if (!filledNumbers(traffic)) return;
      const q = {enabled: enabled.input.checked, traffic_gb: Number(traffic.value), name: name.value, description: description.value};
      if (checks !== null) q.squads = checks.filter(([, i]) => i.checked).map(([id]) => id);
      save.disabled = true;
      try {
        await request('/api/admin/addsub', q);
      } catch (e) {
        uiAlert(t('Не удалось сохранить настройки.'));
        save.disabled = false;
        return;
      }
      try {
        await loadAddSub();
        toast(t('Сохранено.'));
      } catch (_) {
        uiAlert(t('Сохранено, но данные раздела не обновились. Обновите страницу.'));
        save.disabled = false;
      }
    };
    addSubBody.append(h('div', {class: 'actions foot'}, save));
  }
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
  section({id: 'addsub', group: 'sales', title: 'Допподписка', icon: 'box', cards: [addSubCard], load: async () => {
    await loadAddSub().catch(() => { addSubBody.textContent = t('Не удалось загрузить настройки.'); });
    await reloadSync();
  }});
}

{
  // Кошелёк: остаток на балансах, пополнение, прогноз.
  const walletBody = h('div', {class: 'form'});
  const walletCard = card('', walletBody);
  async function loadWallet() {
    const d = await request('/api/admin/wallet');
    walletBody.replaceChildren();
    const k = BigInt(d.held_kopecks), abs = k < 0n ? -k : k;
    walletBody.append(h('div', {class: 'tiles'},
      h('div', {class: 'tile'}, h('span', {text: t('Остаток на балансах')}), h('b', {text: (k < 0n ? '-' : '') + abs / 100n + ',' + String(abs % 100n).padStart(2, '0') + ' ₽'})),
      h('div', {class: 'tile'}, h('span', {text: t('Пользователей с балансом')}), h('b', {text: String(d.holders)}))));
    const inputs = {};
    const list = switches();
    walletBody.append(list);
    for (const [key, label] of [['topup', 'Разрешить пополнение'], ['hide_forecast', 'Скрыть прогноз расхода баланса']]) {
      const c = checkbox(t(label), d[key]);
      list.append(c.wrap);
      inputs[key] = c.input;
    }
    const save = button(t('Сохранить'), null, 'btn');
    save.onclick = async () => {
      save.disabled = true;
      try {
        await request('/api/admin/wallet', {topup: inputs.topup.checked, hide_forecast: inputs.hide_forecast.checked});
      } catch (e) {
        uiAlert(t('Не удалось сохранить настройки кошелька.'));
        save.disabled = false;
        return;
      }
      try {
        await loadWallet();
        toast(t('Сохранено.'));
      } catch (_) {
        uiAlert(t('Сохранено, но данные раздела не обновились. Обновите страницу.'));
        save.disabled = false;
      }
    };
    walletBody.append(h('div', {class: 'actions foot'}, save));
  }
  section({id: 'wallet', narrow: true, group: 'sales', title: 'Кошелёк', icon: 'wallet', cards: [walletCard],
    load: () => loadWallet().catch(() => { walletBody.textContent = t('Не удалось загрузить кошелёк.'); })});
}
