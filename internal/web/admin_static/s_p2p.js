'use strict';

// Колонка настроек рядом со списком заявок.
const p2pSideColumn = h('div', {class: 'col'});
// Ручные платежи на проверке: чек, сумма пополнения, решение.

{
  const p2pList = h('div', {class: 'list'});
  const p2pRefresh = button(t('Обновить'), null, 'btn sec');
  const p2pCard = card('', h('div', {class: 'actions'}, p2pRefresh), p2pList);
  async function loadP2P() {
    const d = await request('/api/admin/p2p');
    p2pList.replaceChildren();
    const items = d.items || [];
    emit('p2p-count', items.length);
    if (!items.length) p2pList.append(muted(t('Нет заявок на проверке.')));
    for (const item of items) {
      const info = h('div', {class: 'row-main'},
        h('b', {text: t('Заявка ') + item.id + ' · ' + item.price + ' ₽'}),
        h('span', {class: 'muted', text: t('Пользователь ') + item.user_id + ' · ' + item.created_at}));
      if (item.receipt === 'available') info.append(h('a', {href: '/api/admin/p2p/' + encodeURIComponent(item.id) + '/receipt', text: t('Скачать чек')}));
      else info.append(h('span', {class: 'muted', text: item.receipt === 'telegram_only' ? t('Чек доступен в Telegram') : t('Чек отсутствует')}));
      const controls = h('div', {class: 'actions'});
      if (item.is_topup) {
        controls.append(button(t('Изменить сумму'), async () => {
          const v = await uiPrompt(t('Новая сумма в рублях'), item.price);
          if (v === null) return;
          try {
            await request('/api/admin/p2p/' + encodeURIComponent(item.id) + '/amount', {amount: v});
            await loadP2P();
          } catch (e) {
            uiAlert(t('Не удалось изменить сумму.'));
          }
        }, 'btn sec sm'));
      }
      for (const [action, label] of [['approve', 'Подтвердить'], ['reject', 'Отклонить']]) {
        const b = button(t(label), null, action === 'approve' ? 'btn sm' : 'btn sec sm danger-text');
        b.onclick = async () => {
          let reason = '';
          if (action === 'reject') {
            reason = await uiPrompt(t('Причина отказа'), '');
            if (reason === null) return;
          }
          if (!await uiConfirm(t(label) + t(' заявку ') + item.id + t(' на ') + item.price + ' ₽?', {ok: t(label), danger: action === 'reject'})) return;
          b.disabled = true;
          try {
            const result = await request('/api/admin/p2p/' + encodeURIComponent(item.id) + '/' + action, {confirm: true, reason, price: item.price});
            await loadP2P();
            if (result.partial) throw Error('payment follow-up incomplete');
            uiAlert(t('Решение обработано.'));
          } catch (e) {
            uiAlert(t('Результат не подтверждён. Проверьте заявку и подписку перед повтором.'));
          } finally {
            b.disabled = false;
          }
        };
        controls.append(b);
      }
      p2pList.append(h('div', {class: 'row'}, info, controls));
    }
  }
  const reloadP2P = () => loadP2P().catch(() => { p2pList.textContent = t('Не удалось загрузить заявки.'); });
  p2pRefresh.onclick = reloadP2P;
  section({id: 'p2p', group: 'sales', title: 'Ручные платежи', icon: 'hand', cards: [h('div', {class: 'cols with-aside'}, p2pSideColumn, h('div', {class: 'col'}, p2pCard))], load: reloadP2P});
}

{
  // Настройки переводов.
  const p2pEnabled = checkbox(t('Включить переводы')), p2pOpen = checkbox(t('Показывать реквизиты всем')), p2pRotate = checkbox(t('Чередовать реквизиты'));
  const p2pCurrency = h('input');
  const p2pCards = h('textarea', {rows: 4, placeholder: t('По одному реквизиту на строку')});
  const p2pSettingsSave = button(t('Сохранить настройки'), null, 'btn');
  const p2pSettingsInfo = statusLine();
  const p2pSettingsCard = group(t('Настройки переводов'), null, switches(p2pEnabled.wrap, p2pOpen.wrap, p2pRotate.wrap), field(t('Валюта переводов (пусто — по умолчанию)'), p2pCurrency),
    field(t('Реквизиты для переводов, по одной строке'), p2pCards), p2pSettingsInfo, h('div', {class: 'actions'}, p2pSettingsSave));
  p2pSideColumn.append(p2pSettingsCard);
  const loadP2PSettings = gatedLoad('loadP2PSettings', async () => {
    const d = await request('/api/admin/p2p/settings');
    p2pEnabled.input.checked = d.enabled;
    p2pOpen.input.checked = d.open_for_all;
    p2pRotate.input.checked = d.rotate;
    p2pCurrency.value = d.currency || '';
    p2pCards.value = (d.cards || []).join('\n');
  });
  needsLoad('loadP2PSettings', p2pSettingsSave);
  p2pSettingsSave.onclick = async () => {
    if (p2pOpen.input.checked && !await uiConfirm(t('Показывать реквизиты всем пользователям без отдельного одобрения?'))) return;
    p2pSettingsSave.disabled = true;
    try {
      await request('/api/admin/p2p/settings', {
        enabled: p2pEnabled.input.checked, open_for_all: p2pOpen.input.checked, rotate: p2pRotate.input.checked, currency: p2pCurrency.value,
        cards: p2pCards.value.split(/\r?\n/).map(s => s.trim()).filter(Boolean),
      });
    } catch (e) {
      p2pSettingsInfo.textContent = t('Не удалось сохранить настройки.');
      p2pSettingsSave.disabled = false;
      return;
    }
    try {
      await loadP2PSettings();
      p2pSettingsInfo.textContent = t('Настройки сохранены.');
    } catch (_) {
      p2pSettingsInfo.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      p2pSettingsSave.disabled = false;
    }
  };
  extendSection('p2p', null, () => loadP2PSettings().catch(() => { p2pSettingsInfo.textContent = t('Не удалось загрузить настройки.'); }));
}
