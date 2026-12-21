'use strict';
// Маркетинг: промокоды, рассылка, реферальная программа, уведомления.

{
  // Промокоды.
  const PROMO_KINDS = [['balance', 'Рубли на баланс'], ['days', 'Дни подписки'], ['traffic', 'Разовый трафик, ГБ'], ['traffic_period', 'Трафик в каждом периоде, ГБ']];
  const promoCode = h('input', {placeholder: 'SALE', autocomplete: 'off', spellcheck: 'false'});
  const promoKind = h('select', {}, ...PROMO_KINDS.map(([value, label]) => option(value, t(label))));
  const promoValue = h('input', {type: 'number', min: '1', step: '1', inputMode: 'numeric', value: '100'});
  const promoUses = h('input', {type: 'number', min: '0', step: '1', inputMode: 'numeric', value: '0'});
  const promoDays = h('input', {type: 'number', min: '0', max: '36500', step: '1', inputMode: 'numeric', value: '0'});
  const promoCreate = button(t('Сохранить промокод'), null, 'btn');
  const promoStatus = statusLine();
  const promoItems = h('div', {class: 'list'});
  const promoCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Новый промокод'), null,
      field(t('Код'), promoCode, t('Без пробелов. Если такой код уже есть, обновятся его условия.')),
      fields(field(t('Что даёт'), promoKind), field(t('Сколько'), promoValue), field(t('Активаций (0 — без ограничения)'), promoUses), field(t('Действует дней (0 — бессрочно)'), promoDays)),
      promoStatus, h('div', {class: 'actions'}, promoCreate))),
    h('div', {class: 'col'}, card(promoItems)));
  let promoCodes = new Set();
  const promoReward = p => ({balance: rub(p.Value) + t(' на баланс'), days: '+' + p.Value + t(' дн. подписки'), traffic: '+' + p.Value + t(' ГБ разово'),
    traffic_period: '+' + p.Value + t(' ГБ в каждом периоде')}[p.Kind] || p.Kind + ' ' + p.Value);
  const promoState = p => (p.Disabled ? t('отключён') : p.ExpiresAt && new Date(p.ExpiresAt) <= new Date() ? t('срок истёк')
    : p.MaxUses < 0 || (p.MaxUses > 0 && p.Used >= p.MaxUses) ? t('использован') : '');
  async function loadPromos() {
    const data = await request('/api/admin/promos');
    promoCodes = new Set((data.items || []).map(p => p.Code));
    promoItems.replaceChildren();
    for (const p of data.items || []) {
      const ended = promoState(p);
      const label = h('div', {class: 'row-main'},
        h('b', {text: p.Code + ' · ' + promoReward(p)}),
        ended ? h('span', {class: 'pill mut', text: ended}) : null,
        h('span', {class: 'muted', text: t('активаций: ') + p.Used + (p.MaxUses > 0 ? t(' из ') + p.MaxUses : '') + ' · ' + (p.ExpiresAt ? t('до ') + dateTime(p.ExpiresAt) : t('бессрочно'))}));
      const toggle = button(p.Disabled ? t('Включить') : t('Отключить'), null, 'btn sec sm');
      // Ссылка /start работает только с латиницей, цифрами, «_» и «-».
      const link = data.bot_username && !ended && /^[A-Za-z0-9_-]{1,58}$/.test(p.Code) ? copyButton(t('Скопировать ссылку'), 'https://t.me/' + encodeURIComponent(data.bot_username) + '?start=promo_' + encodeURIComponent(p.Code)) : null;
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
        u => personName(u.user || {id: String(u.telegram_id)}) + ' (' + u.telegram_id + ') · ' + dateTime(u.created_at) + (src[u.source] ? ' · ' + src[u.source] : ''), t('Не удалось загрузить активации.')), 'btn sec sm');
      const del = button(t('Удалить'), async () => {
        if (!await uiConfirm(t('Удалить промокод ') + p.Code + t(' вместе с историей активаций?'), {ok: t('Удалить'), danger: true})) return;
        try {
          await request('/api/admin/promos/delete', {value: p.Code});
          await loadPromos();
        } catch (e) {
          uiAlert(t('Не удалось удалить промокод.'));
        }
      }, 'btn sec sm danger-text');
      promoItems.append(h('div', {class: 'row'}, label, h('div', {class: 'actions'}, link, toggle, uses, del)));
    }
    if (!(data.items || []).length) promoItems.append(muted(t('Промокодов нет.')));
  }
  promoCreate.onclick = async () => {
    const code = promoCode.value.trim().toUpperCase();
    if (!code || /\s/.test(code) || new TextEncoder().encode(code).length > 40) {
      promoStatus.textContent = t('Код — без пробелов, до 40 латинских букв и цифр или до 20 русских.');
      promoCode.focus();
      return;
    }
    if (!filledNumbers(promoValue, promoUses, promoDays)) return;
    if (promoCodes.has(code) && !await uiConfirm(t('Промокод ') + code + t(' уже есть. Обновить его условия?'), {ok: t('Обновить')})) return;
    await saveThenReload({button: promoCreate, status: promoStatus, reload: loadPromos,
      save: async () => {
        await request('/api/admin/promos', {value: [code, promoKind.value, promoValue.value, promoUses.value, promoDays.value].join(' ')});
        promoCode.value = '';
      }, fail: t('Не удалось сохранить промокод. Проверьте значения.')});
  };
  section({id: 'promos', group: 'marketing', title: 'Промокоды', icon: 'tag', cards: [promoCard],
    load: () => loadPromos().catch(() => { promoItems.textContent = t('Не удалось загрузить промокоды.'); })});
}

