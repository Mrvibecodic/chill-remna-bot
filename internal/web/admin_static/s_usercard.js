'use strict';
// Части карточки пользователя по вкладкам: «Подписка», «Доступ», «Панель»,
// «Платежи». Карточку и вкладки строит s_users.js, части объявлены здесь
// через userCardPart(вкладка, порядок, render).

const userPath = (id, action) => '/api/admin/users/' + encodeURIComponent(id) + (action ? '/' + action : '');

// ——— Подписка ———

function autopayText(ap) {
  if (!ap.enabled) return t('выключен');
  const parts = [t('включён'), methodName(ap.method), ap.title, ap.amount && ap.months ? ap.amount + t(' за ') + ap.months + t(' мес.') : ap.amount];
  if (ap.fails) parts.push(t('неудачных попыток: ') + ap.fails);
  return parts.filter(Boolean).join(' · ');
}

// Сводка: тариф, срок, грейс, автоплатёж, пригласивший, трафик.
userCardPart('sub', 0, (id, area, data) => {
  const user = data.user;
  const kv = h('dl', {class: 'kv'});
  const add = (label, value) => kv.append(h('dt', {text: label}), h('dd', {}, value));
  add(t('Тариф'), user.trial && user.subscription_expires ? t('Пробный период') : data.plan || '—');
  if (data.subscription_state === 'present') {
    add(t('Подписка'), panelStatus(data.subscription_status)[1]);
    add(user.grace_until ? t('Грейс до') : t('Действует до'), dateUntil(data.subscription_expires));
  } else add(t('Подписка'), data.subscription_state === 'missing' ? t('не найдена') : t('панель недоступна'));
  if (data.paid_until) add(t('Оплачено было до'), dateTime(data.paid_until));
  if (data.autopay) add(t('Автоплатёж'), autopayText(data.autopay));
  add(t('Баланс'), rub(data.balance));
  if (data.referrer) add(t('Кто пригласил'), personLink(data.referrer));
  if (data.invite_code) add(t('Пришёл по приглашению'), data.invite_code + (data.invite_at ? ' · ' + dateTime(data.invite_at) : ''));
  if (data.referrals) add(t('Пригласил сам'), String(data.referrals));
  if (data.ref_earned !== undefined) add(t('Заработано на рефералах'), rub(data.ref_earned));
  add(t('Доступ к боту'), user.blocked ? t('заблокирован') : t('разрешён'));
  if (data.block_reason) add(t('Причина из списка блокировок'), data.block_reason);
  add(t('В боте с'), dateTime(data.created_at));
  if (data.terms_accepted_at) add(t('Условия приняты'), dateTime(data.terms_accepted_at));
  if (data.trial_used_at) add(t('Пробный период взят'), dateTime(data.trial_used_at));
  if (data.reminders_sent?.length) add(t('Напоминания по этому сроку'), t('за ') + data.reminders_sent.join(', ') + t(' дн. до конца'));
  if (data.promos?.length) {
    const src = {bot: t('бот'), miniapp: t('мини-апп'), web: t('веб-кабинет')};
    add(t('Промокоды'), h('span', {class: 'promo-list'}, ...data.promos.map(p => h('span', {text: p.code + ' · ' + dateOnly(p.created_at) + (src[p.source] ? ' · ' + src[p.source] : '')}))));
  }
  area.append(kv);
  if (data.autopay?.last_error) area.append(h('p', {class: 'notice', text: t('Последний автоплатёж не прошёл: ') + data.autopay.last_error}));
  if (data.subscription_state === 'present' && data.traffic_used_bytes !== undefined) {
    const limit = Number(data.traffic_limit_bytes);
    const share = limit === 0 ? 0 : Math.min(100, Number(data.traffic_used_bytes) / limit * 100);
    area.append(h('div', {class: 'traffic'},
      h('div', {class: 'traffic-head'}, h('span', {text: t('Трафик текущего периода')}),
        h('b', {text: gigabytes(data.traffic_used_bytes) + t(' из ') + (limit === 0 ? t('безлимита') : gigabytes(limit))})),
      limit === 0 ? null : h('div', {class: 'meter'}, h('i', {style: {width: share.toFixed(1) + '%'}})),
      data.traffic_next_reset ? muted(t('следующий сброс: ') + dateOnly(data.traffic_next_reset)) : null));
  }
  const actions = h('div', {class: 'actions'});
  if (data.subscription_url) {
    try {
      const url = new URL(data.subscription_url);
      if (url.protocol === 'https:' || url.protocol === 'http:') {
        actions.append(h('a', {class: 'btn sec', href: url.href, target: '_blank', rel: 'noopener noreferrer', text: t('Открыть подписку')}));
      }
    } catch (_) {}
  }
  area.append(actions);
  // У аккаунта кабинета без Telegram номер отрицательный: писать некуда.
  if (!String(id).startsWith('-')) userMessage(id, area, actions);
});

// Личное сообщение от бота: форма раскрывается под сводкой, текст остаётся,
// если отправить не вышло.
function userMessage(id, area, actions) {
  const write = button(t('Написать'), null, 'btn sec');
  const message = h('textarea', {rows: 4});
  const send = button(t('Отправить'), null, 'btn');
  const status = statusLine();
  const form = h('div', {class: 'form', hidden: true},
    field(t('Сообщение от бота'), message, t('Можно разметку Telegram и переменные {name}, {username}, {id}, {balance}, {expire}.')), status, h('div', {class: 'actions'}, send));
  actions.append(write);
  area.append(form);
  write.onclick = () => {
    form.hidden = !form.hidden;
    if (!form.hidden) message.focus();
  };
  send.onclick = async () => {
    send.disabled = true;
    status.textContent = '';
    try {
      const result = await request(userPath(id, 'message'), {text: message.value, confirm: true});
      message.value = '';
      form.hidden = true;
      toast(result.plain ? t('Отправлено без разметки: Telegram её не принял.') : t('Сообщение отправлено.'));
    } catch (e) {
      status.textContent = refusalText(e) || (e.data?.unreachable ? t('Пользователь заблокировал бота или ещё не писал ему.')
        : t('Отправка не подтверждена. Проверьте чат перед повтором.'));
    } finally {
      send.disabled = false;
    }
  };
}

