'use strict';
// Части карточки пользователя по вкладкам: «Подписка», «Доступ», «Панель»,
// «Платежи». Карточку и вкладки строит s_users.js, части объявлены здесь
// через userCardPart(вкладка, порядок, render).

// ——— Подписка ———

// Сводка: срок, баланс, трафик, ссылка на подписку.
userCardPart('sub', 0, (id, area, data) => {
  const subscription = data.subscription_state === 'unavailable' ? t('панель недоступна')
    : data.subscription_state === 'missing' ? t('не найдена')
      : data.subscription_status + ' · ' + data.subscription_expires;
  const kv = h('dl', {class: 'kv'});
  const add = (label, value) => kv.append(h('dt', {text: label}), h('dd', {text: value}));
  add(t('ID'), data.user.id);
  add(t('Создан'), data.created_at || '—');
  add(t('Доступ к боту'), data.user.blocked ? t('заблокирован') : t('разрешён'));
  add(t('Подписка'), subscription);
  if (data.balance !== undefined) add(t('Баланс'), data.balance + ' ₽');
  if (data.ref_earned !== undefined) add(t('Заработано на рефералах'), data.ref_earned + ' ₽');
  area.append(kv);
  if (data.subscription_state === 'present' && data.traffic_used_bytes !== undefined) {
    const gib = value => (Number(value) / 1073741824).toFixed(2);
    const limit = BigInt(data.traffic_limit_bytes);
    const used = Number(data.traffic_used_bytes);
    const share = limit === 0n ? 0 : Math.min(100, used / Number(limit) * 100);
    area.append(h('div', {class: 'traffic'},
      h('div', {class: 'traffic-head'}, h('span', {text: t('Трафик текущего периода')}),
        h('b', {text: gib(data.traffic_used_bytes) + t(' ГБ из ') + (limit === 0n ? t('безлимита') : gib(limit) + ' ГБ')})),
      limit === 0n ? null : h('div', {class: 'meter'}, h('i', {style: {width: share.toFixed(1) + '%'}})),
      data.traffic_next_reset ? muted(t('следующий сброс: ') + data.traffic_next_reset) : null));
  }
  if (data.subscription_url) {
    try {
      const url = new URL(data.subscription_url);
      if (url.protocol === 'https:' || url.protocol === 'http:') {
        area.append(h('a', {class: 'btn sec', href: url.href, target: '_blank', rel: 'noopener noreferrer', text: t('Открыть подписку')}));
      }
    } catch (_) {}
  }
});