{
  // Рассылка.
  const TEXT_MAX = 4096, CAPTION_MAX = 1024, IMAGE_MAX = 5 * 1024 * 1024;
  const broadcastText = h('textarea', {rows: 8, placeholder: t('Текст сообщения. Переменные: {name}, {username}, {id}, {balance}, {expire}')});
  const broadcastCount = h('small', {class: 'muted'});
  const broadcastImage = h('input', {type: 'file', accept: 'image/png,image/jpeg,image/webp'});
  const broadcastPicture = h('img', {alt: t('Картинка рассылки'), class: 'logo-preview', hidden: true});
  const broadcastNoImage = button(t('Убрать картинку'), null, 'btn sec sm');
  const broadcastButton = h('input', {placeholder: t('Например: Открыть канал')});
  const broadcastURL = h('input', {placeholder: 'https:// · @channel'});
  const broadcastSegments = h('div', {class: 'checks'});
  const broadcastState = statusLine();
  // Ход рассылки: полоса и плитки под строкой состояния.
  const broadcastProgress = h('div', {class: 'bc-progress', hidden: true});
  const broadcastPreview = button(t('Предварительный просмотр'), null, 'btn');
  const broadcastTest = button(t('Отправить себе'), null, 'btn sec');
  const broadcastStop = button(t('Остановить'), null, 'btn sec');
  broadcastStop.disabled = true;
  broadcastNoImage.hidden = true;
  const textField = field(t('Текст рассылки'), broadcastText);
  textField.append(broadcastCount);
  const broadcastCard = card(textField,
    fields(field(t('Картинка (необязательно)'), broadcastImage, t('PNG, JPEG или WebP до 5 МБ. С картинкой текст — до 1024 знаков.')),
      field(t('Подпись кнопки (необязательно)'), broadcastButton), field(t('Адрес кнопки'), broadcastURL)),
    h('div', {class: 'actions'}, broadcastPicture, broadcastNoImage),
    h('div', {class: 'sub'}, text('h3', t('Получатели')),
      muted(t('Ничего не выбрано — сообщение получат все. Отмечено несколько — получат те, кто попал хотя бы в одну группу.')), broadcastSegments), broadcastState, broadcastProgress,
    h('div', {class: 'actions'}, broadcastPreview, broadcastTest, h('div', {class: 'sp'}), broadcastStop));
  imagePreview(broadcastImage, broadcastPicture, IMAGE_MAX);
  // Счётчик знаков: предел Telegram считается по тексту без разметки.
  const countText = () => {
    const limit = broadcastImage.files.length ? CAPTION_MAX : TEXT_MAX;
    const length = broadcastText.value.trim().replace(/<[^>]*>/g, '').length;
    broadcastCount.textContent = length + ' / ' + limit;
    broadcastCount.classList.toggle('bad-text', length > limit);
  };
  broadcastText.addEventListener('input', countText);
  broadcastImage.addEventListener('change', () => {
    broadcastNoImage.hidden = !broadcastImage.files.length;
    countText();
  });
  broadcastNoImage.onclick = () => {
    broadcastImage.value = '';
    broadcastImage.dispatchEvent(new Event('change'));
  };
  countText();
  // Рассылка уходит формой: текст, группы и кнопка — JSON, картинка — файлом.
  function broadcastForm() {
    const form = new FormData();
    const segments = Array.from(broadcastSegments.querySelectorAll('input:checked'), input => input.value);
    form.append('draft', JSON.stringify({text: broadcastText.value, segments, button_text: broadcastButton.value.trim(), button_url: broadcastURL.value.trim()}));
    if (broadcastImage.files.length) form.append('image', broadcastImage.files[0]);
    return form;
  }
  broadcastTest.onclick = async () => {
    broadcastTest.disabled = true;
    try {
      const result = await upload('/api/admin/broadcast/test', broadcastForm());
      uiAlert(result.plain ? t('Отправлено вам в Telegram, но без разметки: Telegram её не принял. Проверьте теги.') : t('Отправлено вам в Telegram — так сообщение увидят получатели.'));
    } catch (e) {
      uiAlert(refusalText(e) || t('Telegram не принял сообщение. Проверьте текст, картинку и адрес кнопки.'));
    } finally {
      broadcastTest.disabled = false;
    }
  };
  function segmentCheckbox(key, label) {
    const box = checkbox(label);
    box.input.value = key;
    broadcastSegments.append(box.wrap);
  }
  async function prepareBroadcastSegments() {
    broadcastSegments.replaceChildren();
    segmentCheckbox('trial', t('Пробная подписка'));
    segmentCheckbox('none', t('Без активной подписки'));
    segmentCheckbox('soon', t('Истекает за 3 дня'));
    segmentCheckbox('grace', t('В грейсе'));
    const data = await request('/api/admin/plans');
    for (const plan of data.items || []) segmentCheckbox('p:' + plan.Code, plan.Name || plan.Code);
  }
  async function broadcastStatus(options) {
    const data = await request('/api/admin/broadcast', undefined, options);
    broadcastStop.disabled = !data.running;
    broadcastProgress.hidden = true;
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
    const done = data.total ? Math.min(100, data.processed / data.total * 100) : 0;
    broadcastProgress.replaceChildren(
      h('div', {class: 'meter', role: 'progressbar', 'aria-valuemin': '0', 'aria-valuemax': String(data.total), 'aria-valuenow': String(data.processed)}, h('i', {style: {width: done.toFixed(1) + '%'}})),
      h('div', {class: 'tiles'}, tile(t('Обработано'), data.processed + t(' из ') + data.total, Math.round(done) + '%'), tile(t('Доставлено'), data.sent),
        tile(t('Ошибок'), data.failed), tile(t('Недоступно'), data.gone, t('заблокировали бота или удалили аккаунт'))));
    broadcastProgress.hidden = false;
  }
  broadcastPreview.onclick = async () => {
    broadcastPreview.disabled = true;
    const draft = broadcastText.value, form = broadcastForm();
    const extras = [broadcastImage.files.length ? t('Картинка: ') + broadcastImage.files[0].name : '',
      broadcastButton.value.trim() ? t('Кнопка: ') + broadcastButton.value.trim() + ' → ' + broadcastURL.value.trim() : ''].filter(Boolean);
    let preview;
    try {
      preview = await upload('/api/admin/broadcast/preview', form);
    } catch (e) {
      uiAlert(refusalText(e) || t('Не удалось подготовить рассылку. Проверьте выбранные группы и связь с панелью.'));
      broadcastPreview.disabled = false;
      return;
    }
    try {
      if (!await uiConfirm(t('Отправить рассылку?\nПолучатели: ') + preview.audience + t('\nВсего: ') + preview.count + '\n' + extras.map(line => line + '\n').join('') + '\n' + draft, {ok: t('Отправить')})) return;
      await request('/api/admin/broadcast/start', {nonce: preview.nonce});
      await broadcastStatus();
    } catch (_) {
      uiAlert(t('Не удалось запустить рассылку: возможно, уже идёт другая или просмотр устарел. Откройте просмотр заново.'));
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
    if (adminSession === 'open' && broadcastCard.getClientRects().length > 0) broadcastStatus({background: true}).catch(() => {});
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
        const row = h('button', {type: 'button', class: 'urow'},
          h('span', {class: 'ref-rank', text: String(i + 1)}), avatar(personName(u)),
          h('span', {class: 'urow-main'}, h('b', {text: personName(u)}), h('span', {text: personNote(u)})),
          h('span', {class: 'ref-metrics'}, metric('Приглашено', u.invited, topOrder === 'invited'), metric('Оплатили', u.paid, topOrder === 'paid'),
            metric('Заработано', rub(u.earned), topOrder === 'earned')));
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