// Срок подписки: добавить дни или сократить — со сверкой текущего срока.
userCardPart('sub', 10, (id, area, data, detail) => {
  if (data.subscription_state !== 'present' || data.traffic_plan || isEternal(data.subscription_expires)) return;
  const extend = button(t('Добавить дни'), null, 'btn sec');
  const shorten = button(t('Сократить срок'), null, 'btn sec');
  const box = h('div');
  area.append(h('div', {class: 'sub'}, text('h3', t('Срок подписки')), h('div', {class: 'actions'}, extend, shorten), box));
  const url = userPath(id, 'expiry');
  // Форма открывается по свежему сроку из панели.
  const openForm = build => async () => {
    extend.disabled = shorten.disabled = true;
    box.textContent = t('Загрузка…');
    try {
      build(await request(url));
    } catch (_) {
      box.textContent = t('Срок недоступен. Проверьте подключение панели и тип подписки.');
    } finally {
      extend.disabled = shorten.disabled = false;
    }
  };
  extend.onclick = openForm(preview => {
    const days = h('input', {type: 'number', min: '1', max: '3650', step: '1', value: '30', inputMode: 'numeric'});
    const save = button(t('Добавить'), null, 'btn');
    const status = statusLine();
    box.replaceChildren(text('p', t('Текущий срок: ') + dateTime(preview.expiry)),
      h('div', {class: 'field-row'}, field(t('Сколько дней добавить'), days, t('Без оплаты: тариф и лимиты не меняются. Истёкшей подписке и грейсу дни считаются от сегодня.')), save), status);
    save.onclick = async () => {
      if (!filledNumbers(days)) return;
      if (!await uiConfirm(t('Добавить дней: ') + days.value + t('. Пользователь: ') + personName(data.user) + '?', {ok: t('Добавить')})) return;
      save.disabled = days.disabled = true;
      try {
        const result = await request(userPath(id, 'extend'), {ref: preview.ref, expected: preview.expiry, days: Number(days.value), confirm: true});
        toast(t('Срок продлён до ') + dateTime(result.expiry));
        await refreshUserCard(id, detail).catch(() => {});
      } catch (_) {
        // Срок перечитывается перед повтором: дни не добавятся дважды.
        status.textContent = t('Продление не подтверждено. Нажмите «Добавить дни» ещё раз и сверьте текущий срок.');
      }
    };
  });
  shorten.onclick = openForm(preview => {
    const current = new Date(preview.expiry);
    const input = h('input', {type: 'datetime-local'});
    const save = button(t('Подтвердить сокращение'), null, 'btn');
    const status = statusLine();
    box.replaceChildren(text('p', t('Текущий срок: ') + dateTime(preview.expiry)), field(t('Новый срок по местному времени'), input), h('div', {class: 'actions'}, save), status);
    let change;
    save.onclick = async () => {
      if (!change) {
        const next = new Date(input.value);
        if (!Number.isFinite(next.getTime()) || next.getTime() <= Date.now() || next >= current) {
          status.textContent = t('Новый срок должен быть позже текущего времени и раньше окончания подписки.');
          return;
        }
        if (!await uiConfirm(t('Сократить срок подписки пользователя ') + personName(data.user) + t(' до ') + dateTime(next) + '?')) return;
        change = {ref: preview.ref, expected: preview.expiry, expiry: next.toISOString(), confirm: true};
        input.disabled = true;
      }
      save.disabled = true;
      try {
        const result = await request(url, change);
        if (result.local_synced && result.add_sub_synced) {
          toast(t('Срок обновлён до ') + dateTime(change.expiry));
          await refreshUserCard(id, detail).catch(() => {});
          return;
        }
        const remaining = [];
        if (!result.local_synced) remaining.push(t('данные бота'));
        if (!result.add_sub_synced) remaining.push(t('дополнительная подписка'));
        status.textContent = t('Основной срок обновлён. Не удалось синхронизировать: ') + remaining.join(', ') + '.';
      } catch (_) {
        status.textContent = t('Изменение не подтверждено. Повторите с той же датой или заново загрузите текущий срок.');
      }
      save.textContent = t('Повторить с той же датой');
      save.disabled = false;
    };
  });
});

