'use strict';
// Пробный период: быстрая настройка, полные настройки, сквады триала.

{
  const trialFields = {};
  const trialForm = h('div', {class: 'form'});
  for (const [k, label] of [['enabled', 'Включён'], ['allow_buy', 'Разрешить покупку во время триала'], ['email', 'Разрешить для почтовых аккаунтов'], ['reset_unused', 'Возвращать неиспользованный триал']]) {
    const c = checkbox(t(label));
    trialForm.append(c.wrap);
    trialFields[k] = c.input;
  }
  const numbers = h('div', {class: 'grid2'});
  for (const [k, label, max] of [['days', 'Длительность, дней', null], ['traffic_gb', 'Трафик, ГБ (0 — безлимит)', null], ['device_limit', 'Лимит устройств (0 — по умолчанию)', null],
    ['reset_unused_pct', 'Порог использованного трафика, %', 99], ['reset_unused_max', 'Максимум возвратов', 10]]) {
    const i = h('input', {type: 'number', min: '0', inputMode: 'numeric'});
    if (max !== null) i.max = String(max);
    numbers.append(field(t(label), i));
    trialFields[k] = i;
  }
  const trialStrategy = h('select');
  for (const v of ['', 'MONTH', 'WEEK', 'MONTH_ROLLING', 'DAY', 'NO_RESET']) trialStrategy.append(option(v, v || t('Как у базового тарифа')));
  numbers.append(field(t('Стратегия сброса трафика'), trialStrategy));
  trialFields.strategy = trialStrategy;
  const trialSquads = muted('');
  const trialSave = button(t('Сохранить'), null, 'btn');
  trialForm.append(numbers, trialSquads, h('div', {class: 'actions'}, trialSave));

  // Быстрая настройка: длительность, трафик, устройства и включение одним запросом.
  const quickTrialForm = h('form', {class: 'form'});
  const quickTrialStatus = statusLine();
  const quickTrial = h('details', {class: 'group'}, text('summary', t('Быстрая настройка триала')), quickTrialForm, quickTrialStatus);
  const quickTrialInputs = {};
  const quickTrialTouched = new Set();
  const quickGrid = h('div', {class: 'grid2'});
  for (const [key, labelText, min, max] of [['days', 'Длительность, дней', 1, 30], ['traffic_gb', 'Трафик, ГБ (0 — безлимит)', 0], ['device_limit', 'Лимит устройств (0 — настройка панели)', 0]]) {
    const input = h('input', {type: 'number', min: String(min), required: true, inputMode: 'numeric'});
    if (max !== undefined) input.max = String(max);
    input.addEventListener('input', () => quickTrialTouched.add(key));
    quickGrid.append(field(t(labelText), input));
    quickTrialInputs[key] = input;
  }
  const quickTrialSubmit = h('button', {class: 'btn', type: 'submit', text: t('Сохранить и включить триал')});
  quickTrialForm.append(quickGrid, h('div', {class: 'actions'}, quickTrialSubmit));
  let trialSeq = sequence();
  let quickTrialSaveVersion = 0;
  const quickTrialSettings = new Set(['enabled', 'days', 'traffic_gb', 'device_limit']);
  function refreshQuickTrialDraft() {
    if (!quickTrial.open || quickTrialSubmit.disabled) return;
    for (const [key, input] of Object.entries(quickTrialInputs)) {
      if (!quickTrialTouched.has(key)) input.value = trialFields[key].value;
    }
  }
  quickTrial.ontoggle = () => {
    if (!quickTrial.open) return;
    quickTrialTouched.clear();
    refreshQuickTrialDraft();
    quickTrialStatus.textContent = '';
  };
  quickTrialForm.onsubmit = async event => {
    event.preventDefault();
    const payload = Object.fromEntries(Object.entries(quickTrialInputs).map(([key, input]) => [key, input.valueAsNumber]));
    quickTrialSubmit.disabled = true;
    quickTrialStatus.textContent = t('Сохранение…');
    try {
      await request('/api/admin/trial/quick', payload);
      quickTrialSaveVersion++;
      for (const [key, value] of Object.entries(payload)) trialFields[key].value = String(value);
      trialFields.enabled.checked = true;
      quickTrialStatus.textContent = t('Настройки сохранены. Триал включён.');
    } catch (_) {
      quickTrialStatus.textContent = t('Не удалось сохранить настройки триала.');
    } finally {
      quickTrialSubmit.disabled = false;
    }
  };

  const loadTrial = gatedLoad('loadTrial', async () => {
    const current = trialSeq();
    const savedVersion = quickTrialSaveVersion;
    const data = await request('/api/admin/trial');
    if (!current()) return;
    for (const [key, input] of Object.entries(trialFields)) {
      if (savedVersion !== quickTrialSaveVersion && quickTrialSettings.has(key)) continue;
      if (input.type === 'checkbox') input.checked = !!data[key];
      else input.value = String(data[key] ?? (key === 'strategy' ? '' : 0));
    }
    trialSquads.textContent = t('Выбранные сквады: ') + ((data.internal_squads || []).join(', ') || t('нет')) + (data.external_squad_uuid ? ' · ' + data.external_squad_uuid : '');
    refreshQuickTrialDraft();
  });
  needsLoad('loadTrial', trialSave);
  trialSave.onclick = async () => {
    if (!filledNumbers(...Object.values(trialFields).filter(i => i.type === 'number'))) return;
    const q = {};
    for (const [k, i] of Object.entries(trialFields)) q[k] = i.type === 'checkbox' ? i.checked : i.type === 'number' ? Number(i.value) : i.value;
    trialSave.disabled = true;
    await saveThenReload(() => request('/api/admin/trial', q), loadTrial, t('Не удалось сохранить настройки. Проверьте диапазоны и максимум возвратов.'));
    trialSave.disabled = false;
  };

  // Сквады триала.
  const trialSquadContent = h('div');
  const trialSquadReload = button(t('Обновить сквады'), null, 'btn sec sm');
  const trialSquadEditor = h('div', {class: 'sub'}, h('div', {class: 'ch'}, text('h3', t('Сквады триала')), h('div', {class: 'sp'}), trialSquadReload), trialSquadContent);
  async function loadTrialSquads() {
    const [available, current] = await Promise.all([request('/api/admin/trial/squads'), request('/api/admin/trial')]);
    trialSquadContent.replaceChildren();
    if (!available.internal_known || !available.external_known) {
      trialSquadContent.append(muted(t('Панель недоступна или не вернула список сквадов.')));
      return;
    }
    const stale = (current.internal_squads || []).filter(id => !(id in (available.internal || {})));
    if (current.external_squad_uuid && !(current.external_squad_uuid in (available.external || {}))) stale.push(current.external_squad_uuid);
    if (stale.length) trialSquadContent.append(muted(t('Удалённые в панели сквады будут сняты при сохранении: ') + stale.join(', ')));
    const checks = squadChecks(trialSquadContent, available.internal, current.internal_squads || []);
    const select = squadSelect(available.external, current.external_squad_uuid || '', t('Нет'));
    const save = button(t('Сохранить сквады'), null, 'btn');
    trialSquadContent.append(field(t('Внешний сквад'), select), h('div', {class: 'actions'}, save));
    save.onclick = async () => {
      save.disabled = true;
      try {
        await request('/api/admin/trial/squads', {internal: checks.filter(([, i]) => i.checked).map(([id]) => id), external: select.value});
        await loadTrial();
        await loadTrialSquads();
        toast(t('Сохранено.'));
      } catch (e) {
        uiAlert(t('Не удалось сохранить сквады. Проверьте подключение панели и обновите список.'));
        save.disabled = false;
      }
    };
  }
  const reloadTrialSquads = () => loadTrialSquads().catch(() => { trialSquadContent.textContent = t('Не удалось загрузить сквады.'); });
  trialSquadReload.onclick = reloadTrialSquads;

  const trialCard = card('', quickTrial, trialForm, trialSquadEditor);
  section({id: 'trial', group: 'sales', title: 'Пробный период', icon: 'gift', cards: [trialCard], load: async () => {
    await loadTrial().catch(() => { trialSquads.textContent = t('Не удалось загрузить настройки триала.'); });
    await reloadTrialSquads();
  }});
}
