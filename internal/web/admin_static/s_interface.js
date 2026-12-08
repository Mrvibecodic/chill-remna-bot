'use strict';
// Интерфейс бота: устройства, контакты и другие настройки отображения.

{
  // Отображение устройств.
  const devicesFields = {};
  const devicesList = switches();
  for (const [key, label] of [['list', 'Показывать устройства'], ['platform', 'Платформа'], ['model', 'Модель'], ['ua', 'Приложение'], ['hwid', 'Отпечаток HWID'], ['dates', 'Даты']]) {
    const box = checkbox(t(label));
    devicesList.append(box.wrap);
    devicesFields[key] = box.input;
  }
  const devicesSave = button(t('Сохранить'), null, 'btn');
  const devicesStatus = statusLine();
  const devicesCard = card('', devicesList, devicesStatus, h('div', {class: 'actions'}, devicesSave));
  const loadDevices = gatedLoad('loadDevices', async () => {
    const d = await request('/api/admin/devices');
    for (const k of Object.keys(devicesFields)) devicesFields[k].checked = !!d[k];
  });
  needsLoad('loadDevices', devicesSave);
  devicesSave.onclick = async () => {
    const payload = {};
    for (const k of Object.keys(devicesFields)) payload[k] = devicesFields[k].checked;
    devicesSave.disabled = true;
    await saveThenReload(() => request('/api/admin/devices', payload), loadDevices, t('Не удалось сохранить настройки устройств.'));
    devicesSave.disabled = false;
  };
  section({id: 'devices', narrow: true, group: 'appearance', title: 'Устройства', icon: 'phone', cards: [devicesCard],
    load: () => loadDevices().catch(() => { devicesStatus.textContent = t('Не удалось загрузить настройки.'); })});
}

{
  // Контакты.
  const contactGroup = h('input'), contactSupport = h('input');
  const contactsSave = button(t('Сохранить'), null, 'btn');
  const contactsStatus = statusLine();
  const contactsCard = card('', fields(field(t('Группа'), contactGroup), field(t('Поддержка'), contactSupport)), contactsStatus, h('div', {class: 'actions'}, contactsSave));
  const loadContacts = gatedLoad('loadContacts', async () => {
    const d = await request('/api/admin/contacts');
    contactGroup.value = d.group;
    contactSupport.value = d.support;
  });
  needsLoad('loadContacts', contactsSave);
  contactsSave.onclick = async () => {
    contactsSave.disabled = true;
    await saveThenReload(() => request('/api/admin/contacts', {group: contactGroup.value, support: contactSupport.value}), loadContacts,
      t('Не удалось сохранить контакты: проверьте адреса.'));
    contactsSave.disabled = false;
  };
  section({id: 'contacts', narrow: true, group: 'appearance', title: 'Контакты', icon: 'mail', cards: [contactsCard],
    load: () => loadContacts().catch(() => { contactsStatus.textContent = t('Не удалось загрузить контакты.'); })});
}

{
  // Правовые документы.
  const legalCard = card('');
  const legalFields = {};
  const legalDocs = h('div', {class: 'subs'});
  for (const [key, title] of [['terms', 'Соглашение'], ['privacy', 'Политика конфиденциальности']]) {
    const area = h('textarea', {rows: 8});
    const url = h('input', {type: 'url'});
    legalDocs.append(h('div', {}, text('h3', t(title)), field(t('Текст'), area), field(t('Ссылка'), url)));
    legalFields[key] = {area, url};
  }
  const legalSwitches = switches();
  for (const [key, label] of [['in_menu', 'Показывать в меню'], ['gate_buy', 'Согласие перед покупкой'], ['gate_start', 'Согласие при входе'], ['on_pay', 'Ссылки при оплате']]) {
    const c = checkbox(t(label));
    legalSwitches.append(c.wrap);
    legalFields[key] = c.input;
  }
  const legalSave = button(t('Сохранить документы'), null, 'btn');
  const legalReset = button(t('Сбросить согласия всех пользователей'), null, 'btn sec danger-text');
  const legalStatus = statusLine();
  legalCard.append(legalDocs, h('div', {class: 'sub'}, text('h3', t('Где показывать')), legalSwitches), legalStatus, h('div', {class: 'actions'}, legalSave, h('div', {class: 'sp'}), legalReset));
  const loadLegal = gatedLoad('loadLegal', async () => {
    const d = await request('/api/admin/legal');
    for (const k of ['terms', 'privacy']) {
      legalFields[k].area.value = d[k].text;
      legalFields[k].url.value = d[k].url;
    }
    for (const k of ['in_menu', 'gate_buy', 'gate_start', 'on_pay']) legalFields[k].checked = d[k];
  });
  needsLoad('loadLegal', legalSave);
  legalSave.onclick = async () => {
    const q = {};
    for (const k of ['terms', 'privacy']) q[k] = {text: legalFields[k].area.value, url: legalFields[k].url.value};
    for (const k of ['in_menu', 'gate_buy', 'gate_start', 'on_pay']) q[k] = legalFields[k].checked;
    legalSave.disabled = true;
    await saveThenReload(() => request('/api/admin/legal', q), loadLegal, t('Не удалось сохранить документы. Проверьте ссылки.'));
    legalSave.disabled = false;
  };
  legalReset.onclick = async () => {
    if (!await uiConfirm(t('Сбросить согласия всех пользователей? Это действие нельзя отменить.'), {ok: t('Сбросить'), danger: true})) return;
    legalReset.disabled = true;
    try {
      await request('/api/admin/legal/reset-consent', {confirm: true});
      uiAlert(t('Согласия сброшены.'));
    } catch (e) {
      uiAlert(t('Не удалось сбросить согласия.'));
    } finally {
      legalReset.disabled = false;
    }
  };
  section({id: 'legal', group: 'appearance', title: 'Правовые тексты', icon: 'doc', cards: [legalCard],
    load: () => loadLegal().catch(() => { legalStatus.textContent = t('Не удалось загрузить документы.'); })});
}

