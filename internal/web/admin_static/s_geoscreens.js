'use strict';
// Геочек, экраны раздела: какие виды включены и в каком порядке, редактор
// экрана «сервер — источник — страна» и его живой предпросмотр.

// Стрелки меняют строку местами с соседней; порядок сохраняется кнопкой.
function geoMovers(row, name, moved = () => {}) {
  const move = (glyph, label, go) => h('button', {type: 'button', class: 'btn sec sm', text: glyph, title: t(label), 'aria-label': t(label) + ': ' + name, onclick: event => {
    go();
    event.target.focus();
    moved();
  }});
  return h('span', {class: 'geo-move geo-order'}, move('↑', 'Вверх', () => row.previousElementSibling?.before(row)), move('↓', 'Вниз', () => row.nextElementSibling?.after(row)));
}
// Свободный код для новой подборки или экрана.
const geoFreeID = used => {
  let n = 1;
  while (used.includes('s' + n)) n++;
  return 's' + n;
};
const geoCleanName = input => input.value.trim().replace(/\s+/g, ' ');

// Ответ раздела: строка «название — что с ним» и группы таких строк.
const geoRow = (name, note) => h('div', {class: 'row'}, h('span', {text: name}), note ? h('span', {class: 'muted', text: note}) : null);
const geoGroups = groups => {
  const country = c => (c ? c.flag + ' ' + c.name : '');
  return groups.flatMap(g => [text('h3', g.title || country(g.country)), ...g.rows.map(r => geoRow(r.name, [country(r.country), r.text].filter(Boolean).join(' · ')))]);
};

// Экран конструктора вживую, на всех серверах панели. Настройки экрана приходят
// в load, выбор пользователя живёт здесь.
function geoFinder() {
  const el = h('div', {class: 'geo-find', 'aria-live': 'polite'});
  const next = sequence();
  let select = {};
  async function load(screen) {
    const current = next();
    let d;
    try {
      d = await request('/api/admin/geocheck/find', {screen, select: {server: '', source: '', country: '', ...select, screen: screen.id}}, {background: true});
    } catch (_) {
      if (current()) el.textContent = t('Предпросмотр недоступен: панель не ответила.');
      return;
    }
    if (!current()) return;
    select = Object.fromEntries(d.picks.map(p => [p.dim, p.value]));
    const focused = el.contains(document.activeElement) ? document.activeElement.dataset.dim : '';
    const picks = d.picks.map(p => {
      const input = h('select', {dataset: {dim: p.dim}}, option('', p.any), ...p.options.map(o => option(o.key, o.name)));
      input.value = p.value;
      input.onchange = () => {
        select[p.dim] = input.value;
        load(screen);
      };
      return field(p.title, input);
    });
    const notes = [d.checked, d.stale, d.advice].filter(Boolean).map(muted);
    el.replaceChildren(text('h3', [d.icon, d.name].filter(Boolean).join(' ')), picks.length ? fields(...picks) : '', ...notes, ...geoGroups(d.groups), d.note ? text('p', d.note) : '');
    if (focused) el.querySelector('[data-dim=' + focused + ']')?.focus();
  }
  return {el, load};
}

