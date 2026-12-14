'use strict';
// Маркетинг: промокоды, рассылка, реферальная программа, уведомления.

{
  // Промокоды.
  const promoInput = h('input', {placeholder: 'SALE days 7 100 30'});
  const promoCreate = button(t('Создать или обновить'), null, 'btn');
  const promoItems = h('div', {class: 'list'});
  const promoCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Создать или обновить'), null,
      field(t('Данные промокода'), promoInput, t('Формат: КОД balance|days|traffic|traffic_period значение [число применений] [срок в днях]. Код — до 40 байт.')),
      h('div', {class: 'actions'}, promoCreate))),
    h('div', {class: 'col'}, card(promoItems)));
  async function loadPromos() {
    const data = await request('/api/admin/promos');
    promoItems.replaceChildren();
    for (const p of data.items || []) {
      const label = h('div', {class: 'row-main'},
        h('b', {text: (p.Disabled ? '⏸ ' : '') + p.Code}),
        h('span', {class: 'muted', text: p.Kind + ' ' + p.Value + ' · ' + p.Used + '/' + (p.MaxUses > 0 ? p.MaxUses : p.MaxUses < 0 ? 0 : '∞') + ' · ' +
          (p.ExpiresAt ? t('Действует до ') + p.ExpiresAt : t('Без срока')) + (p.Disabled ? t(' · отключён') : '')}));
      const toggle = button(p.Disabled ? t('Включить') : t('Отключить'), null, 'btn sec sm');
      toggle.onclick = async () => {
        toggle.disabled = true;
        try {
          await request('/api/admin/promos/disabled', {value: p.Code, disabled: !p.Disabled});
        } catch (e) {
          uiAlert(t('Не удалось изменить промокод.'));
          toggle.disabled = false;
          return;
        }
        await loadPromos().catch(() => { promoItems.textContent = t('Промокод изменён, но список не обновился. Обновите страницу.'); });
      };
      const src = {bot: t('бот'), miniapp: t('мини-апп'), web: t('веб-кабинет')};
      const uses = button(t('Активации'), () => showHistoryPage(t('Номер страницы активаций'), '/api/admin/promos/uses?code=' + encodeURIComponent(p.Code) + '&page=',
        u => u.telegram_id + ' · ' + u.created_at + (src[u.source] ? ' · ' + src[u.source] : ''), t('Не удалось загрузить активации.')), 'btn sec sm');
      const del = button(t('Удалить'), async () => {
        if (!await uiConfirm(t('Удалить промокод ') + p.Code + t(' вместе с историей активаций?'), {ok: t('Удалить'), danger: true})) return;
        try {
          await request('/api/admin/promos/delete', {value: p.Code});
          await loadPromos();
        } catch (e) {
          uiAlert(t('Не удалось удалить промокод.'));
        }
      }, 'btn sec sm danger-text');
      promoItems.append(h('div', {class: 'row'}, label, h('div', {class: 'actions'}, toggle, uses, del)));
    }
    if (!(data.items || []).length) promoItems.append(muted(t('Промокодов нет.')));
  }
  promoCreate.onclick = async () => {
    promoCreate.disabled = true;
    try {
      await request('/api/admin/promos', {value: promoInput.value});
    } catch (e) {
      uiAlert(t('Не удалось сохранить промокод. Проверьте формат.'));
      return;
    } finally {
      promoCreate.disabled = false;
    }
    promoInput.value = '';
    await loadPromos().catch(() => { promoItems.textContent = t('Не удалось загрузить промокоды.'); });
  };
  section({id: 'promos', group: 'marketing', title: 'Промокоды', icon: 'tag', cards: [promoCard],
    load: () => loadPromos().catch(() => { promoItems.textContent = t('Не удалось загрузить промокоды.'); })});
}

