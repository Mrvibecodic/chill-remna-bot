'use strict';
// Приветствие: текст с форматированием Telegram, изображение ссылкой или файлом.

{
  const welcomeEditor = h('fieldset', {class: 'bare', disabled: true});
  const welcomeText = h('textarea', {rows: 8, 'aria-label': t('Текст приветствия')});
  const welcomeStyle = h('select');
  const welcomeStyleNames = new Map([['bold', 'Полужирный'], ['italic', 'Курсив'], ['underline', 'Подчёркивание'], ['strikethrough', 'Зачёркивание'], ['spoiler', 'Спойлер'],
    ['code', 'Моноширинный'], ['text_link', 'Ссылка'], ['pre', 'Блок кода'], ['blockquote', 'Цитата'], ['expandable_blockquote', 'Сворачиваемая цитата'],
    ['custom_emoji', 'Премиум-эмодзи'], ['text_mention', 'Упоминание']]);
  const styleName = kind => t(welcomeStyleNames.get(kind) || kind);
  const welcomeEditableStyles = new Set(['bold', 'italic', 'underline', 'strikethrough', 'spoiler', 'code', 'text_link']);
  for (const kind of welcomeEditableStyles) welcomeStyle.append(option(kind, styleName(kind)));
  const welcomeLink = h('input', {type: 'url', maxLength: 2048, placeholder: 'https://example.org'});
  const welcomeLinkLabel = field(t('Адрес ссылки'), welcomeLink);
  welcomeStyle.onchange = () => {
    const link = welcomeStyle.value === 'text_link';
    welcomeLinkLabel.hidden = !link;
    welcomeLink.disabled = !link;
  };
  welcomeStyle.onchange();
  const welcomeFormat = button(t('Применить к выделенному тексту'), null, 'btn sec');
  const welcomeFormattingList = h('div', {class: 'list'});
  const welcomeCaptionPreview = h('p', {class: 'pre'});
  const welcomePreviewPanel = h('details', {}, text('summary', t('Предварительный просмотр')), welcomeCaptionPreview);
  const welcomeTextSave = button(t('Сохранить текст'), null, 'btn');
  const welcomeTextReload = button(t('Загрузить сохранённое приветствие'), null, 'btn sec');
  const welcomeTextInfo = statusLine();
  welcomeEditor.append(welcomeText, h('div', {class: 'inline-form'}, field(t('Формат выделенного текста'), welcomeStyle), welcomeLinkLabel, welcomeFormat),
    welcomeFormattingList, welcomePreviewPanel);
  welcomeTextSave.disabled = true;
  const welcomeURL = h('input', {placeholder: t('Ссылка на изображение; пусто — стандартное')});
  const welcomeImageSave = button(t('Сохранить ссылку'), null, 'btn sec');
  const welcomeInfo = statusLine();
  const welcomeFile = h('input', {type: 'file', accept: 'image/png,image/jpeg,image/webp'});
  const welcomeUpload = button(t('Загрузить изображение'), null, 'btn sec');
  const welcomePreview = h('img', {alt: t('Предпросмотр изображения приветствия'), class: 'logo-preview', hidden: true});
  const welcomeCard = h('div', {class: 'cols wide-left'},
    h('div', {class: 'col'}, group(t('Текст приветствия'), t('Выделите текст и выберите формат. Форматирование из Telegram сохраняется на неизменённых фрагментах.'),
      welcomeEditor, h('div', {class: 'actions'}, welcomeTextSave, welcomeTextReload, welcomeTextInfo))),
    h('div', {class: 'col'}, group(t('Изображение'), t('Пустая ссылка возвращает стандартное изображение.'),
      h('div', {class: 'field-row'}, field(t('Ссылка на изображение приветствия'), welcomeURL), welcomeImageSave),
      h('div', {class: 'field-row'}, field(t('Изображение приветствия'), welcomeFile, t('Изображение отправляется боту в Telegram для сохранения.')), welcomeUpload), welcomePreview, welcomeInfo)));

  let welcomeRevision = '', welcomeOriginalText = '', welcomeOriginalRanges = [], welcomePreviousText = '', welcomeRanges = [], welcomeDirty = false;
  const welcomeTextSeq = sequence(), welcomeImageSeq = sequence();
  function welcomeSplitSurrogate(value, offset) {
    const unit = value.charCodeAt(offset);
    return unit >= 0xdc00 && unit <= 0xdfff;
  }
  function renderWelcomeFormatting() {
    const value = welcomeText.value;
    welcomeFormattingList.replaceChildren();
    for (const [index, range] of welcomeRanges.entries()) {
      const slice = value.slice(range.offset, range.offset + range.length);
      const name = styleName(range.type);
      const remove = button(t('Удалить'), () => {
        welcomeDirty = true;
        welcomeRanges.splice(index, 1);
        renderWelcomeFormatting();
      }, 'btn sec sm');
      remove.setAttribute('aria-label', t('Удалить форматирование: ') + name + ' · ' + slice);
      welcomeFormattingList.append(h('div', {class: 'row'}, h('span', {text: name + ' · ' + slice + (range.url ? ' · ' + range.url : '')}), remove));
    }
    const points = new Set([0, value.length]);
    for (const {offset, length} of welcomeRanges) {
      points.add(offset);
      points.add(offset + length);
    }
    const edges = [...points].sort((a, b) => a - b);
    welcomeCaptionPreview.replaceChildren();
    for (let i = 0; i + 1 < edges.length; i++) {
      const [start, end] = [edges[i], edges[i + 1]];
      const kinds = new Set(welcomeRanges.filter(range => range.offset <= start && range.offset + range.length >= end).map(range => range.type));
      const span = text('span', value.slice(start, end));
      for (const kind of kinds) span.classList.add('fmt-' + kind);
      welcomeCaptionPreview.append(span);
    }
  }
  welcomeText.oninput = () => {
    const before = welcomePreviousText;
    const after = welcomeText.value;
    if (before === after) return;
    welcomeDirty = true;
    let start = 0;
    while (start < before.length && start < after.length && before[start] === after[start]) start++;
    if (welcomeSplitSurrogate(before, start) || welcomeSplitSurrogate(after, start)) start--;
    let oldEnd = before.length;
    let newEnd = after.length;
    while (oldEnd > start && newEnd > start && before[oldEnd - 1] === after[newEnd - 1]) {
      oldEnd--;
      newEnd--;
    }
    if (welcomeSplitSurrogate(before, oldEnd) || welcomeSplitSurrogate(after, newEnd)) {
      oldEnd++;
      newEnd++;
    }
    const delta = newEnd - oldEnd;
    welcomeRanges = welcomeRanges.flatMap(range => {
      const {offset, length, type} = range;
      const end = offset + length;
      if (end <= start) return [range];
      if (offset >= oldEnd) return [{...range, offset: offset + delta}];
      if (!welcomeEditableStyles.has(type)) return [];
      if (offset < start && end > oldEnd) return [{...range, length: length + delta}];
      if (offset < start) return [{...range, length: start - offset}];
      if (end > oldEnd) return [{...range, offset: newEnd, length: end + delta - newEnd}];
      return [];
    });
    welcomePreviousText = after;
    renderWelcomeFormatting();
  };
  welcomeFormat.onclick = () => {
    const value = welcomeText.value;
    const offset = welcomeText.selectionStart;
    const end = welcomeText.selectionEnd;
    const type = welcomeStyle.value;
    if (offset >= end || welcomeSplitSurrogate(value, offset) || welcomeSplitSurrogate(value, end)) {
      welcomeTextInfo.textContent = t('Сначала выделите текст.');
      return;
    }
    const range = {type, offset, length: end - offset};
    if (type === 'text_link') {
      const url = welcomeLink.value.trim();
      if (!/^https?:\/\//i.test(url) || !welcomeLink.checkValidity()) {
        welcomeTextInfo.textContent = t('Введите ссылку с http:// или https://.');
        return;
      }
      range.url = url;
    }
    const current = welcomeRanges.findIndex(item => item.type === type && item.offset === offset && item.length === range.length);
    if (current >= 0) welcomeRanges.splice(current, 1, range);
    else welcomeRanges.push(range);
    welcomeDirty = true;
    welcomeTextInfo.textContent = '';
    renderWelcomeFormatting();
    welcomeText.focus();
  };
  const loadWelcomeGated = gatedLoad('loadWelcome', async (updateText = true) => {
    const imageCurrent = welcomeImageSeq();
    const textCurrent = updateText ? welcomeTextSeq() : () => false;
    if (updateText) welcomeEditor.disabled = welcomeTextSave.disabled = true;
    try {
      const data = await request('/api/admin/welcome');
      if (imageCurrent()) {
        welcomeURL.value = data.image_url || '';
        welcomeInfo.textContent = data.telegram_image ? t('Изображение загружено через Telegram. ') : '';
      }
      if (updateText && textCurrent()) {
        welcomeOriginalText = data.text || '';
        welcomeText.value = welcomeOriginalText;
        welcomePreviousText = welcomeText.value;
        welcomeOriginalRanges = Array.isArray(data.entities) ? data.entities : [];
        const displayOffset = offset => welcomeOriginalText.slice(0, offset).replace(/\r\n?/g, '\n').length;
        welcomeRanges = welcomeOriginalRanges.flatMap(range => {
          const offset = displayOffset(range.offset);
          const length = displayOffset(range.offset + range.length) - offset;
          return length > 0 ? [{...range, offset, length}] : [];
        });
        welcomeRevision = data.text_revision || '';
        welcomeDirty = false;
        renderWelcomeFormatting();
      }
    } finally {
      if (updateText && textCurrent()) welcomeEditor.disabled = welcomeTextSave.disabled = !welcomeRevision;
    }
  });
  const loadWelcome = updateText => loadWelcomeGated(updateText);
  needsLoad('loadWelcome', welcomeTextSave, welcomeImageSave);
  welcomeTextReload.onclick = async () => {
    if (welcomeDirty && !await uiConfirm(t('Отменить несохранённые изменения приветствия?'))) return;
    welcomeTextReload.disabled = true;
    try {
      await loadWelcome();
      welcomeTextInfo.textContent = '';
    } catch (_) {
      welcomeTextInfo.textContent = t('Не удалось загрузить приветствие.');
    } finally {
      welcomeTextReload.disabled = false;
    }
  };
  welcomeTextSave.onclick = async () => {
    if (!welcomeRevision || !await uiConfirm(t('Сохранить текст приветствия?'))) return;
    welcomeEditor.disabled = welcomeTextSave.disabled = welcomeTextReload.disabled = true;
    try {
      const response = await fetch('/api/admin/welcome', {
        method: 'POST', credentials: 'same-origin', cache: 'no-store',
        headers: {'Content-Type': 'application/json', 'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF},
        body: JSON.stringify({field: 'text', confirm: true, revision: welcomeRevision, value: welcomeDirty ? welcomeText.value : welcomeOriginalText,
          entities: welcomeDirty ? welcomeRanges : welcomeOriginalRanges}),
      });
      if (response.status === 409) {
        welcomeTextInfo.textContent = t('Приветствие изменилось. Загрузите сохранённый текст перед повторной правкой.');
        return;
      }
      if (!response.ok) throw Error('welcome text save failed');
      welcomeDirty = false;
      welcomeTextInfo.textContent = t('Текст сохранён.');
      await loadWelcome().catch(() => {});
    } catch (_) {
      welcomeTextInfo.textContent = t('Не удалось сохранить текст. Проверьте диапазоны форматирования и ссылки.');
    } finally {
      welcomeEditor.disabled = welcomeTextSave.disabled = welcomeTextReload.disabled = false;
    }
  };
  welcomeImageSave.onclick = async () => {
    if (!await uiConfirm(t('Заменить изображение приветствия указанной ссылкой?'))) return;
    welcomeImageSave.disabled = true;
    try {
      await request('/api/admin/welcome', {field: 'image_url', value: welcomeURL.value, confirm: true});
      await loadWelcome(false);
      welcomeInfo.textContent = t('Изображение сохранено.');
    } catch (_) {
      welcomeInfo.textContent = t('Не удалось сохранить ссылку.');
    } finally {
      welcomeImageSave.disabled = false;
    }
  };
  let welcomePreviewURL = '';
  welcomeFile.onchange = () => {
    if (welcomePreviewURL) URL.revokeObjectURL(welcomePreviewURL);
    welcomePreviewURL = '';
    const f = welcomeFile.files[0];
    if (f && f.size <= 5 * 1024 * 1024) {
      welcomePreviewURL = URL.createObjectURL(f);
      welcomePreview.src = welcomePreviewURL;
      welcomePreview.hidden = false;
    } else {
      welcomePreview.removeAttribute('src');
      welcomePreview.hidden = true;
    }
  };
  welcomeUpload.onclick = async () => {
    const file = welcomeFile.files[0];
    if (!file || file.size > 5 * 1024 * 1024) {
      welcomeInfo.textContent = t('Выберите PNG, JPEG или WebP до 5 МБ.');
      return;
    }
    welcomeUpload.disabled = true;
    try {
      const r = await fetch('/api/admin/welcome/image', {method: 'POST', credentials: 'same-origin', cache: 'no-store',
        headers: {'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF, 'Content-Type': 'application/octet-stream'}, body: file});
      if (!r.ok) throw Error('upload failed');
      welcomeFile.value = '';
      await loadWelcome(false);
      welcomeInfo.textContent = t('Изображение сохранено.');
    } catch (e) {
      welcomeInfo.textContent = t('Не удалось загрузить изображение. Проверьте связь с Telegram.');
    } finally {
      welcomeUpload.disabled = false;
    }
  };
  section({id: 'welcome', group: 'appearance', title: 'Приветствие', icon: 'smile', cards: [welcomeCard],
    load: () => loadWelcome().catch(() => { welcomeTextInfo.textContent = t('Не удалось загрузить приветствие.'); })});
}
