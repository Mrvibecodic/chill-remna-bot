'use strict';
// Кнопки главного меню и предпросмотр главного экрана бота.

{
  const menuButtonsTop = checkbox(t('Блок своих кнопок над стандартными'));
  menuButtonsTop.input.disabled = true;
  const menuButtonsList = h('div', {class: 'list'});
  const menuButtonsAdd = h('form', {class: 'card', hidden: true});
  const menuButtonsCard = h('div', {class: 'cols with-aside'},
    h('div', {class: 'col'}, group(t('Расположение'), null, menuButtonsTop.wrap), menuButtonsAdd),
    h('div', {class: 'col'}, card('', muted(t('Ссылки на канал, инструкцию, сайт или чужой мини-апп в главном меню пользователя.')), menuButtonsList)));
  const menuKinds = [['url', 'Ссылка'], ['webapp', 'Мини-апп (только https)']];
  const menuAudiences = [['', 'Всем'], ['sub', 'Только с подпиской'], ['nosub', 'Только без подписки']];
  const menuStyles = [['', 'Цвет Telegram'], ['primary', 'Синий'], ['success', 'Зелёный'], ['danger', 'Красный']];
  const menuErrors = {
    bad_text: 'Подпись пустая или слишком длинная.',
    bad_url: 'Адрес не подходит для кнопки.',
    bad_webapp_http: 'Мини-апп открывается только по https.',
    bad_webapp_tg: 'Ссылку на Telegram нельзя открыть мини-аппом — выберите вид «Ссылка».',
    kind_need_https: 'Мини-апп открывается только по https: сначала смените адрес.',
    bad_icon: 'Нужен числовой ID премиум-эмодзи.',
    icon_rejected: 'Telegram не принял иконку: она работает, только если у владельца бота есть Premium.',
    gone: 'Кнопки уже нет — список обновлён.',
    full: 'Больше кнопок добавить нельзя.',
  };
  function menuSelect(options, value) {
    const select = h('select');
    for (const [v, label] of options) select.append(option(v, t(label)));
    select.value = value || '';
    return select;
  }
  const menuSeq = sequence();
  async function menuButtonsAction(body) {
    try {
      await request('/api/admin/menu-buttons', body);
    } catch (e) {
      uiAlert(t(menuErrors[e.data?.error] || 'Не удалось сохранить.'));
      if (e.data?.error !== 'gone') return false;
    }
    await loadMenuButtons().catch(() => { menuButtonsList.textContent = t('Изменение сохранено, но список не обновился. Обновите страницу.'); });
    return true;
  }
  async function loadMenuButtons() {
    const current = menuSeq();
    const d = await request('/api/admin/menu-buttons');
    if (!current()) return;
    menuButtonsTop.input.checked = !!d.top;
    menuButtonsTop.input.disabled = false;
    menuButtonsList.replaceChildren();
    if (!(d.items || []).length) menuButtonsList.append(muted(t('Своих кнопок нет.')));
    (d.items || []).forEach((b, i) => {
      const flags = [b.hidden ? t('скрыта') : '', b.icon ? t('с иконкой') : '', b.same_row ? t('в ряд с предыдущей') : ''].filter(Boolean);
      const group = h('details', {class: 'group'}, text('summary', i + 1 + '. ' + b.text + (flags.length ? ' · ' + flags.join(', ') : '')));
      const form = h('form', {class: 'form'});
      const fields = {
        text: h('input', {value: b.text, maxLength: 256}),
        url: h('input', {value: b.url, maxLength: 2048}),
        kind: menuSelect(menuKinds, b.kind),
        audience: menuSelect(menuAudiences, b.audience),
        style: menuSelect(menuStyles, b.style),
      };
      const grid = h('div', {class: 'grid2'});
      for (const [key, label] of [['text', 'Подпись'], ['url', 'Адрес'], ['kind', 'Вид'], ['audience', 'Кому показывать'], ['style', 'Цвет']]) grid.append(field(t(label), fields[key]));
      form.append(grid);
      const checks = {};
      for (const [key, label, isOn] of [['hidden', 'Скрыть из меню', b.hidden], ['same_row', 'В один ряд с предыдущей', b.same_row]]) {
        if (key === 'same_row' && i === 0) continue;
        const c = checkbox(t(label), isOn);
        form.append(c.wrap);
        checks[key] = c.input;
      }
      const save = h('button', {class: 'btn', type: 'submit', text: t('Сохранить')});
      form.append(h('div', {class: 'actions'}, save));
      form.onsubmit = async event => {
        event.preventDefault();
        const change = {};
        for (const key of ['text', 'url', 'kind', 'audience', 'style']) {
          const value = fields[key].value;
          if (value !== (b[key] || '')) change[key] = value;
        }
        for (const [key, box] of Object.entries(checks)) if (box.checked !== !!b[key]) change[key] = box.checked;
        if (!Object.keys(change).length) return;
        save.disabled = true;
        try {
          await menuButtonsAction({action: 'edit', id: b.id, change});
        } finally {
          save.disabled = false;
        }
      };
      const controls = h('div', {class: 'actions'});
      for (const [glyph, label, body] of [['↑', 'Вверх', {action: 'move', id: b.id, delta: -1}], ['↓', 'Вниз', {action: 'move', id: b.id, delta: 1}]]) {
        controls.append(h('button', {type: 'button', class: 'btn sec sm', text: glyph, title: t(label), 'aria-label': t(label), onclick: () => menuButtonsAction(body)}));
      }
      const iconButton = button(b.icon ? t('Сменить иконку') : t('Иконка'), null, 'btn sec sm');
      iconButton.onclick = async () => {
        const value = await uiPrompt(t('ID премиум-эмодзи. Пусто — убрать иконку. Иконку проверим отправкой вам в Telegram.'), b.icon || '');
        if (value === null) return;
        iconButton.disabled = true;
        try {
          await menuButtonsAction({action: 'icon', id: b.id, icon: value.trim()});
        } finally {
          iconButton.disabled = false;
        }
      };
      const del = button(t('Удалить'), async () => {
        if (await uiConfirm(t('Удалить кнопку «') + b.text + '»?', {ok: t('Удалить'), danger: true})) menuButtonsAction({action: 'delete', id: b.id});
      }, 'btn sec sm danger-text');
      controls.append(iconButton, del);
      group.append(form, controls);
      menuButtonsList.append(group);
    });
    menuButtonsAdd.hidden = (d.items || []).length >= d.max;
  }
  menuButtonsTop.input.onchange = async () => {
    menuButtonsTop.input.disabled = true;
    if (!await menuButtonsAction({action: 'top', top: menuButtonsTop.input.checked})) menuButtonsTop.input.checked = !menuButtonsTop.input.checked;
    menuButtonsTop.input.disabled = false;
  };
  {
    const kind = menuSelect(menuKinds, 'url');
    const label = h('input', {maxLength: 256});
    const url = h('input', {maxLength: 2048, placeholder: t('https://… , @канал или t.me/…')});
    const add = h('button', {class: 'btn', type: 'submit', text: t('Добавить кнопку')});
    menuButtonsAdd.append(h('div', {class: 'card-head'}, text('h2', t('Новая кнопка'))), h('div', {class: 'grid2'}, field(t('Вид'), kind), field(t('Подпись'), label)), field(t('Адрес'), url), h('div', {class: 'actions'}, add));
    menuButtonsAdd.onsubmit = async event => {
      event.preventDefault();
      add.disabled = true;
      try {
        if (await menuButtonsAction({action: 'add', kind: kind.value, text: label.value, url: url.value})) label.value = url.value = '';
      } finally {
        add.disabled = false;
      }
    };
  }
  section({id: 'menu-buttons', group: 'appearance', title: 'Кнопки меню', icon: 'menu', cards: [menuButtonsCard],
    load: () => loadMenuButtons().catch(() => { menuButtonsList.textContent = t('Не удалось загрузить кнопки меню.'); })});
}

