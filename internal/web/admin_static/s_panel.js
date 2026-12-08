'use strict';
// Подключение к панели, домен подписки, вебхуки и публичный адрес.

{
  const panelInfo = muted('');
  const panelFields = h('div', {class: 'form'});
  const panelCheck = button(t('Проверить соединение'), null, 'btn sec');
  const panelMessage = statusLine();
  const panelChangeStatus = statusLine(), subdomainStatus = statusLine();
  const subdomainInput = h('input');
  const subdomainSave = button(t('Сохранить домен подписки'), null, 'btn sec');
  const panelCard = columns([
    group(t('Состояние подключения'), null, panelInfo, panelMessage, h('div', {class: 'actions'}, panelCheck)),
    group(t('Домен подписки'), null, h('div', {class: 'inline-form'}, field(t('Домен ссылок подписки'), subdomainInput), subdomainSave), subdomainStatus),
  ], [group(t('Изменить подключение'), null, panelFields, panelChangeStatus)]);
  const loadPanel = gatedLoad('loadPanel', async () => {
    const d = await request('/api/admin/panel');
    panelInfo.textContent = t('Адрес: ') + (d.local ? t('локальная панель') : d.url || t('не задан')) + t(' · токен: ') + (d.token_set ? t('задан') : t('нет')) +
      t(' · ключ прокси: ') + (d.api_key_from_env ? t('из окружения') : d.api_key_set ? t('задан') : t('нет')) + t(' · cookie: ') + (d.cookie_set ? t('задана') : t('нет'));
    subdomainInput.value = d.subscription_domain || '';
    panelFields.replaceChildren();
    for (const [fieldKey, label, secret] of [['url', 'Новый адрес панели', false], ['token', 'Новый API-токен', true], ['api_key', 'Ключ прокси', true], ['cookie', 'Cookie прокси', true]]) {
      const input = h('input', {type: secret ? 'password' : 'text'});
      if (secret) {
        input.autocomplete = 'new-password';
        showSecret(input, d[fieldKey + '_set'], d[fieldKey + '_hint']);
      }
      const save = button(t('Сохранить'), null, 'btn sec');
      // Одно поле — кнопки рядом с ним; адрес с токеном — кнопка под парой полей.
      const group = h('div', {class: fieldKey === 'url' ? 'sub' : 'sub field-row'}, field(t(label), input));
      const tokenInput = h('input', {type: 'password', autocomplete: 'new-password'});
      if (fieldKey === 'url') group.append(field(t('API-токен новой панели (при смене сервера)'), tokenInput));
      const actions = h('div', {class: 'actions'}, save);
      group.append(actions);
      panelFields.append(group);
      if (fieldKey === 'api_key' && d.api_key_from_env) {
        save.disabled = true;
        group.insertBefore(muted(t('Новый ключ задаётся переменной окружения; сохранённый ключ можно очистить.')), actions);
      }
      async function send(force, expected) {
        const q = {field: fieldKey, value: input.value};
        if (fieldKey === 'url' && tokenInput.value) q.token = tokenInput.value;
        if (force) {
          q.force = true;
          q.expected = expected;
        }
        const r = await fetch('/api/admin/panel', {
          method: 'POST', credentials: 'same-origin', cache: 'no-store',
          headers: {'Content-Type': 'application/json', 'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF},
          body: JSON.stringify(q),
        });
        const res = r.status === 409 || r.status === 400 ? await r.json().catch(() => ({})) : {};
        if (res.changed) throw Error('changed');
        if (res.token_required) throw Error('token');
        if (r.status === 409 && res.verification_failed && !force) {
          if (await uiConfirm(t('Проверка связи не прошла. Сохранить значение без проверки?'))) return send(true, res.expected);
          return false;
        }
        if (!r.ok) throw Error('failed');
        return true;
      }
      save.onclick = async () => {
        if ((fieldKey === 'url' || fieldKey === 'token') && !input.value.trim()) {
          panelChangeStatus.textContent = t('Введите значение.');
          return;
        }
        save.disabled = true;
        try {
          if (await send(false)) {
            input.value = tokenInput.value = '';
            await loadPanel();
            panelChangeStatus.textContent = t('Настройка сохранена.');
          }
        } catch (e) {
          panelChangeStatus.textContent = e.message === 'token' ? t('Адрес на другом сервере: укажите API-токен новой панели.')
            : e.message === 'changed' ? t('Настройки панели изменились. Проверьте значение ещё раз.') : t('Не удалось сохранить настройку.');
        } finally {
          save.disabled = false;
        }
      };
      if (secret && (fieldKey === 'api_key' || fieldKey === 'cookie')) {
        actions.append(button(t('Очистить'), async () => {
          if (!await uiConfirm(t('Очистить ') + t(label).toLowerCase() + '?', {ok: t('Очистить'), danger: true})) return;
          input.value = '';
          try {
            await send(false);
            await loadPanel();
            panelChangeStatus.textContent = t('Значение очищено.');
          } catch (e) {
            panelChangeStatus.textContent = t('Не удалось очистить настройку.');
          }
        }, 'btn sec danger-text'));
      }
    }
  });
  needsLoad('loadPanel', subdomainSave);
  panelCheck.onclick = async () => {
    panelCheck.disabled = true;
    try {
      const d = await request('/api/admin/panel/check');
      panelMessage.textContent = t('Панель доступна · пользователей: ') + d.users;
    } catch (e) {
      panelMessage.textContent = t('Не удалось проверить соединение.');
    } finally {
      panelCheck.disabled = false;
    }
  };
  subdomainSave.onclick = async () => {
    subdomainSave.disabled = true;
    try {
      await request('/api/admin/panel/subdomain', {domain: subdomainInput.value});
    } catch (e) {
      subdomainStatus.textContent = t('Не удалось сохранить домен подписки.');
      subdomainSave.disabled = false;
      return;
    }
    try {
      await loadPanel();
      subdomainStatus.textContent = t('Домен подписки сохранён.');
    } catch (_) {
      subdomainStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      subdomainSave.disabled = false;
    }
  };
  on('panel-reload', () => { loadPanel().catch(() => {}); });
  section({id: 'panel', group: 'system', title: 'Подключение панели', icon: 'plug', cards: [panelCard],
    load: () => loadPanel().catch(() => { panelMessage.textContent = t('Не удалось загрузить настройки панели.'); })});
}

{
  // Вебхуки и публичный адрес.
  const webhookBase = h('input'), webhookDomain = h('input');
  const webhookTLS = checkbox(t('Встроенный HTTPS'));
  const webhookSecret = h('input', {type: 'password', autocomplete: 'new-password'});
  const webhookClear = checkbox(t('Удалить секрет панели'));
  const webhookInfo = statusLine();
  const webhookSave = button(t('Сохранить'), null, 'btn');
  const webhookPort = h('input');
  const webhookPortApply = button(t('Применить порт'), null, 'btn sec');
  const webhookPublicApply = button(t('Применить встроенный HTTPS'), null, 'btn sec');
  const webhookAddresses = h('div');
  const webhookGuideButton = button(t('Инструкция для прокси'), null, 'btn sec');
  const webhookGuide = h('div');
  const webhookCard = columns([
    group(t('Публичный адрес'), null, fields(field(t('Публичный адрес'), webhookBase), field(t('Домен встроенного HTTPS'), webhookDomain)),
      switches(webhookTLS.wrap), field(t('Новый секрет панели (необязательно)'), webhookSecret), webhookClear.wrap, webhookInfo, h('div', {class: 'actions'}, webhookSave)),
    toolGroup(t('Адреса вебхуков'), null, [webhookGuideButton], webhookAddresses, webhookGuide),
  ], [
    group(t('Порт и HTTPS'), null, h('div', {class: 'inline-form'}, field(t('Адрес прослушивания или порт'), webhookPort), webhookPortApply), h('div', {class: 'actions'}, webhookPublicApply)),
  ]);
  const loadWebhook = gatedLoad('loadWebhook', async () => {
    const d = await request('/api/admin/webhook');
    webhookBase.value = d.public_base_url;
    webhookDomain.value = d.domain;
    webhookTLS.input.checked = d.tls;
    showSecret(webhookSecret, d.secret_set, d.secret_hint);
    webhookPort.value = d.listen_addr || ':8080';
    webhookInfo.textContent = t('Адрес прослушивания: ') + (d.listen_addr || ':8080') + t(' · секрет панели: ') + (d.secret_set ? t('задан') : t('не задан')) +
      t('. Изменение адреса может потребовать настройки прокси и перезапуска.');
    emit('webhook-loaded', d);
  });
  needsLoad('loadWebhook', webhookSave, webhookPortApply);
  webhookSave.onclick = async () => {
    if (!await uiConfirm(t('Сохранить настройки публичного адреса и вебхуков?'))) return;
    const q = {public_base_url: webhookBase.value, domain: webhookDomain.value, tls: webhookTLS.input.checked};
    if (webhookClear.input.checked) {
      if (!await uiConfirm(t('Удалить секрет вебхука? Входящие запросы могут перестать обрабатываться.'), {ok: t('Удалить'), danger: true})) return;
      q.secret = '';
    } else if (webhookSecret.value) q.secret = webhookSecret.value;
    webhookSave.disabled = true;
    try {
      await request('/api/admin/webhook', q);
    } catch (e) {
      webhookInfo.textContent = t('Не удалось сохранить настройки. Проверьте адрес и домен.');
      webhookSecret.value = '';
      webhookSave.disabled = false;
      return;
    }
    webhookClear.input.checked = false;
    webhookSecret.value = '';
    try {
      await loadWebhook();
      webhookInfo.textContent += t(' Сохранено.');
    } catch (_) {
      webhookInfo.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      webhookSave.disabled = false;
    }
  };
  webhookPortApply.onclick = async () => {
    if (!await uiConfirm(t('Изменить порт и применить его? Бот и кабинет могут перезапуститься; результат придёт в Telegram.'))) return;
    webhookPortApply.disabled = true;
    try {
      await request('/api/admin/webhook/apply', {address: webhookPort.value, confirm: true});
      webhookInfo.textContent = t('Применение порта запрошено. Следите за сообщением в Telegram и переподключением.');
    } catch (e) {
      webhookInfo.textContent = t('Не удалось применить порт. Проверьте адрес и другую операцию.');
    } finally {
      webhookPortApply.disabled = false;
    }
  };
  webhookPublicApply.onclick = async () => {
    if (!await uiConfirm(t('Применить встроенный HTTPS и опубликовать порты 80/443? Бот может перезапуститься.'))) return;
    webhookPublicApply.disabled = true;
    try {
      await request('/api/admin/webhook/apply', {confirm: true});
      webhookInfo.textContent = t('Применение HTTPS запрошено. Результат придёт в Telegram.');
    } catch (e) {
      webhookInfo.textContent = t('Не удалось запустить применение. Проверьте сохранённые домен и HTTPS.');
    } finally {
      webhookPublicApply.disabled = false;
    }
  };
  // Адреса вебхуков и инструкция для прокси.
  on('webhook-loaded', d => {
    webhookAddresses.replaceChildren();
    if (!d.effective_base_url) {
      webhookAddresses.append(muted(t('Публичный адрес не задан.')));
      return;
    }
    const kv = h('dl', {class: 'kv'});
    for (const name of ['yookassa', 'cryptobot', 'platega', 'heleket', 'tribute', 'yoomoney']) kv.append(h('dt', {text: name}), h('dd', {class: 'mono', text: d.effective_base_url + '/webhook/' + name}));
    webhookAddresses.append(kv);
  });
  webhookGuideButton.onclick = async () => {
    webhookGuideButton.disabled = true;
    webhookGuide.textContent = t('Загрузка…');
    try {
      const g = await request('/api/admin/webhook/guide');
      webhookGuide.replaceChildren(text('p', t('Проксируйте весь домен: ') + g.paths), text('h3', 'Caddy'), h('pre', {class: 'code', text: g.caddy}),
        text('h3', 'nginx'), h('pre', {class: 'code', text: g.nginx}));
    } catch (e) {
      webhookGuide.textContent = t('Не удалось получить инструкцию.');
    } finally {
      webhookGuideButton.disabled = false;
    }
  };
  section({id: 'webhook', group: 'system', title: 'Вебхуки', icon: 'globe', cards: [webhookCard],
    load: () => loadWebhook().catch(() => { webhookInfo.textContent = t('Не удалось загрузить настройки вебхуков.'); })});
}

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
