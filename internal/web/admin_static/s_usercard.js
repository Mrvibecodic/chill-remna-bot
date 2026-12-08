'use strict';
// Части карточки пользователя: срок, лимиты трафика и устройств, сквады, допуски к тарифам.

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
        const selected = checks.filter(([, input]) => input.checked).map(([key]) => key);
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