// Лимиты трафика (в гигабайтах) и устройств, сброс израсходованного трафика.
userCardPart('sub', 20, (id, area, data, detail) => {
  if (data.subscription_state !== 'present') return;
  const edit = button(t('Изменить лимиты'), null, 'btn sec');
  const reset = button(t('Сбросить трафик'), null, 'btn sec');
  const box = h('div');
  area.append(h('div', {class: 'sub'}, text('h3', t('Лимиты')), h('div', {class: 'actions'}, edit, reset), box));
  reset.onclick = async () => {
    if (!await uiConfirm(t('Обнулить израсходованный трафик? Пользователь: ') + personName(data.user) + '.' +
      (data.traffic_bonus ? t(' Разовый подарочный трафик после сброса снимется.') : ''), {ok: t('Сбросить')})) return;
    reset.disabled = true;
    try {
      await request(userPath(id, 'traffic-reset'), {confirm: true});
      toast(t('Трафик сброшен.'));
      await refreshUserCard(id, detail).catch(() => {});
    } catch (_) {
      uiAlert(t('Панель не подтвердила сброс. Проверьте трафик в карточке перед повтором.'));
    } finally {
      reset.disabled = false;
    }
  };
  edit.onclick = async () => {
    edit.disabled = true;
    box.textContent = t('Загрузка…');
    const [traffic, devices] = await Promise.allSettled([request(userPath(id, 'traffic-limit')), request(userPath(id, 'device-limit'))]);
    edit.disabled = false;
    if (traffic.status === 'rejected' && devices.status === 'rejected') {
      box.textContent = t('Не удалось получить лимиты: проверьте подписку и панель.');
      return;
    }
    const gb = h('input', {type: 'number', min: '0', max: '1073741824', step: 'any', inputMode: 'decimal'});
    const limitGB = traffic.value ? String(Number((Number(traffic.value.limit_bytes) / GIB).toFixed(3))) : '';
    gb.value = limitGB;
    gb.disabled = !traffic.value;
    const mode = h('select', {}, option('default', t('Как в настройках панели')), option('0', t('Без ограничения')), option('own', t('Своё число')));
    const count = h('input', {type: 'number', min: '1', max: '1000000', step: '1', inputMode: 'numeric'});
    const countField = field(t('Сколько устройств'), count);
    const own = devices.value && devices.value.limit !== 'default' && devices.value.limit !== '0';
    mode.value = own ? 'own' : devices.value?.limit || 'default';
    count.value = own ? devices.value.limit : '3';
    mode.disabled = !devices.value;
    const syncMode = () => { countField.hidden = count.disabled = mode.disabled || mode.value !== 'own'; };
    mode.onchange = syncMode;
    syncMode();
    const save = button(t('Сохранить лимиты'), null, 'btn');
    const status = statusLine();
    box.replaceChildren(fields(
      field(t('Трафик, ГБ (0 — безлимит)'), gb, traffic.value ? null : t('Сейчас не меняется: действует разовый подарочный трафик или панель не ответила.')),
      field(t('Устройства'), mode), countField),
    muted(t('При следующей выдаче или продлении условия тарифа могут заменить лимиты.')), status, h('div', {class: 'actions'}, save));
    save.onclick = async () => {
      if (!filledNumbers(gb, count)) return;
      const changes = [];
      if (traffic.value && gb.value !== limitGB) {
        changes.push([t('трафик'), 'traffic-limit', {ref: traffic.value.ref, expected_bytes: traffic.value.limit_bytes, limit_bytes: String(Math.round(Number(gb.value) * GIB)), confirm: true}]);
      }
      const nextDevices = mode.value === 'own' ? String(Number(count.value)) : mode.value;
      if (devices.value && nextDevices !== devices.value.limit) {
        changes.push([t('устройства'), 'device-limit', {ref: devices.value.ref, expected: devices.value.limit, limit: nextDevices, confirm: true}]);
      }
      if (!changes.length) {
        status.textContent = t('Изменений нет.');
        return;
      }
      save.disabled = true;
      const failed = [];
      for (const [label, action, body] of changes) {
        try {
          await request(userPath(id, action), body);
        } catch (_) {
          failed.push(label);
        }
      }
      if (failed.length) {
        status.textContent = t('Не подтверждено: ') + failed.join(', ') + t('. Нажмите «Изменить лимиты» ещё раз и сверьте значения.');
        return;
      }
      toast(t('Лимиты обновлены.'));
      await refreshUserCard(id, detail).catch(() => {});
    };
  };
});

// Подключённые устройства и их отключение.
userCardPart('sub', 25, (id, area, data) => {
  if (data.subscription_state !== 'present') return;
  const show = button(t('Показать устройства'), null, 'btn sec');
  const reset = button(t('Отключить все'), null, 'btn sec danger-text');
  reset.hidden = true;
  const list = h('div', {class: 'list', 'aria-live': 'polite'});
  area.append(h('div', {class: 'sub'}, text('h3', t('Устройства')), h('div', {class: 'actions'}, show, reset), list));
  async function loadDevices() {
    show.disabled = true;
    list.textContent = t('Загрузка…');
    try {
      const d = await request(userPath(id, 'devices'));
      list.replaceChildren(muted(t('Подключено: ') + d.used + (d.limit ? t(' из ') + d.limit : '')));
      for (const item of d.items) {
        const main = [item.model, item.app].filter(Boolean).join(' · ') || item.platform || t('Устройство');
        const note = [item.platform, item.hwid, item.last_seen ? t('был ') + dateTime(item.last_seen) : ''].filter(v => v && v !== main).join(' · ');
        list.append(h('div', {class: 'row'}, h('div', {class: 'row-main'}, h('b', {text: main}), h('span', {class: 'muted', text: note}))));
      }
      reset.hidden = !d.used;
      show.textContent = t('Обновить список');
    } catch (_) {
      list.textContent = t('Не удалось получить устройства: проверьте панель.');
    } finally {
      show.disabled = false;
    }
  }
  show.onclick = loadDevices;
  reset.onclick = async () => {
    if (!await uiConfirm(t('Отключить все устройства? Ключи сменятся: пользователю нужно обновить подписку в приложении, иначе VPN не подключится.'), {ok: t('Отключить'), danger: true})) return;
    reset.disabled = true;
    try {
      await request(userPath(id, 'devices/reset'), {confirm: true});
      toast(t('Устройства отключены.'));
      await loadDevices();
    } catch (_) {
      uiAlert(t('Панель не подтвердила отключение. Обновите список перед повтором.'));
    } finally {
      reset.disabled = false;
    }
  };
});