// Срок подписки: сокращение со сверкой текущего срока.
userCardPart('sub', 10, (id, area, data, detail) => {
  const edit = button(t('Сократить срок'), null, 'btn sec');
  const box = h('div');
  area.append(h('div', {class: 'sub'}, text('h3', t('Срок подписки')), h('div', {class: 'actions'}, edit), box));
  const url = '/api/admin/users/' + encodeURIComponent(id) + '/expiry';
  edit.onclick = async () => {
    edit.disabled = true;
    box.textContent = t('Загрузка…');
    try {
      const preview = await request(url);
      const current = new Date(preview.expiry);
      const input = h('input', {type: 'datetime-local'});
      const save = button(t('Подтвердить сокращение'), null, 'btn');
      const status = statusLine();
      box.replaceChildren(text('p', t('Текущий срок: ') + current.toLocaleString(document.documentElement.lang)), field(t('Новый срок по местному времени'), input), h('div', {class: 'actions'}, save), status);
      let pending;
      save.onclick = async () => {
        if (!pending) {
          const next = new Date(input.value);
          if (!Number.isFinite(next.getTime()) || next.getTime() <= Date.now() || next >= current) {
            status.textContent = t('Новый срок должен быть позже текущего времени и раньше окончания подписки.');
            return;
          }
          if (!await uiConfirm(t('Сократить срок подписки пользователя ') + id + t(' до ') + next.toLocaleString(document.documentElement.lang) + '?')) return;
          pending = {ref: preview.ref, expected: preview.expiry, expiry: next.toISOString(), confirm: true};
          input.disabled = true;
        }
        save.disabled = true;
        try {
          const result = await request(url, pending);
          if (result.local_synced && result.add_sub_synced) {
            box.replaceChildren(text('p', t('Срок обновлён до ') + new Date(pending.expiry).toLocaleString(document.documentElement.lang) + '.'));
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
    } catch (_) {
      box.textContent = t('Срок недоступен. Проверьте подключение панели и тип подписки.');
    } finally {
      edit.disabled = false;
    }
  };
});

// Лимиты трафика и устройств.
userCardPart('sub', 20, (id, area, data, detail) => {
  const traffic = button(t('Изменить лимит трафика'), null, 'btn sec');
  const devices = button(t('Изменить лимит устройств'), null, 'btn sec');
  area.append(h('div', {class: 'sub'}, text('h3', t('Лимиты')),
    muted(t('Лимит задаётся в байтах; 0 означает безлимит. Изменение недоступно при активном бонусе трафика.')),
    muted(t('Введите default для лимита панели, 0 для безлимита или положительное число устройств. При следующей выдаче или продлении условия тарифа могут заменить этот лимит.')),
    h('div', {class: 'actions'}, traffic, devices)));
  traffic.onclick = async () => {
    traffic.disabled = true;
    try {
      const preview = await request('/api/admin/users/' + encodeURIComponent(id) + '/traffic-limit');
      if (detail !== activeUserCard) return;
      const value = await uiPrompt(t('Текущий лимит: ') + preview.limit_bytes + t(' байт. Введите новый лимит в байтах (0 — безлимит):'), preview.limit_bytes);
      if (value === null) return;
      const next = value.trim();
      if (!/^\d+$/.test(next) || BigInt(next) > 1152921504606846976n) {
        uiAlert(t('Введите целое число от 0 до 1152921504606846976.'));
        return;
      }
      if (!await uiConfirm(t('Изменить лимит пользователя ') + id + t(' с ') + preview.limit_bytes + t(' на ') + next + t(' байт?'))) return;
      try {
        await request('/api/admin/users/' + encodeURIComponent(id) + '/traffic-limit', {ref: preview.ref, expected_bytes: preview.limit_bytes, limit_bytes: next, confirm: true});
        await refreshUserCard(id, detail);
        uiAlert(t('Лимит обновлён.'));
      } catch (e) {
        uiAlert(t('Изменение не подтверждено или данные устарели. Проверьте лимит перед повтором.'));
      }
    } catch (e) {
      uiAlert(t('Не удалось получить лимит: проверьте подписку, панель и активный бонус трафика.'));
    } finally {
      traffic.disabled = false;
    }
  };
  devices.onclick = async () => {
    devices.disabled = true;
    try {
      const d = await request('/api/admin/users/' + encodeURIComponent(id) + '/device-limit');
      if (detail !== activeUserCard) return;
      const input = await uiPrompt(t('Текущий лимит: ') + d.limit + t('. Новый лимит:'), d.limit);
      if (input === null) return;
      const next = input.trim();
      if (next !== 'default' && !/^(0|[1-9][0-9]{0,6})$/.test(next)) {
        uiAlert(t('Введите default или целое число от 0 до 1000000.'));
        return;
      }
      if (next !== 'default' && Number(next) > 1000000) {
        uiAlert(t('Максимум: 1000000.'));
        return;
      }
      if (!await uiConfirm(t('Изменить лимит устройств пользователя ') + id + t(' с ') + d.limit + t(' на ') + next + '?')) return;
      try {
        await request('/api/admin/users/' + encodeURIComponent(id) + '/device-limit', {ref: d.ref, expected: d.limit, limit: next, confirm: true});
        await refreshUserCard(id, detail);
        uiAlert(t('Лимит обновлён.'));
      } catch (e) {
        uiAlert(t('Изменение не подтверждено или данные устарели. Проверьте лимит перед повтором.'));
      }
    } catch (e) {
      uiAlert(t('Не удалось получить данные подписки или панели.'));
    } finally {
      devices.disabled = false;
    }
  };
});

// Внутренние и внешний сквады пользователя.
userCardPart('sub', 30, (id, area) => {
  const show = button(t('Настроить сквады'), null, 'btn sec');
  const box = h('div');
  area.append(h('div', {class: 'sub'}, text('h3', t('Сквады пользователя')), muted(t('При следующей выдаче или продлении условия тарифа могут заменить выбор.')), h('div', {class: 'actions'}, show), box));
  const url = '/api/admin/users/' + encodeURIComponent(id) + '/squads';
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
          await request('/api/admin/users/' + encodeURIComponent(id) + '/external-squad', {ref: data.ref, expected: currentExternal, squad: next, confirm: true});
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
userCardPart('sub', 90, (id, pane) => {
  const box = h('div', {class: 'sub'});
  const show = button(t('Выбрать подписку или пакет'), null, 'btn');
  const area = h('div', {'aria-live': 'polite'});
  box.append(text('h3', t('Выдача подписки')), show, area);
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
            t('Текущий срок: ') + (preview.current_expiry || t('нет')),
            t('Расчётный срок: ') + (preview.estimated_expiry || t('без срока')),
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
            const messages = [t('Выдача пользователю ') + id + t(' завершена. Срок: ') + (result.expire_at || t('см. карточку'))];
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
      const r = await request('/api/admin/users/' + encodeURIComponent(id) + '/access', {target, blocked});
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
        await request('/api/admin/users/' + encodeURIComponent(id) + '/cabinet', {enabled});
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
      const data = await request('/api/admin/users/' + encodeURIComponent(id) + '/plan-access');
      list.replaceChildren();
      if (!data.items.length) list.append(muted(t('Нет тарифов с доступом по списку.')));
      for (const p of data.items) {
        const toggle = button(p.enabled ? t('Отозвать') : t('Разрешить'), null, 'btn sec sm');
        toggle.onclick = async () => {
          toggle.disabled = true;
          try {
            await request('/api/admin/users/' + encodeURIComponent(id) + '/plan-access', {code: p.code, enabled: !p.enabled});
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
      const r = await request('/api/admin/users/' + encodeURIComponent(id) + '/delete', {delete_subscription: full, confirm: true});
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
      const preview = await request('/api/admin/users/' + encodeURIComponent(id) + '/unlink');
      if (detail !== activeUserCard) return;
      if (!await uiConfirm(t('Отвязать аккаунт панели «') + preview.username + t('» от пользователя ') + id + t('? Аккаунт и срок в панели сохранятся.'))) return;
      try {
        const r = await request('/api/admin/users/' + encodeURIComponent(id) + '/unlink', {ref: preview.ref, confirm: true});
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
      const preview = await request('/api/admin/users/' + encodeURIComponent(id) + '/link', {input: value});
      if (detail !== activeUserCard) return;
      if (!await uiConfirm(t('Привязать аккаунт панели «') + preview.username + t('» к пользователю ') + id + '?')) return;
      try {
        await request('/api/admin/users/' + encodeURIComponent(id) + '/link', {input: value, ref: preview.ref, confirm: true});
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
      const d = await request('/api/admin/users/' + encodeURIComponent(id) + '/torrent?page=' + current);
      list.replaceChildren();
      if (!d.items.length) list.append(muted(t('Нарушений нет.')));
      for (const r of d.items) list.append(text('p', r.created_at + ' · ' + r.ip + ' · ' + r.node + ' · ' + r.block_seconds + t(' сек.')));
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

// История платежей в карточке пользователя.
userCardPart('payments', 0, (id, area) => {
  const owner = activeUserCard;
  const list = h('div', {class: 'list'});
  const pages = pager(() => loadUserPayments(), {size: 10});
  area.append(text('h3', t('История платежей')), list, pages.el);
  const seq = sequence();
  async function loadUserPayments() {
    const current = seq();
    const requestedPage = pages.page;
    pages.busy();
    let data;
    try {
      data = await request('/api/admin/users/' + encodeURIComponent(id) + '/payments?page=' + requestedPage);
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
    for (const payment of data.items || []) list.append(paymentRow(payment, (payment.amount || '—') + ' · ' + payment.method, payment.created_at));
    if (!data.items.length) list.append(muted(t('Платежей нет.')));
    pages.show(requestedPage, data.total);
  }
  loadUserPayments();
});