{
  // Рассылка.
  const broadcastText = h('textarea', {rows: 8, maxLength: 4096, placeholder: t('Текст сообщения. Переменные: {name}, {username}, {id}, {balance}, {expire}')});
  const broadcastSegments = h('div', {class: 'checks'});
  const broadcastState = statusLine();
  const broadcastPreview = button(t('Предварительный просмотр'), null, 'btn');
  const broadcastStop = button(t('Остановить'), null, 'btn sec');
  broadcastStop.disabled = true;
  const broadcastCard = card(field(t('Текст рассылки'), broadcastText), h('div', {class: 'sub'}, text('h3', t('Получатели')),
    muted(t('Получатели: если ничего не выбрано, сообщение получат все.')), broadcastSegments), broadcastState,
    h('div', {class: 'actions'}, broadcastPreview, broadcastStop));
  function segmentCheckbox(key, label) {
    const box = checkbox(label);
    box.input.value = key;
    broadcastSegments.append(box.wrap);
  }
  async function prepareBroadcastSegments() {
    broadcastSegments.replaceChildren();
    segmentCheckbox('trial', t('Пробная подписка'));
    segmentCheckbox('none', t('Без активной подписки'));
    const data = await request('/api/admin/plans');
    for (const plan of data.items || []) segmentCheckbox('p:' + plan.Code, plan.Name || plan.Code);
  }
  async function broadcastStatus() {
    const data = await request('/api/admin/broadcast');
    broadcastStop.disabled = !data.running;
    if (data.stage === 'audience_changed') {
      broadcastState.textContent = t('Получатели изменились. Откройте новый предварительный просмотр.');
      return;
    }
    if (data.stage === 'panel_failed' || data.stage === 'paused') {
      broadcastState.textContent = data.stage === 'panel_failed' ? t('Не удалось сверить подписки с панелью. Рассылка не началась.') : t('Рассылка не началась из-за обслуживания базы.');
      return;
    }
    if (!data.running && !data.finished) {
      broadcastState.textContent = t('Нет активной рассылки');
      return;
    }
    const head = data.running ? t('Рассылка выполняется: ')
      : {stopped: t('Рассылка остановлена: '), failed: t('Рассылка не завершена: '), checkpoint_failed: t('Не удалось сохранить ход рассылки: ')}[data.stage] || t('Рассылка завершена: обработано ');
    broadcastState.textContent = head + data.processed + '/' + data.total + t(' · доставлено ') + data.sent + t(' · ошибок ') + data.failed + t(' · недоступно ') + data.gone;
  }
  broadcastPreview.onclick = async () => {
    broadcastPreview.disabled = true;
    const draft = broadcastText.value;
    const segments = Array.from(broadcastSegments.querySelectorAll('input:checked'), input => input.value);
    try {
      const preview = await request('/api/admin/broadcast/preview', {text: draft, segments});
      if (!await uiConfirm(t('Отправить рассылку?\nПолучатели: ') + preview.audience + t('\nВсего: ') + preview.count + '\n\n' + draft, {ok: t('Отправить')})) return;
      await request('/api/admin/broadcast/start', {nonce: preview.nonce});
      await broadcastStatus();
    } catch (_) {
      uiAlert(t('Не удалось запустить рассылку. Проверьте текст, выбранные сегменты и состояние текущей рассылки.'));
    } finally {
      broadcastPreview.disabled = false;
    }
  };
  broadcastStop.onclick = async () => {
    if (!await uiConfirm(t('Остановить текущую рассылку?'), {ok: t('Остановить'), danger: true})) return;
    broadcastStop.disabled = true;
    try {
      await request('/api/admin/broadcast/stop', {});
      broadcastState.textContent = t('Остановка запрошена.');
    } catch (_) {
      broadcastStop.disabled = false;
      uiAlert(t('Не удалось остановить рассылку.'));
    }
  };
  setInterval(() => {
    if (broadcastCard.getClientRects().length > 0) broadcastStatus().catch(() => {});
  }, 5000);
  section({id: 'broadcast', group: 'marketing', title: 'Рассылка', icon: 'mega', cards: [broadcastCard], load: async () => {
    try {
      await prepareBroadcastSegments();
      await broadcastStatus();
    } catch (_) {
      broadcastState.textContent = t('Не удалось загрузить состояние рассылки.');
    }
  }});
}