// Внутренние и внешний сквады пользователя.
userCardPart('sub', 30, (id, area) => {
  const show = button(t('Настроить сквады'), null, 'btn sec');
  const box = h('div');
  area.append(h('div', {class: 'sub'}, text('h3', t('Сквады пользователя')), muted(t('При следующей выдаче или продлении условия тарифа могут заменить выбор.')), h('div', {class: 'actions'}, show), box));
  const url = userPath(id, 'squads');
  show.onclick = async () => {
    show.disabled = true;
    box.textContent = t('Загрузка…');
    try {
      const data = await request(url);
      box.replaceChildren();
      const internal = h('div', {}, text('h4', t('Внутренние сквады')));
      box.append(internal);
      const available = data.available || {};
      const checks = squadChecks(internal, available, data.selected);
      const gone = data.selected.filter(key => !Object.hasOwn(available, key));
      if (gone.length) internal.append(muted(t('Нет в списке панели: ') + gone.join(', ')));
      const save = button(t('Сохранить внутренние сквады'), null, 'btn');
      const status = statusLine();
      internal.append(h('div', {class: 'actions'}, save), status);
      let current = data.selected;
      save.onclick = async () => {
        const selected = checkedIds(checks);
        const removesUnavailable = current.some(key => gone.includes(key));
        if (!await uiConfirm(t('Сохранить внутренние сквады пользователя ') + id + '?' + (removesUnavailable ? t(' Недоступные сквады будут сняты.') : ''))) return;
        save.disabled = true;
        try {
          await request(url, {ref: data.ref, expected: current, selected, confirm: true});
          current = selected;
          status.textContent = t('Внутренние сквады обновлены.');
        } catch (_) {
          status.textContent = t('Панель не подтвердила изменение. Заново загрузите сквады.');
        } finally {
          save.disabled = false;
        }
      };
      const external = h('div', {}, text('h4', t('Внешний сквад')));
      box.append(external);
      if (!data.external_known) {
        external.append(muted(t('Панель не вернула сведения о внешнем скваде.')));
        return;
      }
      const select = h('select');
      const choices = new Map([['', t('Без внешнего сквада')], ...Object.entries(data.external_available || {})]);
      if (!choices.has(data.external)) choices.set(data.external, data.external + t(' · отсутствует в списке панели'));
      for (const [key, name] of choices) select.append(option(key, name));
      select.value = data.external;
      const saveExternal = button(t('Сохранить внешний сквад'), null, 'btn');
      const externalStatus = statusLine();
      external.append(field(t('Внешний сквад пользователя'), select), h('div', {class: 'actions'}, saveExternal), externalStatus);
      let currentExternal = data.external;
      saveExternal.onclick = async () => {
        const next = select.value;
        if (next === currentExternal || !await uiConfirm(t('Выбран внешний сквад «') + choices.get(next) + t('». Сохранить?'))) return;
        saveExternal.disabled = select.disabled = true;
        try {
          await request(userPath(id, 'external-squad'), {ref: data.ref, expected: currentExternal, squad: next, confirm: true});
          currentExternal = next;
          externalStatus.textContent = t('Внешний сквад обновлён.');
        } catch (_) {
          externalStatus.textContent = t('Панель не подтвердила изменение. Заново загрузите сквады.');
        } finally {
          saveExternal.disabled = select.disabled = false;
        }
      };
    } catch (_) {
      box.textContent = t('Не удалось получить сквады пользователя или панели.');
    } finally {
      show.disabled = false;
    }
  };
});

