'use strict';
// Геочек: что пользователь видит о своих серверах в «Сервисы и страны».

{
  // Настройки, какими их отдал сервер: карточка сохраняет свою часть, а
  // остальное шлёт прежним — несохранённое в соседних карточках не пишется.
  let saved = {enabled: false, days: 7, blocks: [], hidden: [], exits: {}};
  const post = part => request('/api/admin/geocheck', {enabled: saved.enabled, days: saved.days, blocks: saved.blocks, hidden: saved.hidden, exits: saved.exits, ...part});
  const keep = d => { saved = {enabled: !!d.enabled, days: d.days, blocks: d.blocks || [], hidden: d.hidden || [], exits: d.exits || {}}; };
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

  // Блоки и строки.
  const blocksBox = h('div');
  const blocksStatus = statusLine();
  const blocksSave = button(t('Сохранить'), null, 'btn');
  const blocksCard = group(t('Что показывать'), t('Отмеченное видит пользователь. Новые проверки следующих версий ноды включаются сами.'),
    blocksBox, blocksStatus, h('div', {class: 'actions'}, blocksSave));
  let blockInputs = [];
  function showBlocks(catalog) {
    blockInputs = [];
    blocksBox.replaceChildren(...(catalog || []).map(b => {
      const shown = checkbox(b.title, saved.blocks.includes(b.id));
      const items = b.items.map(it => {
        const key = b.id + ':' + it.id;
        return [key, checkbox(it.name, !saved.hidden.includes(key))];
      });
      blockInputs.push({id: b.id, on: shown.input, items});
      // Единственная строка — это и есть блок.
      if (items.length < 2) return h('div', {}, shown.wrap);
      const count = h('span');
      const recount = () => { count.textContent = t('Строк: ') + items.filter(([, c]) => c.input.checked).length + ' / ' + items.length; };
      const list = h('details', {class: 'geo-items'}, h('summary', {}, count), h('div', {class: 'checks'}, ...items.map(([, c]) => c.wrap)));
      list.addEventListener('change', recount);
      shown.input.addEventListener('change', () => { list.hidden = !shown.input.checked; });
      list.hidden = !shown.input.checked;
      recount();
      return h('div', {}, shown.wrap, list);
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
    row.report.hidden = !(n.report || []).length;
    row.lines.replaceChildren(...(n.report || []).map(b => h('div', {class: 'sub'}, text('h3', b.title), ...b.lines.map(line => text('p', line)))));
  }
  function showNodes(d) {
    nodeRows = new Map();
    const nodes = d.nodes || [];
    nodesBox.replaceChildren(...nodes.map(n => {
      const row = {pill: h('span'), when: muted(''), error: h('p', {class: 'geo-error'}), lines: h('div'), exits: []};
      row.report = h('details', {}, text('summary', t('Отчёт ноды')), row.lines);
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
      return h('div', {class: 'sub'}, h('div', {class: 'geo-node'}, text('h3', label(n)), row.pill), row.when, row.error, fields(...selects), row.report);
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
    showNodes(d);
    showRun(d);
    if (d.running) watch();
  });
  needsLoad('loadGeo', geoSave, blocksSave, nodesSave, nodesRun);

  geoSave.onclick = () => {
    if (!filledNumbers(days)) return;
    return saveThenReload({button: geoSave, status: geoStatus, save: () => post({enabled: enabled.input.checked, days: Number(days.value)}),
      reload: async () => { const d = await read(); showSettings(); showRun(d); watch(); }, fail: t('Не удалось сохранить. Период — от 1 до 90 дней.')});
  };
  blocksSave.onclick = () => {
    const blocks = blockInputs.filter(b => b.on.checked).map(b => b.id);
    const shown = new Set(blockInputs.flatMap(b => b.items.map(([key]) => key)));
    // Скрытые строки, которых сейчас нет в списке, остаются скрытыми.
    const hidden = [...saved.hidden.filter(key => !shown.has(key)), ...blockInputs.flatMap(b => b.items.filter(([, c]) => !c.input.checked).map(([key]) => key))];
    return saveThenReload({button: blocksSave, status: blocksStatus, save: () => post({blocks, hidden}),
      reload: async () => { showBlocks((await read()).catalog); }, fail: t('Не удалось сохранить.')});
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
  section({id: 'geocheck', group: 'appearance', title: 'Геочек', icon: 'globe', cards: [columns([geoCard, blocksCard], [nodesCard])],
    load: () => loadGeo().catch(() => { geoStatus.textContent = t('Не удалось загрузить настройки.'); })});
}