{
  // Реферальная программа.
  const refFields = {};
  const referralCard = card();
  let target = referralCard;
  function refSelect(key, label, options) {
    const input = h('select');
    for (const [v, name] of options) input.append(option(v, t(name)));
    target.append(field(t(label), input));
    refFields[key] = input;
  }
  function refNumber(key, label, max) {
    const input = h('input', {type: 'number', min: '0', inputMode: 'numeric'});
    if (max) input.max = String(max);
    target.append(field(t(label), input));
    refFields[key] = input;
  }
  refSelect('enabled', 'Программа', [['true', 'Включена'], ['false', 'Выключена']]);
  const inviter = h('div', {}, text('h3', t('Пригласившему'))), invitee = h('div', {}, text('h3', t('Приглашённому')));
  target = inviter;
  refSelect('bonus_kind', 'Награда пригласившему', [['balance', 'Баланс'], ['days', 'Дни']]);
  refNumber('bonus_value', 'Размер награды');
  refSelect('on_first_pay', 'Когда начислять', [['true', 'После первой оплаты'], ['false', 'При регистрации']]);
  refNumber('percent', 'Процент с платежей', 100);
  target = invitee;
  refSelect('invitee_kind', 'Награда приглашённому', [['', 'Выключена'], ['balance', 'Баланс'], ['days', 'Дни']]);
  refNumber('invitee_value', 'Размер награды приглашённому');
  const refSave = button(t('Сохранить'), null, 'btn');
  const refStatus = statusLine();
  referralCard.append(h('div', {class: 'sub subs'}, inviter, invitee), refStatus, h('div', {class: 'actions'}, refSave));
  const loadReferral = gatedLoad('loadReferral', async () => {
    const d = await request('/api/admin/referral');
    for (const k of Object.keys(refFields)) refFields[k].value = String(d[k] ?? '');
  });
  needsLoad('loadReferral', refSave);
  refSave.onclick = async () => {
    if (!filledNumbers(refFields.bonus_value, refFields.invitee_value, refFields.percent)) return;
    const payload = {
      enabled: refFields.enabled.value === 'true',
      bonus_kind: refFields.bonus_kind.value,
      bonus_value: Number(refFields.bonus_value.value),
      on_first_pay: refFields.on_first_pay.value === 'true',
      invitee_kind: refFields.invitee_kind.value,
      invitee_value: Number(refFields.invitee_value.value),
      percent: Number(refFields.percent.value),
    };
    await saveThenReload({button: refSave, status: refStatus, save: () => request('/api/admin/referral', payload), reload: loadReferral,
      fail: t('Не удалось сохранить настройки.')});
  };
  // Топ пригласивших: по приглашённым, оплатившим или заработанному.
  let topOrder = 'invited';
  const topList = h('div', {class: 'list ref-top', 'aria-live': 'polite'});
  const topSort = h('div', {class: 'seg ref-sort', role: 'radiogroup', 'aria-label': t('Сортировка топа')});
  const topCard = toolGroup(t('Топ рефералов'), t('Оплатили — приглашённые хотя бы с одной оплатой (без триала и выдачи админом). Заработано — сколько пригласившему начислено на баланс за приглашённых; награды днями сюда не входят.'), [topSort], topList);
  const topSeq = sequence();
  const metric = (label, value, active) => h('span', {class: active ? 'on' : ''}, text('span', t(label) + ': '), text('b', String(value)));
  async function loadTop() {
    const current = topSeq();
    topList.setAttribute('aria-busy', 'true');
    try {
      const data = await request('/api/admin/referral/top?order=' + topOrder);
      if (!current()) return;
      const items = data.items || [];
      topList.replaceChildren(...items.map((u, i) => {
        const name = u.name || u.username || u.id;
        const row = h('button', {type: 'button', class: 'urow'},
          h('span', {class: 'ref-rank', text: String(i + 1)}), avatar(name),
          h('span', {class: 'urow-main'}, h('b', {text: name}), h('span', {text: (u.username ? '@' + u.username + ' · ' : '') + u.id})),
          h('span', {class: 'ref-metrics'}, metric('Приглашено', u.invited, topOrder === 'invited'), metric('Оплатили', u.paid, topOrder === 'paid'),
            metric('Заработано', u.earned + ' ₽', topOrder === 'earned')));
        row.onclick = () => openUser(u.id, row).catch(() => uiAlert(t('Не удалось открыть карточку.')));
        return row;
      }));
      if (!items.length) topList.append(muted(t('Пока никто никого не пригласил.')));
    } catch (_) {
      if (current()) topList.replaceChildren(muted(t('Не удалось загрузить топ.')));
    } finally {
      if (current()) topList.setAttribute('aria-busy', 'false');
    }
  }
  for (const [value, label] of [['invited', 'Приглашено'], ['paid', 'Оплатили'], ['earned', 'Заработано']]) {
    const b = h('button', {type: 'button', role: 'radio', 'aria-checked': String(value === topOrder), text: t(label)});
    b.onclick = () => {
      topOrder = value;
      for (const x of topSort.children) x.setAttribute('aria-checked', String(x === b));
      loadTop();
    };
    topSort.append(b);
  }
  section({id: 'referral', group: 'marketing', title: 'Рефералы', icon: 'users', cards: [columns([referralCard], [topCard])],
    load: () => Promise.all([loadReferral().catch(() => { refStatus.textContent = t('Не удалось загрузить настройки.'); }), loadTop()])});
}

