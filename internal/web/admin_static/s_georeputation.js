'use strict';
// Геочек, карточка «Репутация IP»: риск адреса каждой ноды, что изменилось с
// прошлой проверки и история. От показа раздела пользователям не зависит.

const geoReputationCard = (() => {
  const LEVELS = {high: ['bad', 'высокий'], medium: ['warn', 'средний'], low: ['good', 'низкий']};
  // Отбор по уровню нужен, когда ноды не видны все сразу.
  const FILTER_FROM = 6;
  const PAGE = 10;
  const level = id => t(LEVELS[id][1]);

  // Без уровня — базы об адресе не ответили.
  const riskPill = (p, words) => h('span', {class: 'pill ' + (LEVELS[p.level]?.[0] || 'mut'), text: p.level ? words + ' · ' + level(p.level) : t('Риск неизвестен')});
  function trend(p) {
    const delta = p.was ? p.risk - p.was.risk : 0;
    if (!delta) return null;
    return h('span', {class: 'geo-trend ' + (delta > 0 ? 'bad-text' : 'good-text')}, h('span', {'aria-hidden': 'true', text: (delta > 0 ? '▲ +' : '▼ −') + Math.abs(delta)}),
      h('span', {class: 'geo-sr', text: (delta > 0 ? t('Риск вырос на ') : t('Риск снизился на ')) + Math.abs(delta)}));
  }
  // Стало хуже: выше риск или новые отметки адреса.
  const worse = p => !!p.was && (p.risk > p.was.risk || p.was.added.length > 0);
  // Что изменилось с прошлой проверки, строками.
  function changes(p) {
    const w = p.was;
    const lines = !w ? [] : [w.level !== p.level ? t('Уровень риска: был ') + level(w.level) + t(' → стал ') + level(p.level) : '',
      w.added.length ? t('Новые отметки: ') + w.added.join(', ') : '', w.removed.length ? t('Отметки сняты: ') + w.removed.join(', ') : '',
      w.ip !== p.ip ? t('Сменился IP: ') + w.ip + ' → ' + p.ip : '', w.type !== p.type ? t('Сменился тип адреса: ') + w.type + ' → ' + p.type : ''].filter(Boolean);
    return lines.length ? h('ul', {class: 'geo-changes'}, ...lines.map(v => text('li', v))) : null;
  }
  const about = p => muted([p.ip, p.type ? t('тип: ') + p.type : '', p.flags.length ? t('отметки: ') + p.flags.join(', ') : ''].filter(Boolean).join(' · '));

  // Риск по времени: линия и точка на каждую проверку. Значения — в подсказке
  // и в списке проверок под графиком.
  function chart(points) {
    const old = points.filter(p => p.level).reverse(), times = old.map(p => new Date(p.checked_at).getTime());
    const from = times[0], span = times[times.length - 1] - from || 1;
    const x = i => 2 + (times[i] - from) / span * 96, y = i => 100 - old[i].risk;
    const svg = (tag, attrs, ...children) => {
      const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
      for (const [key, value] of Object.entries(attrs)) e.setAttribute(key, value);
      e.append(...children);
      return e;
    };
    const dots = old.map((p, i) => svg('circle', {cx: x(i) + '%', cy: y(i) + '%', r: 5, class: LEVELS[p.level][0]}));
    const tip = h('div', {class: 'chart-tip', hidden: true});
    const plot = h('div', {class: 'chart-plot geo-risk'}, ...[100, 50, 0].map(v => h('div', {class: 'chart-line', style: {bottom: v + '%'}}, h('span', {text: String(v)}))),
      h('div', {class: 'geo-risk-area'}, svg('svg', {role: 'img', 'aria-label': t('Риск по проверкам, из 100: ') + old.map(p => p.risk).join(', ')},
        ...old.slice(1).map((_, i) => svg('line', {x1: x(i) + '%', y1: y(i) + '%', x2: x(i + 1) + '%', y2: y(i + 1) + '%'})), ...dots), tip));
    const area = plot.lastElementChild;
    area.onpointermove = area.onpointerdown = event => {
      const r = area.getBoundingClientRect(), at = (event.clientX - r.left) / r.width * 100;
      const near = old.reduce((best, _, i) => (Math.abs(x(i) - at) < Math.abs(x(best) - at) ? i : best), 0);
      dots.forEach((dot, i) => dot.classList.toggle('on', i === near));
      tip.replaceChildren(h('b', {text: old[near].risk + t(' из 100') + ' · ' + level(old[near].level)}), h('span', {text: dateTime(old[near].checked_at)}));
      tip.hidden = false;
      tip.style.left = x(near) + '%';
      tip.style.transform = 'translateX(' + (x(near) < 20 ? 0 : x(near) > 80 ? -100 : -50) + '%)';
    };
    area.onpointerleave = () => {
      tip.hidden = true;
      for (const dot of dots) dot.classList.remove('on');
    };
    return h('div', {class: 'chart'}, plot, h('div', {class: 'geo-risk-dates', 'aria-hidden': 'true'}, ...[old[0], old[old.length - 1]].map(p => h('span', {text: dateOnly(p.checked_at)}))));
  }
  function check(p) {
    const own = changes(p);
    return h('li', {}, h('div', {class: 'geo-node'}, text('b', dateTime(p.checked_at)), riskPill(p, p.risk), trend(p)), about(p), own,
      p.changes.length ? h('div', {}, muted(t('Сервисы и базы:')), h('ul', {class: 'geo-changes'}, ...p.changes.map(c => h('li', {}, h('b', {text: c.source}), ': ' + c.was + ' → ' + c.now)))) : null,
      own || p.was || p.changes.length ? null : muted(t('Без изменений.')));
  }
  function history(points, open) {
    const el = h('details', {class: 'geo-history'}, text('summary', t('История, проверок: ') + points.length));
    // История строится при раскрытии: нод и проверок бывает много.
    const build = () => {
      if (!el.open || el.children.length > 1) return;
      const list = h('ol', {class: 'geo-checks'});
      const more = button(t('Показать ещё'), null, 'btn sec sm');
      more.onclick = () => {
        const at = list.children.length;
        list.append(...points.slice(at, at + PAGE).map(check));
        more.hidden = list.children.length >= points.length;
      };
      more.onclick();
      el.append(points.filter(p => p.level).length > 1 ? chart(points) : muted(t('График появится после второй проверки.')), list, more);
    };
    el.addEventListener('toggle', build);
    el.open = open;
    return el;
  }

  return () => {
    const box = h('div', {class: 'geo-reputation', 'aria-live': 'polite'});
    const counts = h('div', {class: 'seg geo-levels', role: 'radiogroup', 'aria-label': t('Показать ноды')});
    const el = toolGroup(t('Репутация IP'), t('Насколько подозрительным базы считают адрес каждой ноды: чем выше риск, тем чаще сервисы отказывают или просят капчу. Карточка видна всегда. Пока раздел выключен, сам бот ноды не проверяет — только по кнопке «Проверить сейчас».'),
      [button(t('Обновить'), () => load(), 'btn sec sm')], counts, box);
    const next = sequence();
    let nodes = [], filter = '';

    function draw() {
      const opened = new Set([...box.children].filter(x => x.querySelector('details')?.open).map(x => x.dataset.node));
      const has = id => (!id ? nodes : id === 'worse' ? nodes.filter(n => worse(n.points[0])) : nodes.filter(n => n.points[0].level === id));
      const kinds = [['', 'Все'], ['worse', 'Стало хуже'], ['high', 'Высокий'], ['medium', 'Средний'], ['low', 'Низкий']].filter(([id]) => !id || has(id).length);
      if (!kinds.some(([id]) => id === filter)) filter = '';
      counts.hidden = nodes.length < FILTER_FROM;
      if (counts.hidden) filter = '';
      counts.replaceChildren(...kinds.map(([id, label]) => h('button', {type: 'button', role: 'radio', 'aria-checked': String(id === filter), dataset: {level: id}, onclick: () => {
        filter = id;
        draw();
        counts.querySelector('[data-level="' + id + '"]').focus();
      }}, text('span', t(label)), ' ', h('span', {class: 'n', text: String(has(id).length)}))));
      box.replaceChildren(...has(filter).map(n => {
        const p = n.points[0];
        const head = h('div', {class: 'geo-node'}, text('h3', n.name), riskPill(p, t('Риск ') + p.risk + t(' из 100')), trend(p));
        return h('div', {class: 'sub', dataset: {node: n.uuid}}, head, about(p), changes(p), muted(t('Проверена: ') + dateTime(p.checked_at)), history(n.points, opened.has(n.uuid)));
      }));
      if (!nodes.length) box.replaceChildren(muted(t('Данных пока нет: они появятся после проверки нод. Запустить её можно кнопкой «Проверить сейчас» в карточке «Ноды».')));
    }
    async function load() {
      const current = next();
      try {
        const d = await request('/api/admin/geocheck/reputation', undefined, {background: true});
        if (!current()) return;
        const order = n => (worse(n.points[0]) ? 1000 : 0) + n.points[0].risk;
        nodes = [...(d.nodes || [])].sort((a, b) => order(b) - order(a) || a.name.localeCompare(b.name));
        draw();
      } catch (_) {
        if (current()) box.textContent = t('Не удалось загрузить репутацию адресов.');
      }
    }
    return {el, load};
  };
})();