// Выдача подписки или пакета: предпросмотр условий, подтверждение, выдача.
userCardPart('sub', 5, (id, pane) => {
  const box = h('div', {class: 'sub'});
  const show = button(t('Выбрать подписку или пакет'), null, 'btn');
  const area = h('div', {'aria-live': 'polite'});
  box.append(text('h3', t('Выдать или продлить')), show, area);
  pane.append(box);
  const owner = activeUserCard;
  const base = '/api/admin/users/' + encodeURIComponent(id);
  show.onclick = async () => {
    show.disabled = true;
    area.textContent = t('Загрузка…');
    try {
      const options = await request(base + '/grant-options');
      if (options.refusal) {
        area.textContent = options.refusal;
        return;
      }
      const choices = [
        ...options.plans.map(plan => ({...plan, label: plan.title})),
        ...options.packs.map(pack => ({code: pack.plan, pack: pack.id, label: t('Пакет ') + pack.gb + ' ГБ'})),
      ];
      if (!choices.length) {
        area.textContent = t('Нет доступных тарифов или пакетов.');
        return;
      }
      const plan = h('select');
      for (const [index, choice] of choices.entries()) plan.append(option(String(index), choice.label));
      const term = h('select');
      const days = h('input', {type: 'number', min: '1', max: String(options.max_days), value: '1', required: true});
      const planLabel = field(t('Тариф или пакет'), plan);
      const termLabel = field(t('Срок'), term);
      const daysLabel = field(t('Количество дней'), days);
      const previewButton = h('button', {class: 'btn', type: 'submit', text: t('Проверить условия')});
      const status = statusLine();
      const form = h('form', {class: 'form'}, planLabel, termLabel, daysLabel, previewButton, status);
      area.replaceChildren(form);
      function updateDays() {
        const enabled = !term.disabled && term.value === 'days';
        daysLabel.hidden = days.disabled = !enabled;
      }
      function updateTerms() {
        const choice = choices[Number(plan.value)];
        term.replaceChildren();
        termLabel.hidden = term.disabled = !!(choice.traffic || choice.pack);
        if (!term.disabled) {
          for (const months of choice.months || []) term.append(option(String(months), months + t(' мес.')));
          term.append(option('days', t('Свой срок в днях')));
        }
        updateDays();
      }
      plan.onchange = updateTerms;
      term.onchange = updateDays;
      updateTerms();
      form.onsubmit = async event => {
        event.preventDefault();
        const choice = choices[Number(plan.value)];
        const termValue = term.disabled ? '' : term.value;
        const payload = {
          code: choice.code,
          pack: choice.pack || '',
          months: termValue === 'days' || !termValue ? 0 : Number(termValue),
          days: termValue === 'days' ? days.valueAsNumber : 0,
        };
        const previouslyDisabled = [plan, term, days].map(control => control.disabled);
        previewButton.disabled = plan.disabled = term.disabled = days.disabled = true;
        status.textContent = t('Проверяем условия…');
        try {
          const preview = await request(base + '/grant/preview', payload);
          if (owner !== activeUserCard) return;
          const snapshot = preview.snapshot || {};
          const summary = [
            t('Тариф или пакет: ') + choice.label,
            t('Текущий срок: ') + (preview.current_expiry ? dateUntil(preview.current_expiry) : t('нет')),
            t('Расчётный срок: ') + (preview.estimated_expiry ? dateUntil(preview.estimated_expiry) : t('без срока')),
            t('Трафик: ') + (snapshot.pack_gb || snapshot.traffic_gb || t('безлимит')) + (snapshot.pack_gb || snapshot.traffic_gb ? ' ГБ' : ''),
            t('Лимит устройств: ') + (snapshot.device_limit || t('настройка панели')),
            ...(preview.warnings || []),
          ];
          if (!await uiConfirm(t('Выдать подписку или пакет пользователю ') + id + '?\n' + summary.join('\n'), {ok: t('Выдать')})) {
            status.textContent = t('Выдача отменена.');
            return;
          }
          try {
            const result = await request(base + '/grant/commit', {nonce: preview.nonce});
            const messages = [t('Выдача пользователю ') + id + t(' завершена. Срок: ') + (result.expire_at ? dateUntil(result.expire_at) : t('см. карточку'))];
            if (result.list_state === 5) messages.push(t('Не удалось добавить пользователя в список тарифа.'));
            if (result.list_state === 4) messages.push(t('Пользователь добавлен в список тарифа.'));
            if (result.list_state === 3) messages.push(t('Нет адреса для внесения в список тарифа.'));
            if (result.client_state === 0) messages.push(t('Уведомление отправлено в Telegram.'));
            if (result.client_state === 1) messages.push(t('Не удалось уведомить пользователя.'));
            if (result.client_state === 2) messages.push(t('Аккаунт не связан с Telegram.'));
            if (result.autopay_moved) messages.push(t('Автоплатёж переведён на выданный тариф.'));
            messages.push(...(result.warnings || []));
            uiAlert(messages.join('\n'));
            await refreshUserCard(id, owner).catch(() => {});
          } catch (_) {
            status.textContent = t('Результат выдачи не подтверждён. Проверьте подписку перед повтором.');
          }
        } catch (_) {
          status.textContent = t('Не удалось проверить условия. Обновите список тарифов и состояние панели.');
        } finally {
          [plan, term, days].forEach((control, index) => { control.disabled = previouslyDisabled[index]; });
          previewButton.disabled = false;
        }
      };
    } catch (_) {
      area.textContent = t('Не удалось загрузить доступные тарифы.');
    } finally {
      show.disabled = false;
    }
  };
});

// ——— Доступ ———

// Блокировка и белый список, ручные платежи.
userCardPart('access', 0, (id, area, data, detail) => {
  const block = h('div', {class: 'sub'}, text('h3', t('Блокировка')));
  const choose = h('div', {class: 'seg', role: 'radiogroup', 'aria-label': t('Область блокировки')});
  let target = 'both';
  for (const [value, label] of [['bot', 'Бот'], ['sub', 'Подписка'], ['both', 'Бот и подписка']]) {
    const b = h('button', {type: 'button', role: 'radio', text: t(label), 'aria-checked': String(value === target)});
    b.onclick = () => {
      target = value;
      for (const x of choose.children) x.setAttribute('aria-checked', String(x === b));
    };
    choose.append(b);
  }
  const act = blocked => async () => {
    if (!await uiConfirm((blocked ? t('Заблокировать') : t('Разблокировать')) + t(' пользователя ') + id + '?', {ok: blocked ? t('Заблокировать') : t('Разблокировать'), danger: blocked})) return;
    blockButton.disabled = unblockButton.disabled = true;
    try {
      const r = await request(userPath(id, 'access'), {target, blocked});
      if (r.result.addon_error) uiAlert(t('Доп-подписка в панели не изменена. Повторите операцию.'));
      else if (r.partial || (!r.result.bot_applied && !r.result.subscription_applied)) uiAlert(t('Операция выполнена частично или не выполнена. Проверьте состояние пользователя.'));
      else toast(t('Готово'));
    } catch (e) {
      uiAlert(t('Не удалось выполнить операцию. Проверьте состояние пользователя.'));
    } finally {
      blockButton.disabled = unblockButton.disabled = false;
    }
    reloadUsers();
    refreshUserCard(id, detail).catch(() => {});
  };
  const blockButton = button(t('Заблокировать'), act(true), 'btn sec danger-text');
  const unblockButton = button(t('Разблокировать'), act(false), 'btn sec');
  block.append(choose, h('div', {class: 'actions'}, blockButton, unblockButton));
  area.append(block);
  const flags = h('div', {class: 'sub'});
  for (const [flag, label, state] of [['whitelist', 'Белый список', data.whitelisted], ['p2p', 'Ручные платежи', data.p2p_approved]]) {
    const toggle = button(state ? t('Выключить') : t('Включить'), null, 'btn sec sm');
    toggle.onclick = async () => {
      toggle.disabled = true;
      try {
        const result = await request('/api/admin/users/' + encodeURIComponent(id) + '/' + flag, {enabled: !state});
        if (result.partial && detail === activeUserCard) uiAlert(t(whitelistPartialMessage));
        await refreshUserCard(id, detail);
      } catch (_) {
        if (detail === activeUserCard) uiAlert(t('Не удалось изменить настройку.'));
      } finally {
        toggle.disabled = false;
      }
    };
    flags.append(h('div', {class: 'row'}, h('span', {text: t(label) + ': ' + (state ? t('да') : t('нет'))}), toggle));
  }
  area.append(flags);
});