{
  // Уведомления о сроке подписки.
  const reminderCard = card();
  const trialPart = h('div', {}, text('h3', t('Пробный период'))), subPart = h('div', {}, text('h3', t('Подписка')));
  const bool = (label, parent) => {
    const box = checkbox(label);
    parent.append(box.wrap);
    return box.input;
  };
  const reminderTrial = bool(t('Уведомления о пробной подписке'), trialPart), reminderSub = bool(t('Уведомления о подписке'), subPart);
  const reminderTrialDays = h('input', {type: 'number', min: '0', inputMode: 'numeric'});
  trialPart.append(field(t('Напомнить о пробном периоде за дней'), reminderTrialDays));
  const reminderDays = {};
  const dayChecks = h('div', {class: 'checks'});
  subPart.append(dayChecks);
  for (const n of [7, 3, 1]) reminderDays[n] = bool(t('Напомнить за ') + n + t(' дн.'), dayChecks);
  const reminderSave = button(t('Сохранить'), null, 'btn');
  const reminderStatus = statusLine();
  reminderCard.append(h('div', {class: 'subs'}, trialPart, subPart), reminderStatus, h('div', {class: 'actions'}, reminderSave));
  // Грейс: одно сообщение в момент старта.
  const graceOn = h('b', {text: '—'});
  const graceCard = group(t('Грейс'), t('Сообщение приходит один раз — когда кончается оплаченный срок и начинается грейс. Его текст — в «Текстах напоминаний», настройки грейса — в разделе «Грейс».'),
    h('p', {}, h('span', {text: t('Грейс') + ': '}), graceOn));
  const loadGraceState = async () => {
    const g = await request('/api/admin/grace');
    graceOn.textContent = g.enabled ? t('включён') : t('выключен');
  };
  // Редактируемые тексты напоминаний: те же, что в разделе «Тексты».
  const reminderTexts = h('div', {class: 'texts'});
  const textsCard = group(t('Тексты напоминаний'), t('Текст редактируется без форматирования Telegram. Переменные указаны в фигурных скобках.'), reminderTexts);
  const textsSeq = sequence();
  const reminderKeys = ['remind.trial', 'remind.sub', 'grace.started'];
  const fetchReminderText = key => request('/api/admin/texts?page=0&query=' + encodeURIComponent(key));
  // После правки перечитывается только свой текст: несохранённое в соседних остаётся.
  const reminderText = (key, data) => {
    const item = (data.items || []).find(x => x.key === key);
    if (!item) return muted(key + ': ' + t('текст не найден.'));
    // Текст уже сохранён: сбой перечитывания не выдаётся за ошибку правки, поле остаётся как есть.
    const box = renderTextItem(item, data.language, () => fetchReminderText(key).then(next => box.replaceWith(reminderText(key, next)), () => {}));
    return box;
  };
  const loadReminderTexts = async () => {
    const current = textsSeq();
    const found = await Promise.all(reminderKeys.map(fetchReminderText));
    if (!current()) return;
    reminderTexts.replaceChildren(...reminderKeys.map((key, i) => reminderText(key, found[i])));
  };
  const loadReminders = gatedLoad('loadReminders', async () => {
    const d = await request('/api/admin/reminders');
    reminderTrial.checked = d.trial_enabled;
    reminderSub.checked = d.enabled;
    reminderTrialDays.value = d.trial_days_before;
    for (const n of [7, 3, 1]) reminderDays[n].checked = (d.days_list || []).includes(n);
  });
  needsLoad('loadReminders', reminderSave);
  reminderSave.onclick = async () => {
    if (!filledNumbers(reminderTrialDays)) return;
    const payload = {
      trial_enabled: reminderTrial.checked,
      enabled: reminderSub.checked,
      trial_days_before: Number(reminderTrialDays.value),
      days_list: [7, 3, 1].filter(n => reminderDays[n].checked),
    };
    await saveThenReload({button: reminderSave, status: reminderStatus, save: () => request('/api/admin/reminders', payload), reload: loadReminders,
      fail: t('Не удалось сохранить уведомления.')});
  };
  const textsFailed = () => { reminderTexts.replaceChildren(muted(t('Не удалось загрузить тексты напоминаний.'))); };
  const remindersSection = section({id: 'reminders', group: 'marketing', title: 'Напоминания', icon: 'bell', cards: [columns([reminderCard, graceCard], [textsCard])],
    load: () => Promise.all([
      loadReminders().catch(() => { reminderStatus.textContent = t('Не удалось загрузить уведомления.'); }),
      loadGraceState().catch(() => {}),
      loadReminderTexts().catch(textsFailed),
    ])});
  on('bot-language-changed', () => { if (remindersSection.loaded) loadReminderTexts().catch(textsFailed); });
  on('grace-loaded', d => { graceOn.textContent = d.enabled ? t('включён') : t('выключен'); });
}