{
  // Оформление клиентских страниц и язык бота.
  const webStyleFields = {};
  const webStyleCard = group(t('Оформление клиентских страниц'), null);
  const styleGrid = fields(), logoGrid = fields();
  for (const [key, label, choices] of [['design', 'Дизайн', [['classic', 'Классический'], ['minimal', 'Минималистичный']]], ['theme', 'Тема', [['auto', 'Автоматическая'], ['light', 'Светлая'], ['dark', 'Тёмная']]]]) {
    const i = h('select');
    for (const [value, name] of choices) i.append(option(value, t(name)));
    styleGrid.append(field(t(label), i));
    webStyleFields[key] = i;
  }
  for (const [key, label] of [['name', 'Название сервиса'], ['accent', 'Цвет кнопок (#rrggbb)'], ['logo_url', 'Ссылка на логотип'], ['logo_dark_url', 'Ссылка на логотип для тёмной темы']]) {
    const i = h('input');
    (key.startsWith('logo') ? logoGrid : styleGrid).append(field(t(label), i));
    webStyleFields[key] = i;
  }
  const styleSwitches = switches(), logoSwitches = switches();
  for (const [key, label] of [['hide_best', 'Скрыть отметку «Выгодно»'], ['clear_logo', 'Удалить обычный логотип'], ['clear_dark', 'Удалить тёмный логотип']]) {
    const c = checkbox(t(label));
    (key === 'hide_best' ? styleSwitches : logoSwitches).append(c.wrap);
    webStyleFields[key] = c.input;
  }
  const webStyleStatus = statusLine();
  const webStyleSave = button(t('Сохранить'), null, 'btn');
  webStyleCard.append(styleGrid, styleSwitches, h('div', {class: 'sub'}, text('h3', t('Логотипы')), logoGrid, logoSwitches), webStyleStatus, h('div', {class: 'actions'}, webStyleSave));
  const loadWebStyle = gatedLoad('loadWebStyle', async () => {
    const d = await request('/api/admin/web-ui');
    emit('brand', d.name);
    for (const [k, i] of Object.entries(webStyleFields)) {
      if (k === 'clear_logo' || k === 'clear_dark') {
        i.checked = false;
        continue;
      }
      if (i.type === 'checkbox') i.checked = !!d[k];
      else i.value = d[k] || '';
    }
    webStyleStatus.textContent = t('Загруженный логотип: ') + (d.logo_uploaded ? t('есть') : t('нет')) + t(' · тёмный: ') + (d.logo_dark_uploaded ? t('есть') : t('нет')) +
      t('. Загруженные через бота изображения сохраняются, пока их не удалить или заменить ссылкой.');
    emit('web-ui-loaded', d);
  });
  needsLoad('loadWebStyle', webStyleSave);
  webStyleSave.onclick = async () => {
    const q = {};
    for (const [k, i] of Object.entries(webStyleFields)) q[k] = i.type === 'checkbox' ? i.checked : i.value;
    webStyleSave.disabled = true;
    try {
      await request('/api/admin/web-ui', q);
    } catch (e) {
      webStyleStatus.textContent = t('Не удалось сохранить: проверьте название, цвет и ссылки.');
      webStyleSave.disabled = false;
      return;
    }
    try {
      await loadWebStyle();
      webStyleStatus.textContent += t(' Настройки сохранены.');
    } catch (_) {
      webStyleStatus.textContent = t('Сохранено, но данные раздела не обновились. Обновите страницу.');
    } finally {
      webStyleSave.disabled = false;
    }
  };

  // Загрузка логотипов файлом.
  const logos = group(t('Загрузка логотипов'), t('Изображение до 1 МБ: PNG, JPEG, GIF, WebP или SVG.'));
  const logoStatus = statusLine();
  for (const [variant, label] of [['light', 'Загрузить обычный логотип'], ['dark', 'Загрузить логотип для тёмной темы']]) {
    const input = h('input', {type: 'file', accept: 'image/png,image/jpeg,image/gif,image/webp,image/svg+xml'});
    const upload = button(t('Загрузить'), null, 'btn sec');
    const preview = h('img', {alt: t('Предпросмотр логотипа'), class: 'logo-preview', hidden: true});
    let previewURL = '';
    input.onchange = () => {
      if (previewURL) URL.revokeObjectURL(previewURL);
      previewURL = '';
      const f = input.files[0];
      if (f && f.size <= 1024 * 1024) {
        previewURL = URL.createObjectURL(f);
        preview.src = previewURL;
        preview.hidden = false;
      } else {
        preview.removeAttribute('src');
        preview.hidden = true;
      }
    };
    upload.onclick = async () => {
      const file = input.files[0];
      if (!file || file.size > 1024 * 1024) {
        logoStatus.textContent = t('Выберите изображение до 1 МБ.');
        return;
      }
      upload.disabled = true;
      try {
        const r = await fetch('/api/admin/web-ui/logo/' + variant, {method: 'POST', credentials: 'same-origin', cache: 'no-store',
          headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF, 'Content-Type': 'application/octet-stream'}, body: file});
        if (!r.ok) throw Error('upload failed');
        input.value = '';
        await loadWebStyle();
        logoStatus.textContent = t('Изображение сохранено.');
      } catch (e) {
        logoStatus.textContent = t('Не удалось загрузить изображение.');
      } finally {
        upload.disabled = false;
      }
    };
    logos.append(h('div', {class: 'inline-form'}, field(t(label), input), upload), preview);
  }
  logos.append(logoStatus);

  const botLanguage = h('select', {'aria-label': t('Язык бота')}, option('ru', 'Русский'), option('en', 'English'));
  const botLanguageSave = button(t('Сохранить язык'), null, 'btn');
  const botLanguageStatus = statusLine();
  const botLanguageCard = group(t('Язык бота'), t('Настройка меняет язык сообщений бота и клиентских экранов.'), h('div', {class: 'inline-form'}, botLanguage, botLanguageSave), botLanguageStatus);
  const loadBotLanguage = gatedLoad('loadBotLanguage', async () => {
    const d = await request('/api/admin/bot-language');
    botLanguage.value = d.language;
  });
  needsLoad('loadBotLanguage', botLanguageSave);
  botLanguageSave.onclick = async () => {
    botLanguageSave.disabled = true;
    try {
      await request('/api/admin/bot-language', {language: botLanguage.value});
      await loadBotLanguage();
      botLanguageStatus.textContent = t('Язык бота сохранён.');
      emit('bot-language-changed');
    } catch (e) {
      botLanguageStatus.textContent = t('Не удалось сохранить язык бота.');
    } finally {
      botLanguageSave.disabled = false;
    }
  };
  section({id: 'web-style', group: 'appearance', title: 'Оформление', icon: 'palette', cards: [columns([webStyleCard], [botLanguageCard, logos])], loads: [
    () => loadWebStyle().catch(() => { webStyleStatus.textContent = t('Не удалось загрузить оформление.'); }),
    () => loadBotLanguage().catch(() => { botLanguageStatus.textContent = t('Не удалось загрузить язык бота.'); }),
  ]});
}