// Доступ к пользовательскому кабинету.
userCardPart('access', 10, (id, area, data, detail) => {
  const state = data.web_approved ? t('одобрен') : data.web_denied ? t('отклонён') : t('ожидает решения');
  const box = h('div', {class: 'row'}, h('span', {text: t('Доступ к пользовательскому кабинету: ') + state}));
  const actions = h('div', {class: 'actions'});
  for (const [enabled, label] of [[true, 'Одобрить'], [false, 'Отклонить']]) {
    const b = button(t(label), null, 'btn sec sm');
    b.onclick = async () => {
      if (!await uiConfirm(t(label) + t(' доступ к кабинету для пользователя ') + id + '?', {ok: t(label)})) return;
      b.disabled = true;
      try {
        await request(userPath(id, 'cabinet'), {enabled});
        await refreshUserCard(id, detail);
      } catch (e) {
        uiAlert(t('Не удалось изменить доступ к кабинету.'));
      } finally {
        b.disabled = false;
      }
    };
    actions.append(b);
  }
  box.append(actions);
  area.append(h('div', {class: 'sub'}, box));
});

// Допуски к тарифам по списку.
userCardPart('access', 20, (id, area) => {
  const show = button(t('Показать допуски'), null, 'btn sec');
  const list = h('div', {class: 'list'});
  area.append(h('div', {class: 'sub'}, text('h3', t('Допуски к тарифам')), h('div', {class: 'actions'}, show), list));
  async function loadUserPlanAccess() {
    show.disabled = true;
    list.textContent = t('Загрузка…');
    try {
      const data = await request(userPath(id, 'plan-access'));
      list.replaceChildren();
      if (!data.items.length) list.append(muted(t('Нет тарифов с доступом по списку.')));
      for (const p of data.items) {
        const toggle = button(p.enabled ? t('Отозвать') : t('Разрешить'), null, 'btn sec sm');
        toggle.onclick = async () => {
          toggle.disabled = true;
          try {
            await request(userPath(id, 'plan-access'), {code: p.code, enabled: !p.enabled});
            await loadUserPlanAccess();
          } catch (e) {
            uiAlert(t('Изменение не подтверждено. Проверьте допуск перед повтором.'));
            toggle.disabled = false;
          }
        };
        list.append(h('div', {class: 'row'}, h('span', {text: (p.name || p.code) + ' · ' + (p.enabled ? t('разрешён') : t('нет доступа'))}), toggle));
      }
    } catch (e) {
      list.textContent = t('Не удалось загрузить допуски.');
    } finally {
      show.disabled = false;
    }
  }
  show.onclick = loadUserPlanAccess;
});

// Удаление пользователя.
userCardPart('access', 100, (id, area, data, detail) => {
  const box = h('div', {class: 'sub danger-zone'}, text('h3', t('Удаление пользователя')));
  const mode = h('select', {'aria-label': t('Что удалить')}, option('bot', t('Только данные бота')), option('full', t('Данные бота и подписку')));
  const b = button(t('Удалить'), null, 'btn danger');
  b.onclick = async () => {
    const full = mode.value === 'full';
    if (!await uiConfirm(t('Удалить пользователя ') + id + (full ? t(' вместе с подпиской') : t(' только из бота')) +
      t('? История платежей и заявки пользователя также будут удалены.'), {ok: t('Удалить'), danger: true})) return;
    b.disabled = true;
    try {
      const r = await request(userPath(id, 'delete'), {delete_subscription: full, confirm: true});
      if (r.partial && !r.result.user_deleted) {
        uiAlert(t('Подписка в панели удалена не полностью, данные пользователя в боте не тронуты. Повторите удаление.'));
        return;
      }
      if (r.partial) uiAlert(t('Удаление выполнено частично. Проверьте состояние в боте и панели.'));
      closeUserCard(detail, true);
      await loadUsers();
    } catch (e) {
      uiAlert(t('Результат удаления неизвестен или операция не выполнена. Проверьте пользователя и панель перед повтором.'));
    } finally {
      b.disabled = false;
    }
  };
  box.append(h('div', {class: 'inline-form'}, mode, b));
  area.append(box);
});

// ——— Панель ———

