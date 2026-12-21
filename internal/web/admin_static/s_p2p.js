'use strict';
// Ручные платежи: заявки на проверке (чек, сумма пополнения, решение)
// и настройки переводов колонкой рядом со списком.

{
  const p2pList = h('div', {class: 'list'});
  const p2pRefresh = button(t('Обновить'), null, 'btn sec');
  const p2pCard = toolGroup(t('На проверке'), null, [p2pRefresh], p2pList);
  // Чек показывается на месте; файл, который не картинка (PDF), скачивается.
  function receiptPreview(url) {
    const box = h('div', {class: 'receipt'});
    const download = h('a', {href: url, text: t('Скачать чек')});
    const show = button(t('Показать чек'), () => {
      const image = h('img', {src: url, alt: t('Чек об оплате')});
      image.onerror = () => box.replaceChildren(muted(t('Чек не картинка: откройте его файлом.')), download);
      box.replaceChildren(image, h('div', {class: 'actions'}, button(t('Скрыть'), () => box.replaceChildren(show, download), 'btn sec sm'), download));
    }, 'btn sec sm');
    box.append(show, download);
    return box;
  }
  let shownCount = 0;
  // Что покупают: пополнение, тариф и срок.
  const p2pWhat = item => (item.is_topup ? t('пополнение баланса') : [item.plan_name, item.months ? t('мес.: ') + item.months : ''].filter(Boolean).join(' · ') || t('покупка'));
  const p2pSum = item => item.price + ' ' + (item.currency || '₽');
  async function loadP2P() {
    const d = await request('/api/admin/p2p');
    p2pList.replaceChildren();
    const items = d.items || [];
    shownCount = items.length;
    setPending({p2p: items.length});
    if (!items.length) p2pList.append(muted(t('Нет заявок на проверке.')));
    for (const item of items) {
      const info = h('div', {class: 'row-main'},
        h('b', {text: p2pSum(item) + ' · ' + p2pWhat(item)}),
        h('span', {class: 'muted'}, personLink(item.user), ' · ' + dateTime(item.created_at) + t(' · заявка ') + item.id),
        item.card ? h('span', {class: 'muted', text: t('Реквизит: ') + item.card}) : null,
        item.comment ? h('span', {class: 'muted', text: t('Комментарий: ') + item.comment}) : null);
      if (item.receipt === 'available') info.append(receiptPreview('/api/admin/p2p/' + encodeURIComponent(item.id) + '/receipt'));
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
          if (!await uiConfirm(t(label) + t(' заявку ') + item.id + t(' на ') + p2pSum(item) + t('. Пользователь: ') + personName(item.user) + '?', {ok: t(label), danger: action === 'reject'})) return;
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

  // Решённые заявки: последние 50, недавно решённые сверху.
  const historyList = h('div', {class: 'list'});
  const historyShow = button(t('Показать'), null, 'btn sec');
  const historyCard = toolGroup(t('Решённые'), t('Последние 50 одобренных и отклонённых заявок.'), [historyShow], historyList);
  historyShow.onclick = async () => {
    historyShow.disabled = true;
    historyList.textContent = t('Загрузка…');
    try {
      const d = await request('/api/admin/p2p/history');
      historyList.replaceChildren(...d.items.map(item => h('div', {class: 'row'},
        h('div', {class: 'row-main'}, h('b', {text: p2pSum(item) + ' · ' + p2pWhat(item)}),
          h('span', {class: 'muted'}, personLink(item.user), ' · ' + t('решено ') + dateTime(item.decided_at || item.created_at) + t(' · заявка ') + item.id),
          item.comment ? h('span', {class: 'muted', text: t('Комментарий: ') + item.comment}) : null),
        h('span', {class: 'pill ' + (item.status === 'approved' ? 'good' : 'bad'), text: item.status === 'approved' ? t('одобрена') : t('отклонена')}))));
      if (!d.items.length) historyList.append(muted(t('Решённых заявок нет.')));
      historyShow.textContent = t('Обновить');
    } catch (_) {
      historyList.textContent = t('Не удалось загрузить заявки.');
    } finally {
      historyShow.disabled = false;
    }
  };
  p2pRefresh.onclick = reloadP2P;
  reloadOnPending('p2p', counts => counts.p2p !== shownCount, reloadP2P);

  // Настройки переводов.
  const p2pEnabled = checkbox(t('Включить переводы')), p2pOpen = checkbox(t('Показывать реквизиты всем')), p2pRotate = checkbox(t('Чередовать реквизиты'));
  const p2pCurrency = h('input');
  const p2pCards = h('textarea', {rows: 4, placeholder: t('По одному реквизиту на строку')});
  const p2pSettingsSave = button(t('Сохранить настройки'), null, 'btn');
  const p2pSettingsInfo = statusLine();
  const p2pSettingsCard = group(t('Настройки переводов'), null, switches(p2pEnabled.wrap, p2pOpen.wrap, p2pRotate.wrap), field(t('Валюта переводов (пусто — по умолчанию)'), p2pCurrency),
    field(t('Реквизиты для переводов, по одной строке'), p2pCards), p2pSettingsInfo, h('div', {class: 'actions'}, p2pSettingsSave));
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
    const q = {
      enabled: p2pEnabled.input.checked, open_for_all: p2pOpen.input.checked, rotate: p2pRotate.input.checked, currency: p2pCurrency.value,
      cards: p2pCards.value.split(/\r?\n/).map(s => s.trim()).filter(Boolean),
    };
    await saveThenReload({button: p2pSettingsSave, status: p2pSettingsInfo, save: () => request('/api/admin/p2p/settings', q), reload: loadP2PSettings,
      fail: t('Не удалось сохранить настройки.'), done: t('Настройки сохранены.')});
  };
  section({id: 'p2p', group: 'sales', title: 'Ручные платежи', icon: 'hand', cards: [h('div', {class: 'cols with-aside list-first'}, h('div', {class: 'col'}, p2pSettingsCard), h('div', {class: 'col'}, p2pCard, historyCard))],
    loads: [reloadP2P, () => loadP2PSettings().catch(() => { p2pSettingsInfo.textContent = t('Не удалось загрузить настройки.'); })]});
}