{
  // Изображения разделов.
  const bannersBody = h('div', {class: 'banners'});
  const bannersReload = button(t('Обновить'), null, 'btn sec');
  const bannersCard = card('', muted(t('Загрузка отправляет изображение боту в Telegram. После сброса используется встроенное изображение.')), h('div', {class: 'actions'}, bannersReload), bannersBody);
  async function loadBanners() {
    const d = await request('/api/admin/banners');
    bannersBody.replaceChildren();
    for (const item of d.items || []) {
      const imageURL = () => '/api/admin/banners/' + encodeURIComponent(item.key) + '/image?v=' + Date.now();
      const img = h('img', {alt: t('Текущее изображение: ') + item.label, class: 'banner-img', loading: 'lazy', src: imageURL()});
      const input = h('input', {type: 'file', accept: 'image/png,image/jpeg,image/webp', 'aria-label': t('Новое изображение: ') + item.label});
      const upload = button(t('Загрузить'), null, 'btn sm');
      const reset = button(t('Вернуть встроенное'), null, 'btn sec sm');
      const info = statusLine();
      bannersBody.append(h('div', {class: 'banner'}, text('h3', item.label), img, input, h('div', {class: 'actions'}, upload, reset), info));
      upload.onclick = async () => {
        const file = input.files[0];
        if (!file || file.size > 5 * 1024 * 1024) {
          info.textContent = t('Выберите PNG, JPEG или WebP до 5 МБ.');
          return;
        }
        upload.disabled = true;
        try {
          const r = await fetch('/api/admin/banners/' + encodeURIComponent(item.key) + '/image', {method: 'POST', credentials: 'same-origin', cache: 'no-store',
            headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF, 'Content-Type': 'application/octet-stream'}, body: file});
          if (!r.ok) throw Error('upload');
          img.src = imageURL();
          input.value = '';
          info.textContent = t('Изображение сохранено.');
        } catch (e) {
          info.textContent = t('Не удалось загрузить изображение.');
        } finally {
          upload.disabled = false;
        }
      };
      reset.onclick = async () => {
        if (!await uiConfirm(t('Вернуть встроенное изображение раздела ') + item.label + '?')) return;
        reset.disabled = true;
        try {
          await request('/api/admin/banners/' + encodeURIComponent(item.key) + '/reset', {});
          img.src = imageURL();
          info.textContent = t('Встроенное изображение восстановлено.');
        } catch (e) {
          info.textContent = t('Не удалось сбросить изображение.');
        } finally {
          reset.disabled = false;
        }
      };
    }
  }
  const reloadBanners = () => loadBanners().catch(() => { bannersBody.textContent = t('Не удалось загрузить разделы.'); });
  bannersReload.onclick = reloadBanners;
  section({id: 'banners', group: 'appearance', title: 'Баннеры', icon: 'image', cards: [bannersCard], load: reloadBanners});
}