// Привязка и отвязка аккаунта панели в карточке пользователя.
userCardPart('panel', 0, (id, area, data, detail) => {
  const unlink = button(t('Отвязать аккаунт панели'), null, 'btn sec');
  const input = h('input', {placeholder: t('Имя, ID или UUID аккаунта панели'), 'aria-label': t('Аккаунт панели для привязки'), maxLength: 256});
  const link = button(t('Найти аккаунт панели'), null, 'btn');
  area.append(h('div', {class: 'sub'}, text('h3', t('Аккаунт панели')), h('div', {class: 'actions'}, unlink), h('div', {class: 'inline-form'}, input, link)));
  unlink.onclick = async () => {
    unlink.disabled = true;
    try {
      const preview = await request(userPath(id, 'unlink'));
      if (detail !== activeUserCard) return;
      if (!await uiConfirm(t('Отвязать аккаунт панели «') + preview.username + t('» от пользователя ') + id + t('? Аккаунт и срок в панели сохранятся.'))) return;
      try {
        const r = await request(userPath(id, 'unlink'), {ref: preview.ref, confirm: true});
        await refreshUserCard(id, detail);
        uiAlert(r.partial ? t('Аккаунт отвязан в панели, но срок подписки в боте не очищен. Проверьте срок в карточке пользователя.') : t('Аккаунт отвязан.'));
      } catch (e) {
        uiAlert(t('Операция не подтверждена или аккаунт изменился. Проверьте состояние перед повтором.'));
      }
    } catch (e) {
      uiAlert(t('Нет доступного для отвязки аккаунта или панель недоступна.'));
    } finally {
      unlink.disabled = false;
    }
  };
  link.onclick = async () => {
    const value = input.value.trim();
    if (!value) return;
    link.disabled = true;
    try {
      const preview = await request(userPath(id, 'link'), {input: value});
      if (detail !== activeUserCard) return;
      if (!await uiConfirm(t('Привязать аккаунт панели «') + preview.username + t('» к пользователю ') + id + '?')) return;
      try {
        await request(userPath(id, 'link'), {input: value, ref: preview.ref, confirm: true});
        await refreshUserCard(id, detail);
        uiAlert(t('Аккаунт привязан.'));
      } catch (e) {
        uiAlert(t('Операция не подтверждена или аккаунт изменился. Проверьте состояние перед повтором.'));
      }
    } catch (e) {
      uiAlert(t('Аккаунт не найден, запрос неоднозначен или панель недоступна.'));
    } finally {
      link.disabled = false;
    }
  };
});

// Активность по данным панели: в сети, подключения, нода, трафик за всё
// время, устройства, обращения клиентов за подпиской, доп-подписка.
userCardPart('panel', -10, (id, area, data, detail) => {
  if (data.subscription_state === 'unavailable') return;
  const box = h('div', {class: 'sub'}, text('h3', t('Активность')), muted(t('Загрузка…')));
  area.append(box);
  userActivity(id).then(a => {
    if (detail !== activeUserCard) return;
    box.replaceChildren(text('h3', t('Активность')));
    if (!a.present) {
      box.append(muted(t('Учётки в панели нет.')));
      return;
    }
    const kv = h('dl', {class: 'kv'});
    const add = (label, value) => kv.append(h('dt', {text: label}), h('dd', {}, value));
    add(t('Последний раз в сети'), a.online_at ? dateTime(a.online_at) : t('не подключался'));
    if (a.first_connected_at) add(t('Первое подключение'), dateTime(a.first_connected_at));
    if (a.last_node) add(t('Последняя нода'), a.last_node + (a.last_node_country ? ' · ' + a.last_node_country : ''));
    if (a.lifetime_bytes !== undefined) add(t('Трафик за всё время'), gigabytes(a.lifetime_bytes));
    if (a.devices !== undefined) {
      add(t('Устройств подключено'), String(a.devices) + (a.device_limit_known ? t(' из ') + (a.device_limit === 0 ? t('без ограничения') : a.device_limit) : t(' (лимит — по настройке панели)')));
    }
    if (a.sub_opened_at) add(t('Подписка открывалась'), dateTime(a.sub_opened_at) + (a.sub_user_agent ? ' · ' + a.sub_user_agent : ''));
    box.append(kv);
    if (a.requests?.length) {
      box.append(text('h3', t('Последние обращения за подпиской')),
        h('div', {class: 'log'}, ...a.requests.map(r => h('div', {class: 'log-row'}, h('span', {class: 'mono', text: dateTime(r.at)}), h('span', {text: r.user_agent || '—'})))));
    }
    if (a.addsub) {
      const s = a.addsub;
      const addKV = h('dl', {class: 'kv'});
      const addLine = (label, value) => addKV.append(h('dt', {text: label}), h('dd', {}, value));
      addLine(t('Учётка'), s.username);
      addLine(t('Состояние'), panelStatus(s.status)[1]);
      if (s.expire_at) addLine(t('Действует до'), dateUntil(s.expire_at));
      addLine(t('Трафик'), gigabytes(s.traffic_used_bytes) + t(' из ') + (Number(s.traffic_limit_bytes) === 0 ? t('безлимита') : gigabytes(s.traffic_limit_bytes)));
      box.append(text('h3', t('Доп-подписка')), addKV);
      if (s.url) box.append(h('div', {class: 'actions'}, copyButton(t('Скопировать ссылку доп-подписки'), s.url)));
    }
  }, () => {
    if (detail === activeUserCard) box.replaceChildren(text('h3', t('Активность')), muted(t('Панель не ответила.')));
  });
});

// Кого пригласил пользователь: имена, когда пришли, платили ли.
userCardPart('access', 30, (id, area, data) => {
  if (!data.referrals) return;
  const owner = activeUserCard;
  const list = h('div', {class: 'list'});
  const pages = pager(() => load(), {size: 10});
  area.append(h('div', {class: 'sub'}, text('h3', t('Приглашённые: ') + data.referrals), list, pages.el));
  const seq = sequence();
  async function load() {
    const current = seq(), page = pages.page;
    pages.busy();
    try {
      const d = await request(userPath(id, 'referrals') + '?page=' + page);
      if (!current() || owner !== activeUserCard) return;
      list.replaceChildren(...d.items.map(r => h('div', {class: 'row'}, h('div', {class: 'row-main'}, personLink(r.user), h('span', {class: 'muted', text: t('в боте с ') + dateOnly(r.created_at)})),
        h('span', {class: 'pill ' + (r.paid ? 'good' : 'mut'), text: r.paid ? t('оплатил') : t('не платил')}))));
      pages.show(page, d.total);
    } catch (_) {
      if (!current() || owner !== activeUserCard) return;
      list.textContent = t('Не удалось загрузить приглашённых.');
      pages.fail(page);
    }
  }
  load();
});

