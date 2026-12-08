'use strict';
// Тексты бота: поиск, правка без форматирования Telegram, сброс, тест.

{
  const textsSearch = h('input', {type: 'search', placeholder: t('Поиск по тексту, месту или коду'), 'aria-label': t('Поиск текста бота')});
  const textsResetAll = button(t('Сбросить все тексты'), null, 'btn sec danger-text');
  textsResetAll.disabled = true;
  const textsStatus = statusLine();
  const textsList = h('div', {class: 'texts'});
  const textsPrev = button(t('Назад'), null, 'btn sec sm'), textsNext = button(t('Вперёд'), null, 'btn sec sm');
  const textsPageInfo = h('span');
  const textsForm = h('form', {class: 'toolbar'}, h('label', {class: 'search'}, icon('search'), textsSearch), h('button', {class: 'btn', type: 'submit', text: t('Найти')}));
  const textsCard = card('', muted(t('Текст редактируется без форматирования Telegram. Переменные указаны в фигурных скобках.')), textsForm,
    h('div', {class: 'actions'}, textsResetAll), textsStatus, textsList, h('div', {class: 'pager'}, textsPageInfo, h('div', {class: 'pager-buttons'}, textsPrev, textsNext)));
  let textsPage = 0;
  const textsSeq = sequence();
  async function changeText(q) {
    const r = await fetch('/api/admin/texts', {
      method: 'POST', credentials: 'same-origin', cache: 'no-store',
      headers: {'Content-Type': 'application/json', 'X-Admin-Request': '1', 'X-Admin-CSRF': adminCSRF},
      body: JSON.stringify(q),
    });
    const d = await r.json().catch(() => ({}));
    if (!r.ok) {
      if (!q.confirm_warnings && d.confirmation_required && await uiConfirm((d.messages || []).join('\n') + t('\nСохранить всё равно?'))) {
        return changeText({...q, confirm_warnings: true});
      }
      if (d.language_changed) throw Error(t('Язык бота изменился. Обновите список текстов.'));
      throw Error((d.messages || []).join('\n') || t('Не удалось выполнить действие.'));
    }
    return d;
  }
  function renderTextItem(item, language) {
    const flags = [item.custom ? t('Свой текст') : t('Стандартный')];
    if (item.stale) flags.push(t('стандартный текст изменился'));
    if (item.broken) flags.push(t('сохранённый текст не применяется'));
    const box = h('div', {class: 'text-item'},
      h('div', {class: 'text-head'}, h('b', {class: 'mono', text: item.key}), h('span', {class: 'muted', text: item.where})),
      h('div', {class: 'text-flags'}, ...flags.map((f, i) => h('span', {class: 'pill ' + (i === 0 ? (item.custom ? 'good' : 'mut') : 'warn'), text: f})),
        h('span', {class: 'muted', text: t(' · переменные: ') + (item.vars.map(v => '{' + v + '}').join(', ') || t('нет'))})));
    const area = h('textarea', {rows: 4, 'aria-label': item.key});
    area.value = item.text || '';
    const message = statusLine();
    const act = async (action, extra, confirmText) => {
      if (confirmText && !await uiConfirm(confirmText)) return;
      try {
        await changeText({key: item.key, language, action, ...extra});
        await loadTexts();
      } catch (e) {
        message.textContent = e.message;
      }
    };
    const save = button(t('Сохранить'), () => act('save', {text: area.value, confirm_warnings: false}, t('Сохранить этот текст без форматирования Telegram?')), 'btn sm');
    const reset = button(t('Сбросить текст'), () => act('reset', {}, t('Вернуть стандартный текст?')), 'btn sec sm');
    const test = button(t('Отправить тест в Telegram'), null, 'btn sec sm');
    test.onclick = async () => {
      test.disabled = true;
      try {
        await changeText({key: item.key, language, action: 'test'});
        message.textContent = t('Тест отправлен администратору в Telegram.');
      } catch (_) {
        message.textContent = t('Не удалось отправить тест в Telegram.');
      } finally {
        test.disabled = false;
      }
    };
    const actions = h('div', {class: 'actions'}, save, reset, test);
    if (item.hideable) actions.append(button(t('Скрыть'), () => act('hide', {}, t('Скрыть этот текст?')), 'btn sec sm'));
    if (item.stale) actions.append(button(t('Оставить свой'), () => act('keep', {}), 'btn sec sm'));
    const template = h('pre', {class: 'pre', text: item.default || t('Стандартный текст пуст.')});
    box.append(area, actions, h('details', {}, text('summary', t('Посмотреть стандартный текст')), template), message);
    return box;
  }
  async function loadTexts() {
    const current = textsSeq();
    const page = textsPage;
    const query = textsSearch.value;
    textsResetAll.disabled = textsPrev.disabled = textsNext.disabled = true;
    textsPageInfo.textContent = '';
    textsList.setAttribute('aria-busy', 'true');
    textsList.replaceChildren(muted(t('Загрузка…')));
    try {
      const data = await request('/api/admin/texts?page=' + page + '&query=' + encodeURIComponent(query));
      if (!current()) return;
      textsList.replaceChildren(...data.items.map(item => renderTextItem(item, data.language)));
      if (!data.items.length) textsList.append(muted(t('Тексты не найдены.')));
      textsPageInfo.textContent = t('Страница ') + (page + 1) + t(' · всего ') + data.total;
      textsPrev.disabled = page === 0;
      textsNext.disabled = (page + 1) * 20 >= data.total;
      const language = data.language;
      textsResetAll.disabled = language !== 'ru' && language !== 'en';
      textsResetAll.onclick = async () => {
        if (!await uiConfirm(t('Сбросить все переопределения текстов для языка ') + language.toUpperCase() + '?', {ok: t('Сбросить'), danger: true})) return;
        textsResetAll.disabled = true;
        textsStatus.textContent = '';
        try {
          await changeText({action: 'reset_all', language, confirm: true});
          textsStatus.textContent = t('Стандартные тексты восстановлены.');
        } catch (_) {
          textsStatus.textContent = t('Сброс не выполнен. Проверьте язык бота и попробуйте ещё раз.');
        }
        await loadTexts();
      };
    } catch (_) {
      if (!current()) return;
      textsList.textContent = t('Не удалось загрузить тексты.');
      textsPrev.disabled = page === 0;
    } finally {
      if (current()) textsList.setAttribute('aria-busy', 'false');
    }
  }
  textsForm.onsubmit = event => { event.preventDefault(); textsPage = 0; return loadTexts(); };
  textsPrev.onclick = () => { if (textsPage > 0) { textsPage--; return loadTexts(); } };
  textsNext.onclick = () => { textsPage++; return loadTexts(); };
  const textsSection = section({id: 'texts', group: 'appearance', title: 'Тексты', icon: 'text', cards: [textsCard], load: loadTexts});
  on('bot-language-changed', () => { if (textsSection.loaded) loadTexts().catch(() => {}); });
}
