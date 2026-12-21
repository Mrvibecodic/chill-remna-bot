'use strict';
// Грейс после окончания оплаченного срока.

{
  const enabled = checkbox(t('Включён'));
  const resetExit = checkbox(t('Сбрасывать трафик на выходе из грейса'));
  const number = () => h('input', {type: 'number', min: '0', inputMode: 'numeric'});
  const days = number();
  days.min = '1';
  days.max = '90';
  const trafficGB = number();
  const deviceLimit = number();
  const strategy = strategySelect(['NO_RESET', 'DAY', 'WEEK', 'MONTH', 'MONTH_ROLLING']);
  const internalSquad = h('select');
  const externalSquad = h('select');
  const active = h('a', {href: '#users/grace', class: 'link', text: '—'});
  const stats = h('div');
  const statsCard = group(t('Итоги грейса'),
    t('Оплатили — во время грейса была покупка (в том числе с баланса). Продлены без оплаты — срок выдан админом, бонусом или изменён в панели. Считаются грейсы, закончившиеся после обновления бота.'),
    stats);
  const graceStatus = statusLine();
  const graceSave = button(t('Сохранить'), null, 'btn');
  const graceCard = group(t('Грейс'),
    t('Когда оплаченный срок кончается, бот продлевает подписку на несколько дней с условиями грейса. По концу грейса учётке возвращаются прежние сквады и лимиты. Покупка во время грейса считается от сегодня. Триалу и трафик-тарифу грейс не даётся.'),
    switches(enabled.wrap, resetExit.wrap),
    fields(
      field(t('Длительность, дней'), days),
      field(t('Трафик, ГБ (0 — безлимит)'), trafficGB),
      field(t('Лимит устройств (0 — не менять)'), deviceLimit),
      field(t('Стратегия сброса трафика'), strategy),
      field(t('Внутренний сквад'), internalSquad),
      field(t('Внешний сквад'), externalSquad)),
    h('p', {class: 'muted'}, h('span', {text: t('Сейчас в грейсе') + ': '}), active),
    graceStatus, h('div', {class: 'actions'}, graceSave));

  // Итоги: за 30 дней и за всё время; оплатившие — доля от закончившихся.
  function showStats(d) {
    if (!d.stats_30 || !d.stats_all) {
      stats.replaceChildren(muted(t('Итоги не загрузились.')));
      return;
    }
    const block = (title, s) => {
      const ended = s.paid + s.renewed + s.expired;
      return h('div', {class: 'sub'}, text('h3', title), h('div', {class: 'tiles'},
        tile(t('Началось'), s.started),
        tile(t('Оплатили'), s.paid, ended ? Math.round(s.paid / ended * 100) + t('% закончившихся') : null),
        tile(t('Продлены без оплаты'), s.renewed),
        tile(t('Истекли'), s.expired)));
    };
    stats.replaceChildren(block(t('За 30 дней'), d.stats_30), block(t('За всё время'), d.stats_all));
  }
  const fillSquads = (select, list, value) => {
    select.replaceChildren(option('', t('Не менять')));
    for (const [id, name] of Object.entries(list || {})) select.append(option(id, name));
    // Сквад, удалённый в панели, остаётся в списке, чтобы его было видно.
    if (value && !(value in (list || {}))) select.append(option(value, value));
    select.value = value || '';
  };
  const graceSeq = sequence();
  const loadGrace = gatedLoad('loadGrace', async () => {
    const current = graceSeq();
    const [d, squads] = await Promise.all([request('/api/admin/grace'), request('/api/admin/trial/squads').catch(() => ({}))]);
    if (!current()) return;
    enabled.input.checked = !!d.enabled;
    resetExit.input.checked = !!d.reset_traffic_exit;
    days.value = String(d.days ?? 7);
    trafficGB.value = String(d.traffic_gb ?? 0);
    deviceLimit.value = String(d.device_limit ?? 0);
    strategy.value = d.strategy || 'NO_RESET';
    fillSquads(internalSquad, squads.internal, d.internal_squad);
    fillSquads(externalSquad, squads.external, d.external_squad);
    active.textContent = String(d.active || 0);
    showStats(d);
    emit('grace-loaded', d);
    graceStatus.textContent = squads.internal_known === false ? t('Панель недоступна или не вернула список сквадов.') : '';
  });
  needsLoad('loadGrace', graceSave);
  graceSave.onclick = async () => {
    if (!filledNumbers(days, trafficGB, deviceLimit)) return;
    const payload = {
      enabled: enabled.input.checked,
      reset_traffic_exit: resetExit.input.checked,
      days: Number(days.value),
      traffic_gb: Number(trafficGB.value),
      device_limit: Number(deviceLimit.value),
      strategy: strategy.value,
      internal_squad: internalSquad.value,
      external_squad: externalSquad.value,
    };
    await saveThenReload({button: graceSave, status: graceStatus, save: () => request('/api/admin/grace', payload), reload: loadGrace,
      fail: t('Не удалось сохранить грейс. Проверьте длительность (1–90 дней) и сквады.')});
  };
  section({id: 'grace', group: 'sales', title: 'Грейс', icon: 'clock', cards: [columns([graceCard], [statsCard])],
    load: () => loadGrace().catch(() => { graceStatus.textContent = t('Не удалось загрузить настройки грейса.'); })});
}