{
  // Премиум-эмодзи.
  const emojiBody = h('div', {class: 'list'});
  const emojiInfo = statusLine();
  const emojiCard = card('', muted(t('Укажите числовой ID пользовательского эмодзи Telegram для замены обычного символа. Пустое поле удаляет сохранённую замену; если задано значение в окружении, оно снова будет использовано.')),
    emojiBody, emojiInfo);
  async function loadEmojis() {
    const d = await request('/api/admin/emojis');
    emojiBody.replaceChildren();
    for (const item of d.items || []) {
      const input = h('input', {value: item.id || '', placeholder: item.default_id ? t('По умолчанию: ') + item.default_id : t('ID эмодзи'), inputMode: 'numeric', 'aria-label': item.emoji + ' — ' + item.use});
      const save = button(t('Сохранить'), null, 'btn sec sm');
      emojiBody.append(h('div', {class: 'row emoji-row'}, h('span', {class: 'emoji', text: item.emoji}), h('div', {class: 'row-main'}, h('span', {class: 'muted', text: item.use}), input), save));
      save.onclick = async () => {
        if (input.value && !/^[0-9]{1,32}$/.test(input.value.trim())) {
          emojiInfo.textContent = t('ID должен состоять из цифр.');
          return;
        }
        save.disabled = true;
        try {
          await request('/api/admin/emojis', {emoji: item.emoji, id: input.value.trim()});
          await loadEmojis();
          emojiInfo.textContent = t('Эмодзи сохранён.');
        } catch (e) {
          emojiInfo.textContent = t('Не удалось сохранить эмодзи.');
        } finally {
          save.disabled = false;
        }
      };
    }
  }
  section({id: 'emoji', group: 'appearance', title: 'Emoji', icon: 'smile', cards: [emojiCard],
    load: () => loadEmojis().catch(() => { emojiInfo.textContent = t('Не удалось загрузить эмодзи.'); })});
}