// Что администраторы делали с этим пользователем.
userCardPart('access', 90, (id, area) => {
  const owner = activeUserCard;
  const show = button(t('Показать'), null, 'btn sec');
  const list = h('div', {class: 'log'});
  const pages = pager(() => load(), {size: 20});
  pages.el.hidden = true;
  area.append(h('div', {class: 'sub'}, text('h3', t('Действия администратора')), show, list, pages.el));
  async function load() {
    const page = pages.page;
    show.hidden = true;
    pages.busy();
    try {
      const d = await request('/api/admin/audit?user=' + encodeURIComponent(id) + '&page=' + page);
      if (owner !== activeUserCard) return;
      list.replaceChildren(...d.items.map(auditRow));
      if (!d.items.length) list.append(muted(t('Записей нет.')));
      pages.show(page, d.total);
      pages.el.hidden = false;
    } catch (_) {
      if (owner !== activeUserCard) return;
      list.textContent = t('Не удалось загрузить журнал.');
      pages.fail(page);
    }
  }
  show.onclick = load;
});

// Нарушения торрент-блокера в карточке пользователя.
userCardPart('panel', 50, (id, area) => {
  const show = button(t('Показать нарушения'), null, 'btn sec');
  const list = h('div', {class: 'list'});
  const pages = pager(() => loadUserTorrent(), {size: 10});
  pages.el.hidden = true;
  area.append(h('div', {class: 'sub'}, text('h3', t('Нарушения торрент-блокера')), show, list, pages.el));
  async function loadUserTorrent() {
    const current = pages.page;
    show.disabled = true;
    pages.busy();
    list.textContent = t('Загрузка…');
    try {
      const d = await request(userPath(id, 'torrent') + '?page=' + current);
      list.replaceChildren();
      if (!d.items.length) list.append(muted(t('Нарушений нет.')));
      for (const r of d.items) list.append(text('p', dateTime(r.created_at) + ' · ' + r.ip + ' · ' + r.node + ' · ' + r.block_seconds + t(' сек.')));
      pages.show(current, d.total);
      pages.el.hidden = false;
    } catch (e) {
      list.textContent = t('Не удалось загрузить нарушения.');
      pages.el.hidden = true;
    } finally {
      show.disabled = false;
    }
  }
  show.onclick = () => {
    pages.page = 0;
    loadUserTorrent();
  };
});

// ——— Платежи ———

// Баланс: изменение на сумму, со сверкой показанного значения.
userCardPart('payments', 0, (id, area, data, detail) => {
  const sum = h('input', {inputMode: 'decimal', placeholder: '+100'});
  const save = button(t('Изменить баланс'), null, 'btn');
  const status = statusLine();
  area.append(h('div', {class: 'sub'}, text('h3', t('Баланс: ') + rub(data.balance)),
    h('div', {class: 'field-row'}, field(t('На сколько изменить, ₽'), sum, t('Плюс — начислить, минус — списать. Сообщение пользователю не отправляется.')), save), status));
  save.onclick = async () => {
    const match = sum.value.trim().replace('−', '-').match(/^([+-]?)(\d{1,7})(?:[.,](\d{1,2}))?$/);
    const change = match ? (Number(match[2]) * 100 + Number((match[3] || '').padEnd(2, '0'))) * (match[1] === '-' ? -1 : 1) : 0;
    if (!change) {
      status.textContent = t('Введите сумму, например +100 или -50.');
      return;
    }
    const before = Number(data.balance_kopecks), after = before + change;
    if (after < 0) {
      status.textContent = t('На балансе меньше этой суммы.');
      return;
    }
    if (!await uiConfirm(t('Изменить баланс: ') + rub(before / 100) + ' → ' + rub(after / 100) + t('. Пользователь: ') + personName(data.user) + '?', {ok: t('Изменить')})) return;
    save.disabled = true;
    try {
      await request(userPath(id, 'balance'), {expected_kopecks: data.balance_kopecks, kopecks: String(after), confirm: true});
      toast(t('Баланс изменён.'));
      await refreshUserCard(id, detail).catch(() => {});
    } catch (e) {
      status.textContent = e.data?.changed ? t('Баланс успел измениться. Откройте карточку заново.') : t('Изменение не подтверждено. Откройте карточку заново и сверьте баланс.');
      save.disabled = false;
    }
  };
});

// История платежей в карточке пользователя.
userCardPart('payments', 10, (id, area) => {
  const owner = activeUserCard;
  const list = h('div', {class: 'list'});
  const pages = pager(() => loadUserPayments(), {size: 10});
  area.append(h('div', {class: 'sub'}, text('h3', t('История платежей')), list, pages.el));
  const seq = sequence();
  async function loadUserPayments() {
    const current = seq();
    const requestedPage = pages.page;
    pages.busy();
    let data;
    try {
      data = await request(userPath(id, 'payments') + '?page=' + requestedPage);
    } catch (_) {
      if (!current() || owner !== activeUserCard) return;
      list.textContent = t('Не удалось загрузить платежи.');
      pages.fail(requestedPage);
      return;
    }
    if (!current() || owner !== activeUserCard) return;
    list.replaceChildren();
    list.append(text('p', t('Оплачено: ') + (data.paid || '—') + (data.refunded ? t(' · Возвращено: ') + data.refunded : '') + (data.totals_truncated ? t(' · итоги по последним 5000 записям') : '')));
    if (data.has_balance) list.append(muted(t('Оплата с баланса не прибавляется повторно к сумме пополнений.')));
    for (const payment of data.items || []) list.append(paymentRow(payment, (payment.amount || '—') + ' · ' + methodName(payment.method), dateTime(payment.created_at)));
    if (!data.items.length) list.append(muted(t('Платежей нет.')));
    pages.show(requestedPage, data.total);
  }
  loadUserPayments();
});