{
  // Предпросмотр главного экрана бота.
  const refresh = button(t('Загрузить предпросмотр'), null, 'btn sec');
  const body = h('div', {class: 'tg-preview', 'aria-live': 'polite'});
  const previewCard = card('', h('div', {class: 'actions'}, refresh), body);
  const seq = sequence();
  async function loadClientPreviewHome() {
    const current = seq();
    refresh.disabled = true;
    body.textContent = t('Загрузка…');
    try {
      const preview = await request('/api/admin/client-preview');
      if (!current()) return;
      body.replaceChildren(muted(t('Просмотр от лица администратора · Telegram ID ') + preview.user_id + t('. Покупка в предпросмотре недоступна.')));
      const bubble = h('div', {class: 'tg-bubble'});
      if (preview.image) {
        const image = h('img', {class: 'client-preview-image', src: '/api/admin/client-preview/image', alt: t('Баннер приветствия')});
        image.onerror = () => image.replaceWith(text('p', t('Баннер недоступен.')));
        bubble.append(image);
      } else if (preview.image_url) {
        try {
          const url = new URL(preview.image_url);
          if (url.protocol === 'https:' || url.protocol === 'http:') bubble.append(h('a', {href: url.href, target: '_blank', rel: 'noreferrer noopener', text: t('Открыть баннер приветствия')}));
        } catch (_) {}
      }
      bubble.append(h('p', {class: 'pre', text: preview.caption}));
      body.append(bubble);
      for (const [rowIndex, labels] of preview.rows.entries()) {
        const row = h('div', {class: 'tg-buttons'});
        for (const [column, label] of labels.entries()) {
          if (preview.plans_button?.row === rowIndex && preview.plans_button?.column === column) row.append(button(label, loadClientPreviewPlans, 'tg-btn active'));
          else row.append(h('span', {class: 'tg-btn', text: label}));
        }
        body.append(row);
      }
    } catch (_) {
      if (current()) body.textContent = t('Не удалось загрузить предпросмотр.');
    } finally {
      if (current()) refresh.disabled = false;
    }
  }
  refresh.onclick = loadClientPreviewHome;
  async function loadClientPreviewPlans() {
    const current = seq();
    const box = h('div', {text: t('Загрузка…')});
    body.replaceChildren(button(t('К главному экрану бота'), loadClientPreviewHome, 'btn sec sm'), text('h3', t('Предпросмотр тарифов')), box);
    try {
      const result = await request('/api/admin/client-preview?view=plans');
      if (!current()) return;
      box.replaceChildren();
      if (result.message) box.append(h('p', {class: 'pre', text: result.message}));
      for (const plan of result.items) {
        const offer = h('details', {class: 'group'}, text('summary', plan.title));
        offer.open = result.items.length === 1;
        for (const content of [plan.description, plan.terms]) if (content) offer.append(h('p', {class: 'pre', text: content}));
        if (plan.prices.length) offer.append(h('ul', {}, ...plan.prices.map(price => text('li', price))));
        box.append(offer);
      }
    } catch (_) {
      if (current()) box.textContent = t('Не удалось загрузить тарифы для предпросмотра.');
    }
  }
  section({id: 'preview', group: 'appearance', title: 'Предпросмотр', icon: 'eye', cards: [previewCard]});
}