const geoScreensCard = (() => {
  const MAX = 12;
  const KINDS = [['', 'Сервисы и геобазы', 'На экране будет всё, что проверяется.'], ['service', 'Все сервисы', 'Spotify, ChatGPT, Netflix и другие. Новые добавятся сами.'],
    ['base', 'Все геобазы', 'Только страна по базам геолокации. Новые добавятся сами.']];
  const SHOWS = [['both', 'Доступ и страна', 'Пользователь увидит, работает ли сервис и какую страну он определяет.'], ['access', 'Только доступ', 'Пользователь увидит, работает ли сервис, без страны.'],
    ['country', 'Только страна', 'Пользователь увидит, какую страну определяет сервис или база.']];
  const ACCESS = [['', 'Любые', 'В ответе есть и серверы, где сервис недоступен.'], ['works', 'Где работает', 'Останутся серверы, где сервис работает, в том числе с ограничениями.'],
    ['full', 'Где работает без ограничений', 'Останутся только серверы, где сервис работает полностью.']];
  const GROUPS = [['source', 'По сервисам и базам', 'Заголовок — сервис или база, под ним серверы.'], ['server', 'По серверам', 'Заголовок — сервер, под ним сервисы и базы.'],
    ['country', 'По странам', 'Заголовок — страна, под ней серверы.']];
  const PICKS = {source: 'Сервис или база', country: 'Страна', server: 'Сервер'};

  const make = (id, own) => ({id, name: '', kind: '', sources: [], servers: [], countries: [], pick: [], show: 'both', access: '', group: 'source', ...own});
  const WORKS = {kind: 'service', pick: ['source'], access: 'works'};
  const COUNTRY = {kind: 'service', pick: ['source'], show: 'country', group: 'country'};
  const PRESETS = [['✅ Где работает сервис', WORKS], ['📍 Страна по сервису', COUNTRY], ['🗺 Страна по геобазе', {...COUNTRY, kind: 'base'}],
    ['🖥 Что на сервере', {pick: ['server'], group: 'server'}]];

  // Список с пояснением к выбранному.
  function choice(label, options) {
    const input = h('select', {}, ...options.map(([value, name]) => option(value, t(name))));
    const hint = h('small', {class: 'muted'});
    const explain = () => { hint.textContent = t(options.find(([value]) => value === input.value)[2]); };
    input.addEventListener('change', explain);
    const el = field(label, input);
    el.append(hint);
    return {el, get: () => input.value, set: value => {
      input.value = value;
      explain();
    }};
  }

  // Перечень с поиском. Отмеченное раньше, но пропавшее из списка, стоит первым:
  // его видно и можно снять.
  function checklist(title, hint, groups, changed) {
    const state = h('span');
    const query = h('input', {type: 'search', autocomplete: 'off', placeholder: t('Найти'), 'aria-label': title + ': ' + t('Найти')});
    const clear = button(t('Снять отметки'), null, 'btn sec sm');
    const box = h('div', {class: 'geo-options'});
    const none = muted(t('Ничего не найдено.'));
    const el = h('details', {class: 'group geo-list'}, h('summary', {}, h('span', {text: title}), state), muted(hint),
      h('div', {class: 'toolbar'}, h('label', {class: 'search'}, icon('search'), query), clear), box, none);
    let checks = [];
    const get = () => checks.filter(([, input]) => input.checked).map(([id]) => id);
    const count = () => {
      const n = get().length;
      state.textContent = n ? t('отмечено: ') + n : t('все');
      state.className = n ? 'pill acc' : 'pill';
      clear.disabled = !n;
    };
    const filter = () => {
      const words = query.value.trim().toLowerCase();
      for (const part of box.children) {
        const rows = [...part.querySelectorAll('.check')];
        for (const row of rows) row.hidden = !row.textContent.toLowerCase().includes(words);
        part.hidden = rows.every(row => row.hidden);
      }
      none.hidden = [...box.children].some(part => !part.hidden);
    };
    const set = ids => {
      const known = new Set(groups.flatMap(([, items]) => items.map(x => x.id)));
      const gone = ids.filter(id => !known.has(id)).map(id => ({id, name: '❔ ' + id}));
      checks = [];
      box.replaceChildren(...[[t('Сейчас нет в списке'), gone], ...groups].filter(([, items]) => items.length).map(([name, items]) => h('div', {role: 'group', 'aria-label': name || title}, name ? text('h4', name) : null,
        h('div', {class: 'checks'}, ...items.map(x => {
          const c = checkbox(x.name, ids.includes(x.id));
          checks.push([x.id, c.input]);
          return c.wrap;
        })))));
      count();
      filter();
    };
    query.oninput = filter;
    box.addEventListener('change', () => {
      count();
      changed();
    });
    clear.onclick = () => {
      set([]);
      changed();
      query.focus();
    };
    return {el, get, set};
  }

  // Что пользователь уточняет сам: отметки и порядок.
  function pickList(changed) {
    const el = h('div', {role: 'group', 'aria-label': t('Пользователь выбирает сам')});
    el.addEventListener('change', changed);
    const get = () => [...el.children].filter(row => row.input.checked).map(row => row.dim);
    const set = pick => el.replaceChildren(...[...pick, ...Object.keys(PICKS).filter(dim => !pick.includes(dim))].map(dim => {
      const c = checkbox(t(PICKS[dim]), pick.includes(dim));
      const row = Object.assign(h('div', {class: 'geo-line'}, c.wrap), {dim, input: c.input});
      row.append(geoMovers(row, t(PICKS[dim]), changed));
      return row;
    }));
    return {el, get, set};
  }

  // Настройки, при которых ответ выйдет не таким, как ждёт администратор.
  function doubts(s, sources) {
    const asked = s.sources.length ? sources.filter(x => s.sources.includes(x.id)) : s.kind === 'base' ? sources.filter(x => x.base) : [];
    const silent = asked.filter(x => !x.checks);
    const out = [];
    if ((s.show === 'access' || s.access) && silent.length) {
      if (silent.length === asked.length) out.push(t('Ответ будет пустым: у выбранных сервисов и баз проверяется только страна, а не доступ. Добавьте сервис с проверкой доступа или выберите «Доступ и страна» и «Любые».'));
      else out.push(t('Не попадут в ответ, потому что у них проверяется только страна: ') + silent.map(x => x.name).join(', ') + '.');
    }
    const lone = [['source', s.sources], ['server', s.servers], ['country', s.countries]].filter(([dim, list]) => list.length === 1 && s.pick.includes(dim));
    if (lone.length) out.push(t('Пользователь не увидит этот выбор, пока отмечен единственный вариант: ') + lone.map(([dim]) => t(PICKS[dim])).join(', ') + '.');
    if (!s.pick.length) out.push(t('Пользователь ничего не выбирает и сразу видит весь ответ. Если он выходит длинным, ограничьте экран сервисами или серверами.'));
    return out;
  }

  // Окно экрана. save(экран, показывать) возвращает true, когда всё записано.
  function openEditor({screen, shown, standard, title, data, save}) {
    let timer;
    const finder = geoFinder();
    const name = h('input', {maxLength: 40, placeholder: standard || t('🎬 Кино за рубежом')});
    const on = checkbox(t('Показывать пользователям'), shown);
    const notes = h('div', {class: 'notice', role: 'status'});
    const changed = () => {
      const s = read(), list = doubts(s, data.sources);
      kind.el.hidden = s.sources.length > 0;
      notes.hidden = !list.length;
      notes.replaceChildren(...list.map(v => text('p', v)));
      clearTimeout(timer);
      // Без названия экран не примут, а предпросмотр нужен и до него.
      timer = setTimeout(() => finder.load({...s, name: s.name || standard || t('Новый экран')}), 400);
    };
    const sources = checklist(t('Сервисы и геобазы'), t('На экране останется только отмеченное.'), [[t('Сервисы'), data.sources.filter(x => !x.base)], [t('Геобазы'), data.sources.filter(x => x.base)]], changed);
    const servers = checklist(t('Серверы'), t('Ответ будет только об отмеченных серверах.'), [['', data.hosts]], changed);
    const countries = checklist(t('Страны'), t('Останутся ответы, где сервис или база видят отмеченную страну.'), [['', data.countries]], changed);
    const kind = choice(t('Если ничего не отмечено, брать'), KINDS);
    const show = choice(t('Что в ответе'), SHOWS), access = choice(t('Какие серверы'), ACCESS), group = choice(t('Как разложить ответ'), GROUPS);
    const pick = pickList(changed);
    const controls = {kind, sources, servers, countries, pick, show, access, group};
    const read = () => ({id: screen.id, name: geoCleanName(name), ...Object.fromEntries(Object.entries(controls).map(([key, c]) => [key, c.get()]))});
    const fill = s => { for (const [key, c] of Object.entries(controls)) c.set(s[key]); };
    name.oninput = changed;
    for (const c of [kind, show, access, group]) c.el.addEventListener('change', changed);

    const presets = h('div', {class: 'actions'}, ...PRESETS.map(([label, own]) => button(t(label), () => {
      fill(make(screen.id, own));
      if (!standard && (!name.value.trim() || PRESETS.some(([other]) => t(other) === name.value))) name.value = t(label);
      changed();
    }, 'btn sec sm')));
    const form = h('div', {class: 'geo-form'}, h('div', {class: 'field'}, h('span', {class: 'field-label', text: t('Заготовки')}), presets, h('small', {class: 'muted', text: t('Заполняют настройки ниже, дальше их можно менять.')})),
      field(t('Название'), name, standard ? t('Пусто — стандартное. Может начинаться с эмодзи.') : t('Так экран называется у пользователя. Может начинаться с эмодзи.')), on.wrap,
      text('h3', t('Что на экране')), muted(t('Ничего не отмечено — берётся всё.')), sources.el, kind.el, servers.el, countries.el,
      text('h3', t('Ответ')), fields(show.el, access.el, group.el), notes,
      text('h3', t('Пользователь выбирает сам')), muted(t('Списки над ответом, в этом же порядке. Варианты в них сужаются по мере выбора.')), pick.el);
    const preview = h('div', {class: 'geo-side'}, h('div', {class: 'geo-screen-view'}, muted(t('Как у пользователя со всеми серверами. Списки работают.')), finder.el));

    const dialog = h('dialog', {class: 'plan-dlg geo-edit', 'aria-modal': 'true', 'aria-labelledby': 'geo-edit-title'});
    // На телефоне настройки и предпросмотр — две вкладки, на широком экране рядом.
    const tabs = h('div', {class: 'tabs', role: 'tablist'});
    const body = h('div', {class: 'plan-dlg-body'}, form, preview);
    const open = pane => {
      body.dataset.pane = pane;
      for (const tab of tabs.children) tab.setAttribute('aria-selected', String(tab.dataset.pane === pane));
      body.scrollTop = 0;
    };
    tabs.append(...[['form', t('Настройки')], ['side', t('Предпросмотр')]].map(([pane, label]) => h('button', {type: 'button', role: 'tab', class: 'tab', text: label, dataset: {pane}, onclick: () => open(pane)})));
    const snapshot = () => JSON.stringify([read(), on.input.checked]);
    const close = () => {
      clearTimeout(timer);
      dialog.close();
      dialog.remove();
    };
    const leave = async () => {
      if (snapshot() === initial || await uiConfirm(t('Изменения не сохранены. Закрыть окно?'), {ok: t('Закрыть'), danger: true})) close();
    };
    const done = button(t('Сохранить'), async () => {
      const s = read();
      if (!s.name && !standard) {
        open('form');
        name.focus();
        uiAlert(t('Назовите экран.'));
        return;
      }
      if (await save(s, on.input.checked, done)) close();
    }, 'btn');
    dialog.append(h('div', {class: 'plan-dlg-head'}, h('div', {class: 'plan-dlg-title'}, h('h2', {id: 'geo-edit-title', text: title})), closeButton(leave)), tabs, body,
      h('div', {class: 'plan-dlg-foot'}, h('span', {class: 'plan-dlg-status'}), button(t('Отмена'), leave, 'btn sec'), done));
    dialog.addEventListener('cancel', event => { event.preventDefault(); leave(); });
    dialog.addEventListener('click', event => { if (event.target === dialog) leave(); });
    name.value = screen.name;
    fill(screen);
    open('form');
    changed();
    const initial = snapshot();
    document.body.append(dialog);
    dialog.showModal();
  }

  // Карточка. current() — сохранённые настройки раздела, save(часть вида) пишет
  // их, reload() перечитывает раздел и зовёт show.
  return ({current, save, reload}) => {
    const modeNames = {services: t('По сервисам'), servers: t('По серверам')};
    const modeNotes = {services: t('сервис → страны и серверы'), servers: t('сервер → сервисы и страны')};
    let data = {sources: [], hosts: [], countries: [], standard: []};
    const standardName = id => data.standard.find(s => s.id === id)?.name || '';
    let screens = [], stored = '';
    const status = statusLine();
    const onBox = h('div', {class: 'geo-screens'}), offBox = h('div', {class: 'geo-screens off'});
    const offTitle = text('h3', t('Выключены'));
    const noBlocks = h('p', {class: 'notice', text: t('Часть видов не показывается: в карточке «Что показывать» для них нет включённых блоков.')});
    const full = muted(t('Больше экранов добавить нельзя: предел — ') + MAX + '.');
    const add = button(t('➕ Новый экран'), () => edit(make(freeID(), {kind: 'service', pick: ['source']}), true, t('Новый экран')), 'btn sec sm');
    const standard = button(t('Стандартные экраны'), null, 'btn sec sm');
    const cardSave = button(t('Сохранить'), null, 'btn');
    const el = toolGroup(t('Экраны раздела'), t('Пользователь переключается между включёнными, порядок тот же. Экран отвечает на свой вопрос: например, где работает Spotify или какую страну видит MaxMind.'),
      [standard, add], noBlocks, onBox, offTitle, offBox, full, status, h('div', {class: 'actions'}, cardSave));
    el.classList.add('geo-screens-card');

    const modes = () => [...onBox.children].map(row => row.mode);
    const title = id => modeNames[id] || screens.find(s => s.id === id)?.name || standardName(id) || id;
    const freeID = () => geoFreeID(screens.map(s => s.id));
    const about = s => {
      const word = (list, value) => t(list.find(([v]) => v === value)[1]);
      return [s.sources.length ? t('сервисов и баз: ') + s.sources.length : word(KINDS, s.kind), s.servers.length ? t('серверов: ') + s.servers.length : '',
        s.countries.length ? t('стран: ') + s.countries.length : '', word(SHOWS, s.show), s.access ? word(ACCESS, s.access) : ''].filter(Boolean).join(' · ');
    };
    const snapshot = () => JSON.stringify([modes(), screens]);
    // Состояние карточки после любой правки списка.
    function update() {
      const blocks = current().blocks, on = modes();
      noBlocks.hidden = !((on.includes('servers') && !blocks.length) || (on.includes('services') && !blocks.some(b => ['ai', 'access', 'services'].includes(b))));
      offTitle.hidden = !offBox.children.length;
      full.hidden = screens.length < MAX;
      for (const b of [add, ...el.querySelectorAll('[data-copy]')]) b.disabled = screens.length >= MAX;
      status.textContent = snapshot() === stored ? '' : t('Есть несохранённые изменения.');
    }
    // Последний включённый вид остаётся: без видов раздела нет.
    const last = row => {
      if (row.parentElement !== onBox || onBox.children.length > 1) return false;
      status.textContent = t('Хотя бы один вид должен быть включён. Весь раздел выключается в карточке «Геочек».');
      return true;
    };
    function row(id) {
      const s = screens.find(x => x.id === id), name = title(id);
      const c = checkbox(name, true);
      const el = Object.assign(h('div', {class: 'geo-line', dataset: {mode: id}}, c.wrap, h('span', {class: 'pill good geo-first', text: t('открывается первым')})), {mode: id});
      c.input.onchange = () => {
        if (!c.input.checked && last(el)) {
          c.input.checked = true;
          return;
        }
        (c.input.checked ? onBox : offBox).append(el);
        c.input.focus();
        update();
      };
      const act = (glyph, label, run, data) => h('button', {type: 'button', class: 'btn sec sm', title: t(label), 'aria-label': t(label) + ': ' + name, onclick: run, dataset: data}, icon(glyph));
      el.append(geoMovers(el, name, update));
      if (s) {
        el.append(h('span', {class: 'geo-move'}, h('button', {type: 'button', class: 'btn sec sm', text: t('Изменить'), 'aria-label': t('Изменить') + ': ' + name, dataset: {edit: ''}, onclick: () => edit(s, modes().includes(id), name)}),
          act('copy', 'Дублировать', () => edit({...s, id: freeID(), name: [...name].slice(0, 40 - t(' — копия').length).join('') + t(' — копия')}, true, t('Новый экран')), {copy: ''}),
          act('trash', 'Удалить', () => {
            if (last(el)) return;
            const near = el.nextElementSibling || el.previousElementSibling;
            el.remove();
            screens = screens.filter(x => x !== s);
            update();
            (near?.querySelector('input') || add).focus();
          })));
      }
      el.append(h('small', {class: 'muted', text: s ? about(s) : modeNotes[id]}));
      el.enable = on => { c.input.checked = on; };
      return el;
    }
    function render(on) {
      const off = [...Object.keys(modeNames), ...screens.map(s => s.id)].filter(id => !on.includes(id)).map(row);
      for (const x of off) x.enable(false);
      onBox.replaceChildren(...on.map(row));
      offBox.replaceChildren(...off);
    }
    function show(d) {
      const view = current().view;
      data = {sources: d.sources || [], hosts: d.hosts || [], countries: d.countries || [], standard: d.standard_screens || []};
      screens = (view.screens || []).map(s => make(s.id, s));
      render(view.modes || []);
      stored = snapshot();
      update();
    }
    const store = (button, part, options) => saveThenReload({button, save: () => save(part), reload, fail: t('Не удалось сохранить.'), ...options});
    // Окно пишет экран сразу, вместе с правками списка: это одна карточка.
    const edit = (screen, shown, heading) => openEditor({screen, shown, title: heading, data, standard: standardName(screen.id), save: async (s, on, button) => {
      const next = modes().filter(id => on || id !== s.id);
      if (on && !next.includes(s.id)) next.push(s.id);
      if (!next.length) {
        uiAlert(t('Хотя бы один вид должен быть включён. Весь раздел выключается в карточке «Геочек».'));
        return false;
      }
      const known = screens.some(x => x.id === s.id);
      const saved = await store(button, {modes: next, screens: known ? screens.map(x => (x.id === s.id ? s : x)) : [...screens, s]});
      if (saved) setTimeout(() => el.querySelector('[data-mode="' + s.id + '"] [data-edit]')?.focus());
      return saved;
    }});
    cardSave.onclick = () => store(cardSave, {modes: modes(), screens}, {status});
    standard.onclick = async () => {
      if (!await uiConfirm(t('Вернуть стандартные экраны? Свои экраны и правки стандартных будут удалены.'))) return;
      const next = data.standard.map(s => make(s.id, {...s, name: ''}));
      const on = modes().filter(id => modeNames[id] || next.some(s => s.id === id));
      await store(standard, {modes: on.length ? on : ['services'], screens: next}, {status});
    };
    return {el, show, update, buttons: [add, standard, cardSave]};
  };
})();
