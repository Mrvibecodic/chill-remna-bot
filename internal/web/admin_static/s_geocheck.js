'use strict';
// Геочек: что пользователь видит о своих серверах в «Сервисы и страны».

{
  // Настройки, какими их отдал сервер: карточка сохраняет свою часть, а
  // остальное шлёт прежним — несохранённое в соседних карточках не пишется.
  let saved = {enabled: false, days: 7, blocks: [], hidden: [], exits: {}, view: {}};
  const post = part => request('/api/admin/geocheck', {enabled: saved.enabled, days: saved.days, blocks: saved.blocks, hidden: saved.hidden, exits: saved.exits, view: saved.view, ...part});
  const postView = part => post({view: {...saved.view, ...part}});
  const keep = d => { saved = {enabled: !!d.enabled, days: d.days, blocks: d.blocks || [], hidden: d.hidden || [], exits: d.exits || {}, view: d.view || {}}; };
  const read = async () => {
    const d = await request('/api/admin/geocheck');
    keep(d);
    return d;
  };

  // Раздел и период.
  const enabled = checkbox(t('Показывать пользователям'));
  const days = h('input', {type: 'number', min: '1', max: '90', inputMode: 'numeric'});
  const geoStatus = statusLine();
  const geoSave = button(t('Сохранить'), null, 'btn');
  const geoCard = group(t('Геочек'),
    t('Панель проверяет ноды, а пользователь с действующей подпиской видит в боте, мини-аппе и кабинете, какую страну определяют сервисы на его серверах и что там работает. Нужны панель и ноды Remnawave 3.3.0 или новее.'),
    switches(enabled.wrap), fields(field(t('Проверять раз в, дней'), days)), geoStatus, h('div', {class: 'actions'}, geoSave));
  const showSettings = () => {
    enabled.input.checked = saved.enabled;
    days.value = String(saved.days);
  };

  // Стрелки меняют строку местами с соседней; порядок сохраняется кнопкой.
  function movers(row, name) {
    const move = (glyph, label, go) => h('button', {type: 'button', class: 'btn sec sm', text: glyph, title: t(label), 'aria-label': t(label) + ': ' + name, onclick: event => {
      go();
      event.target.focus();
    }});
    return h('span', {class: 'geo-move'}, move('↑', 'Вверх', () => row.previousElementSibling?.before(row)), move('↓', 'Вниз', () => row.nextElementSibling?.after(row)));
  }
  const nameInput = (standard, own) => h('input', {class: 'geo-name', value: own || '', maxLength: 40, placeholder: standard, 'aria-label': t('Своё название: ') + standard});
  const cleanName = input => input.value.trim().replace(/\s+/g, ' ');

  // Вид раздела.
  const modeNames = {services: t('По сервисам'), servers: t('По серверам')};
  const modeChecks = {services: checkbox(t('По сервисам: сервис → страны и серверы')), servers: checkbox(t('По серверам: сервер → сервисы и страны'))};
  const firstMode = h('select', {}, ...Object.entries(modeNames).map(([id, name]) => option(id, name)));
  const groupMode = h('select', {}, option('country', t('По странам')), option('state', t('Одним списком')));
  const showNo = checkbox(t('Показывать серверы, где сервис недоступен'));
  const showUnknown = checkbox(t('Показывать серверы, где сервис не проверен'));
  const columnsCount = h('select', {}, ...['1', '2', '3'].map(n => option(n, n)));
  // Подсказки: в настройках хранится «выключено», поэтому поля обратные.
  const hints = {hide_advice: checkbox(t('Советовать, какой сервер включить')), hide_plans: checkbox(t('Писать в карточке тарифа, что работает (видно до покупки)')),
    hide_watch: checkbox(t('Уведомления «Мои сервисы»: сервис пропал или вернулся')), hide_table: checkbox(t('Таблица сервисов и серверов на широком экране'))};
  const lookStatus = statusLine();
  const lookSave = button(t('Сохранить'), null, 'btn');
  const lookCard = group(t('Вид для пользователя'), t('Если включены оба вида, пользователь переключается между ними.'),
    switches(modeChecks.services.wrap, modeChecks.servers.wrap), fields(field(t('Открывать первым'), firstMode), field(t('Серверы сервиса'), groupMode), field(t('Сервисов в ряду (бот)'), columnsCount)),
    switches(showNo.wrap, showUnknown.wrap), text('h3', t('Подсказки')), switches(...Object.values(hints).map(c => c.wrap)),
    muted(t('Чтобы уведомления приходили вовремя, проверяйте ноды раз в 1 день.')), lookStatus, h('div', {class: 'actions'}, lookSave));
  function showLook() {
    const v = saved.view, modes = v.modes || [];
    for (const [id, c] of Object.entries(modeChecks)) c.input.checked = modes.includes(id);
    firstMode.value = modes[0] || 'services';
    groupMode.value = v.group || 'country';
    columnsCount.value = String(v.columns || 2);
    showNo.input.checked = !v.hide_no;
    showUnknown.input.checked = !v.hide_unknown;
    for (const [key, c] of Object.entries(hints)) c.input.checked = !v[key];
  }

  // Кнопка, которая ведёт в раздел.
  // Подпись — текст btn.geocheck, savedLabel — какой её отдал сервер.
  const buttonLabel = h('input', {maxLength: 64});
  let savedLabel = null;
  const buttonIcon = h('input', {inputMode: 'numeric', maxLength: 32, placeholder: t('ID премиум-эмодзи')});
  const buttonStyle = h('select', {}, option('', t('Цвет Telegram')), option('primary', t('Синий')), option('success', t('Зелёный')), option('danger', t('Красный')));
  const buttonStatus = statusLine();
  const buttonSave = button(t('Сохранить'), null, 'btn');
  const buttonCard = group(t('Кнопка раздела'),
    t('Подпись общая для бота, мини-аппа и кабинета. Эмодзи в её начале — значок кнопки в меню мини-аппа и кабинета. Премиум-иконка и цвет видны только в боте.'),
    fields(field(t('Подпись и эмодзи'), buttonLabel), field(t('Премиум-иконка'), buttonIcon), field(t('Цвет'), buttonStyle)), buttonStatus, h('div', {class: 'actions'}, buttonSave));

  function showButton() {
    buttonIcon.value = saved.view.button_icon || '';
    buttonStyle.value = saved.view.button_style || '';
  }

  // Сервисы: порядок, свои названия, скрытые.
  const servicesBox = h('div', {class: 'list'});
  const servicesStatus = statusLine();
  const servicesSave = button(t('Сохранить'), null, 'btn');
  const servicesReset = button(t('Стандартные'), null, 'btn sec sm');
  const servicesCard = toolGroup(t('Сервисы'), t('Порядок и названия в виде «по сервисам». Название может начинаться с эмодзи, пустое поле — стандартное. Новые сервисы встают в конец.'),
    [servicesReset], servicesBox, servicesStatus, h('div', {class: 'actions'}, servicesSave));
  function showServices(services) {
    const own = new Map((saved.view.services || []).map(s => [s.id, s]));
    servicesBox.replaceChildren(...(services || []).map(s => {
      const c = checkbox(s.name, !own.get(s.id)?.hidden);
      const input = nameInput(s.name, own.get(s.id)?.name);
      const row = h('div', {class: 'geo-line'}, c.wrap, input);
      row.append(movers(row, s.name));
      row.read = () => {
        const name = cleanName(input);
        return {id: s.id, ...(name ? {name} : {}), ...(c.input.checked ? {} : {hidden: true})};
      };
      return row;
    }));
  }

  // Подборки: сервисы одной задачи, эмодзи названия — метка сервера.
  const maxSets = 8;
  const setsBox = h('div');
  const setsStatus = statusLine();
  const setsSave = button(t('Сохранить'), null, 'btn');
  const setsAdd = button(t('Добавить'), null, 'btn sec sm');
  const setsCard = toolGroup(t('Подборки'), t('Кнопка подборки показывает серверы, где работают все её сервисы. Эмодзи в начале названия — метка у таких серверов. Доступны сервисы, чей доступ проверяется.'),
    [setsAdd], setsBox, setsStatus, h('div', {class: 'actions'}, setsSave));
  let setChoices = {ids: [], names: {}, standard: {}};
  function setRow(s) {
    const standard = setChoices.standard[s.id] || '';
    const name = h('input', {class: 'geo-name', value: s.name || '', maxLength: 40, placeholder: standard || t('🎮 Игры'), 'aria-label': t('Название подборки')});
    const row = h('div', {class: 'geo-block'});
    const checks = setChoices.ids.map(id => [id, checkbox(setChoices.names[id] || id, s.services.includes(id))]);
    const count = h('span');
    const recount = () => { count.textContent = t('Сервисов: ') + checks.filter(([, c]) => c.input.checked).length; };
    const list = h('details', {class: 'geo-items'}, h('summary', {}, count), ...checks.map(([, c]) => h('div', {class: 'geo-line'}, c.wrap)));
    list.addEventListener('change', recount);
    recount();
    row.append(h('div', {class: 'geo-line'}, name, movers(row, s.name || standard || t('Новая подборка')), button(t('Удалить'), () => { row.remove(); setsAdd.disabled = false; }, 'btn sec sm')), list);
    row.read = () => {
      const own = cleanName(name);
      // Сервис, которого сейчас нет в списке, остаётся в подборке.
      const services = [...s.services.filter(id => !setChoices.ids.includes(id)), ...checks.filter(([, c]) => c.input.checked).map(([id]) => id)];
      return {id: s.id, ...(own ? {name: own} : {}), services};
    };
    row.unnamed = () => !cleanName(name) && !standard;
    return row;
  }
  function showSets(d) {
    setChoices = {ids: d.checkable || [], names: Object.fromEntries((d.services || []).map(s => [s.id, s.name])), standard: d.set_names || {}};
    setsBox.replaceChildren(...(saved.view.sets || []).map(setRow));
    setsAdd.disabled = setsBox.children.length >= maxSets;
  }
  setsAdd.onclick = () => {
    const used = [...setsBox.children].map(row => row.read().id);
    let n = 1;
    while (used.includes('s' + n)) n++;
    const row = setRow({id: 's' + n, services: []});
    setsBox.append(row);
    setsAdd.disabled = setsBox.children.length >= maxSets;
    row.querySelector('details').open = true;
    row.querySelector('input').focus();
  };

  // Тексты раздела.
  const textsList = h('div', {class: 'texts'});
  const textsPages = pager(() => loadGeoTexts());
  const textsCard = group(t('Тексты раздела'), t('Подпись кнопки, заголовки, строки и значки. Переменные указаны в фигурных скобках.'), textsList, textsPages.el);
  const textsSeq = sequence();
  async function loadGeoTexts() {
    const current = textsSeq(), page = textsPages.page;
    textsPages.busy();
    try {
      const d = await request('/api/admin/geocheck/texts?page=' + page);
      if (!current()) return;
      textsList.replaceChildren(...d.items.map(item => renderTextItem(item, d.language, async () => { await loadGeoTexts(); showPreview(); })));
      textsPages.show(page, d.total);
      const own = d.items.find(item => item.key === 'btn.geocheck');
      if (own) {
        savedLabel = {text: own.text, language: d.language};
        buttonLabel.value = own.text;
      }
    } catch (_) {
      if (!current()) return;
      textsList.textContent = t('Не удалось загрузить тексты.');
      textsPages.fail(page);
    }
  }

  // Предпросмотр: страница пользователя, у которого есть все серверы.
  const previewBox = h('div', {class: 'tg-preview', 'aria-live': 'polite'});
  const previewCard = toolGroup(t('Как у пользователя'), t('Сохранённые настройки на всех серверах панели.'), [button(t('Обновить'), () => showPreview(), 'btn sec sm')], previewBox);
  const previewSeq = sequence();
  async function showPreview() {
    const current = previewSeq();
    let d;
    try {
      d = await request('/api/admin/geocheck/preview', undefined, {background: true});
    } catch (_) {
      if (current()) previewBox.textContent = t('Предпросмотр недоступен: панель не ответила.');
      return;
    }
    if (!current()) return;
    const p = d.page, x = p.texts;
    const line = (name, note) => h('div', {class: 'row'}, h('span', {text: name}), note ? h('span', {class: 'muted', text: note}) : null);
    const country = c => (c ? c.flag + ' ' + c.name : '');
    const service = s => h('details', {class: 'group'}, text('summary', [[s.icon, s.name].filter(Boolean).join(' '), s.count].filter(Boolean).join(' · ')),
      s.advice ? text('p', s.advice) : null, ...s.groups.flatMap(g => [text('h3', g.title || country(g.country)), ...g.rows.map(r => line(r.name, [country(r.country), r.text].filter(Boolean).join(' · ')))]),
      s.groups.length ? null : muted(x.service_empty));
    const views = {
      services: () => [...(p.sets || []), ...p.services].map(service),
      servers: () => p.servers.map(s => h('details', {class: 'group'}, text('summary', [s.names.join(', '), s.marks].filter(Boolean).join(' · ')),
        ...(s.blocks || []).flatMap(b => [text('h3', b.title), ...b.rows.map(r => line([r.country?.flag, r.name].filter(Boolean).join(' '), r.text))]))),
    };
    previewBox.replaceChildren(h('div', {class: 'tg-buttons'}, h('span', {class: 'tg-btn geo-' + (d.style || 'plain'), text: d.button})), text('h3', x.title),
      ...(p.modes || []).flatMap(m => {
        const items = views[m]();
        return [h('div', {class: 'geo-mode', text: m === 'services' ? x.tab_services : x.tab_servers}), muted(m === 'services' ? x.hint_services : x.hint_servers),
          ...(items.length ? items : [muted(x.none)])];
      }));
    if (!(p.modes || []).length) previewBox.append(muted(t('Раздел не показывается: все блоки выключены.')));
  }

  // Блоки и строки.
  const blocksBox = h('div');
  const blocksStatus = statusLine();
  const blocksSave = button(t('Сохранить'), null, 'btn');
  const blocksCard = group(t('Что показывать'), t('Отмеченное видит пользователь, в этом же порядке. Внутри блока строкам можно дать свои названия. Новые проверки следующих версий ноды включаются сами.'),
    blocksBox, blocksStatus, h('div', {class: 'actions'}, blocksSave));
  let blockInputs = [];
  function showBlocks(catalog) {
    const place = b => (saved.blocks.includes(b.id) ? saved.blocks.indexOf(b.id) : saved.blocks.length);
    blockInputs = [];
    blocksBox.replaceChildren(...[...(catalog || [])].sort((a, b) => place(a) - place(b)).map(b => {
      const names = saved.view.names || {};
      const shown = checkbox(b.title, saved.blocks.includes(b.id));
      const items = b.items.map(it => {
        const key = b.id + ':' + it.id;
        return [key, checkbox(it.name, !saved.hidden.includes(key)), nameInput(it.name, names[key])];
      });
      const box = h('div', {class: 'geo-block'});
      blockInputs.push({id: b.id, box, on: shown.input, items});
      const head = h('div', {class: 'geo-line'}, shown.wrap, movers(box, b.title));
      box.append(head);
      // Единственная строка — это и есть блок.
      if (items.length < 2) return box;
      const count = h('span');
      const recount = () => { count.textContent = t('Строк: ') + items.filter(([, c]) => c.input.checked).length + ' / ' + items.length; };
      const list = h('details', {class: 'geo-items'}, h('summary', {}, count), ...items.map(([, c, name]) => h('div', {class: 'geo-line'}, c.wrap, name)));
      list.addEventListener('change', recount);
      shown.input.addEventListener('change', () => { list.hidden = !shown.input.checked; });
      list.hidden = !shown.input.checked;
      recount();
      box.append(list);
      return box;
    }));
  }

  // Ноды: ход проверки и чей результат показывается.
  const nodesBox = h('div');
  const nodesNote = h('p', {class: 'geo-error'});
  const nodesStatus = statusLine();
  const nodesSave = button(t('Сохранить'), null, 'btn');
  const nodesRun = button(t('Проверить сейчас'), null, 'btn sec sm');
  const nodesCard = toolGroup(t('Ноды'),
    t('Проверка идёт с самой ноды, мимо маршрутов Xray. Если трафик выходит через другую ноду (мост, каскад), выберите её — пользователь увидит её результат. Выхода нет в панели — выберите «Не показывать».'),
    [nodesRun], nodesNote, nodesBox, nodesStatus, h('div', {class: 'actions'}, nodesSave));
  let nodeRows = new Map();
  const label = n => (n.flag && !n.name.includes(n.flag) ? n.flag + ' ' : '') + n.name;
  function exitSelect(nodes, own, value, inherit) {
    const select = h('select', {}, inherit ? option('', t('Как у ноды')) : null, option(inherit ? 'self' : '', t('Эта нода')), option('hide', t('Не показывать')));
    for (const n of nodes) if (n.id !== own) select.append(option(n.id, label(n)));
    // Нода, удалённая в панели, остаётся в списке, чтобы её было видно.
    if (value && ![...select.options].some(o => o.value === value)) select.append(option(value, t('Нода удалена из панели')));
    select.value = value || '';
    return select;
  }
  function nodeState(n) {
    if (n.disabled) return ['mut', t('Выключена')];
    if (!n.needed) return ['mut', t('Не проверяется')];
    if (n.error) return ['bad', t('Сбой проверки')];
    return n.checked_at ? ['good', t('Проверена')] : ['warn', t('Ещё не проверена')];
  }
  // Состояние и отчёт меняются во время проверки, выбор выхода — нет.
  function showNodeState(row, n) {
    const [tone, state] = nodeState(n);
    row.pill.className = 'pill ' + tone;
    row.pill.textContent = state;
    row.when.textContent = n.checked_at ? t('Последний отчёт: ') + dateTime(n.checked_at) : '';
    row.error.textContent = n.error && !n.disabled ? n.error : '';
    row.report.hidden = !n.checked_at;
  }
  function showNodes(d) {
    nodeRows = new Map();
    const nodes = d.nodes || [];
    nodesBox.replaceChildren(...nodes.map(n => {
      const row = {pill: h('span'), when: muted(''), error: h('p', {class: 'geo-error'}), exits: []};
      row.report = button(t('Подробный отчёт'), () => showGeoReport(n.id, label(n), row.report), 'btn sec sm');
      const add = (key, title, inherit) => {
        const select = exitSelect(nodes, n.id, saved.exits[key], inherit);
        row.exits.push([key, select]);
        return field(title, select);
      };
      const selects = [add(n.id, t('Чей результат показывать'), false)];
      // У моста каждый инбаунд может выходить через свою ноду.
      if (n.inbounds.length > 1) for (const ib of n.inbounds) selects.push(add(n.id + '/' + ib.id, t('Инбаунд ') + ib.name, true));
      nodeRows.set(n.id, row);
      showNodeState(row, n);
      return h('div', {class: 'sub'}, h('div', {class: 'geo-node'}, text('h3', label(n)), row.pill), row.when, row.error, fields(...selects), h('div', {class: 'actions'}, row.report));
    }));
    if (!nodes.length && !d.nodes_error) nodesBox.append(muted(t('В панели нет нод.')));
  }
  function showRun(d) {
    nodesNote.textContent = [d.nodes_error ? t('Панель не отдала список нод: ') + d.nodes_error : '',
      (d.unlinked || []).length ? t('Не показываются: ') + d.unlinked.join(', ') + t('. Инбаунд включён на нескольких нодах, и непонятно, какая из них у хоста. Отметьте ноду у хоста в панели.') : ''].filter(Boolean).join(' ');
    nodesRun.disabled = !!d.running;
    nodesRun.textContent = !d.running ? t('Проверить сейчас') : d.total ? t('Проверка: ') + d.done + ' / ' + d.total : t('Проверка…');
  }

  // Пока ноды проверяются, состояние перечитывается само. После сохранения
  // проверка начинается не сразу, поэтому первый опрос идёт в любом случае.
  let watching = false;
  async function watch() {
    if (watching) return;
    watching = true;
    try {
      for (;;) {
        await new Promise(resolve => setTimeout(resolve, 3000));
        if (adminCurrentSection !== 'geocheck' || document.hidden) continue;
        const d = await request('/api/admin/geocheck', undefined, {background: true});
        for (const n of d.nodes || []) if (nodeRows.has(n.id)) showNodeState(nodeRows.get(n.id), n);
        showRun(d);
        if (!d.running) return;
      }
    } catch (_) {
      nodesRun.disabled = false;
      nodesRun.textContent = t('Проверить сейчас');
    } finally {
      watching = false;
    }
  }

  const geoSeq = sequence();
  const loadGeo = gatedLoad('loadGeo', async () => {
    const current = geoSeq();
    const d = await request('/api/admin/geocheck');
    if (!current()) return;
    keep(d);
    showSettings();
    showBlocks(d.catalog);
    showLook();
    showButton();
    showServices(d.services);
    showSets(d);
    showNodes(d);
    showRun(d);
    showPreview();
    loadGeoTexts();
    if (d.running) watch();
  });
  needsLoad('loadGeo', geoSave, blocksSave, lookSave, buttonSave, servicesSave, servicesReset, setsSave, setsAdd, nodesSave, nodesRun);

  geoSave.onclick = () => {
    if (!filledNumbers(days)) return;
    return saveThenReload({button: geoSave, status: geoStatus, save: () => post({enabled: enabled.input.checked, days: Number(days.value)}),
      reload: async () => { const d = await read(); showSettings(); showRun(d); watch(); }, fail: t('Не удалось сохранить. Период — от 1 до 90 дней.')});
  };
  blocksSave.onclick = () => {
    const order = [...blocksBox.children];
    const blocks = blockInputs.filter(b => b.on.checked).sort((a, b) => order.indexOf(a.box) - order.indexOf(b.box)).map(b => b.id);
    const shown = new Set(blockInputs.flatMap(b => b.items.map(([key]) => key)));
    // Скрытые строки, которых сейчас нет в списке, остаются скрытыми.
    const hidden = [...saved.hidden.filter(key => !shown.has(key)), ...blockInputs.flatMap(b => b.items.filter(([, c]) => !c.input.checked).map(([key]) => key))];
    const names = Object.fromEntries(Object.entries(saved.view.names || {}).filter(([key]) => !shown.has(key)));
    for (const b of blockInputs) for (const [key, , input] of b.items) if (cleanName(input)) names[key] = cleanName(input);
    return saveThenReload({button: blocksSave, status: blocksStatus, save: () => post({blocks, hidden, view: {...saved.view, names}}),
      reload: async () => { showBlocks((await read()).catalog); showPreview(); }, fail: t('Не удалось сохранить.')});
  };
  lookSave.onclick = () => {
    const modes = Object.keys(modeChecks).filter(id => modeChecks[id].input.checked).sort((a, b) => (b === firstMode.value) - (a === firstMode.value));
    if (!modes.length) {
      lookStatus.textContent = t('Включите хотя бы один вид.');
      return;
    }
    return saveThenReload({button: lookSave, status: lookStatus,
      save: () => postView({modes, group: groupMode.value, columns: Number(columnsCount.value), hide_no: !showNo.input.checked, hide_unknown: !showUnknown.input.checked,
        ...Object.fromEntries(Object.entries(hints).map(([key, c]) => [key, !c.input.checked]))}),
      reload: async () => { await read(); showLook(); showPreview(); }, fail: t('Не удалось сохранить.')});
  };
  buttonSave.onclick = () => saveThenReload({button: buttonSave, status: buttonStatus,
    save: async () => {
      const text = buttonLabel.value.trim();
      if (savedLabel && text !== savedLabel.text) {
        try {
          await changeText({key: 'btn.geocheck', language: savedLabel.language, action: text ? 'save' : 'reset', text, confirm_warnings: false});
        } catch (e) {
          uiAlert(e.message);
          throw e;
        }
      }
      try {
        await postView({button_icon: buttonIcon.value.trim(), button_style: buttonStyle.value});
      } catch (e) {
        if (e.data?.error === 'icon_rejected') uiAlert(t('Telegram не принял иконку: она работает, только если у владельца бота есть Premium.'));
        throw e;
      }
    },
    reload: async () => { await read(); showButton(); showPreview(); textsPages.page = 0; await loadGeoTexts(); }, fail: t('Не удалось сохранить.')});
  const saveServices = (button, services) => saveThenReload({button, status: servicesStatus, save: () => postView({services}),
    reload: async () => { showServices((await read()).services); showPreview(); }, fail: t('Не удалось сохранить.')});
  servicesSave.onclick = () => {
    const shown = [...servicesBox.children].map(row => row.read());
    // Сервис, которого сейчас нет в отчётах, остаётся с прежними настройками.
    return saveServices(servicesSave, [...shown, ...(saved.view.services || []).filter(s => !shown.some(x => x.id === s.id))]);
  };
  servicesReset.onclick = async () => {
    if (await uiConfirm(t('Вернуть стандартные порядок и названия сервисов и показать скрытые?'))) await saveServices(servicesReset, []);
  };
  setsSave.onclick = () => {
    const rows = [...setsBox.children];
    if (rows.some(row => row.unnamed())) {
      setsStatus.textContent = t('Назовите подборку.');
      return;
    }
    return saveThenReload({button: setsSave, status: setsStatus, save: () => postView({sets: rows.map(row => row.read())}),
      reload: async () => { showSets(await read()); showPreview(); }, fail: t('Не удалось сохранить.')});
  };
  nodesSave.onclick = () => {
    const exits = {};
    // Выход инбаунда, которого сейчас нет в списке, остаётся прежним.
    const shown = new Set([...nodeRows.values()].flatMap(row => row.exits.map(([key]) => key)));
    for (const [key, exit] of Object.entries(saved.exits)) if (!shown.has(key)) exits[key] = exit;
    for (const row of nodeRows.values()) for (const [key, select] of row.exits) if (select.value) exits[key] = select.value;
    return saveThenReload({button: nodesSave, status: nodesStatus, save: () => post({exits}),
      reload: async () => { const d = await read(); showNodes(d); showRun(d); watch(); }, fail: t('Не удалось сохранить.')});
  };
  nodesRun.onclick = async () => {
    nodesRun.disabled = true;
    nodesStatus.textContent = '';
    try {
      await request('/api/admin/geocheck/run', {});
      nodesRun.disabled = true;
      nodesRun.textContent = t('Проверка…');
      watch();
    } catch (_) {
      nodesRun.disabled = false;
      nodesStatus.textContent = t('Не удалось запустить проверку: панель недоступна.');
    }
  };
  const geoSection = section({id: 'geocheck', group: 'appearance', title: 'Геочек', icon: 'globe', cards: [columns([geoCard, lookCard, buttonCard, setsCard, servicesCard, blocksCard], [previewCard, nodesCard, textsCard])],
    load: () => loadGeo().catch(() => { geoStatus.textContent = t('Не удалось загрузить настройки.'); })});
  on('bot-language-changed', () => { if (geoSection.loaded) { loadGeoTexts(); showPreview(); } });
}
