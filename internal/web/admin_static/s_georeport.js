'use strict';
// Окно отчёта ноды: полный отчёт утилиты geocheck и вид, в котором его получает
// пользователь. Отчёт приходит из сети ноды, поэтому всё выводится текстом, а
// части, которых в нём нет, просто не показываются.

const showGeoReport = (() => {
  const TONES = {available: 'good', reachable: 'good', yes: 'good', ok: 'good', direct: 'good', peered: 'good',
    restricted: 'warn', transit: 'warn', detour: 'warn', altered: 'warn', portal: 'warn', warn: 'warn',
    blocked: 'bad', no: 'bad', error: 'mut', unreachable: 'bad', intercepted: 'bad', alert: 'bad'};
  const WORDS = {available: 'работает', reachable: 'отвечает', restricted: 'с ограничениями', blocked: 'недоступно', error: 'не проверено', yes: 'да', no: 'нет',
    ok: 'в порядке', direct: 'напрямую', peered: 'через пиринг', transit: 'через транзит', detour: 'в обход', intercepted: 'перехват', unreachable: 'нет ответа',
    portal: 'портал', altered: 'ответ изменён', unknown: 'неясно',
    alert: 'важно', warn: 'внимание', info: 'сведения'};
  const pill = (state, tone) => h('span', {class: 'pill ' + (tone || TONES[state] || 'mut'), text: WORDS[state] ? t(WORDS[state]) : String(state || '—')});
  const list = value => (Array.isArray(value) ? value : []);
  const ms = value => (value > 0 ? (value < 10 ? Number(value.toFixed(1)) : Math.round(value)).toLocaleString(adminLocale) + t(' мс') : '');
  // Потери в отчёте — доля от 0 до 1.
  const percent = share => Math.round((share || 0) * 100) + '%';
  const join = (...parts) => parts.filter(Boolean).join(' · ');
  const names = new Intl.DisplayNames([adminLocale], {type: 'region', fallback: 'none'});
  // Код страны — с флагом и названием.
  function country(code) {
    const c = String(code || '').toUpperCase();
    if (!/^[A-Z]{2}$/.test(c)) return c;
    let name = '';
    try { name = names.of(c) || ''; } catch (_) { /* код не из списка стран */ }
    return String.fromCodePoint(...[...c].map(x => 0x1F1E6 + x.charCodeAt(0) - 65)) + ' ' + (name || c);
  }
  const block = (title, ...children) => (children.flat().some(Boolean) ? h('div', {class: 'sub'}, text('h3', title), ...children) : null);
  const facts = pairs => {
    const rows = pairs.filter(([, value]) => value !== undefined && value !== null && value !== '');
    return rows.length ? h('dl', {class: 'geo-facts'}, ...rows.map(([name, value]) => h('div', {}, text('dt', name), text('dd', String(value))))) : null;
  };
  const line = (name, note, state) => h('div', {class: 'row'}, h('div', {class: 'row-main'}, text('b', name), note ? h('span', {class: 'muted', text: note}) : null), state);
  const table = (head, rows) => (rows.length ? h('div', {class: 'geo-table'}, h('table', {},
    h('thead', {}, h('tr', {}, ...head.map(v => h('th', {text: v})))),
    h('tbody', {}, ...rows.map(cells => h('tr', {}, ...cells.map(v => h('td', {text: v}))))))) : null);

  function address(d) {
    const id = d.identity || {}, r = d.reputation || {}, via = d.transport || {};
    const flags = [['proxy', 'прокси'], ['vpn', 'VPN'], ['tor', 'Tor'], ['hosting', 'хостинг'], ['scraper', 'сбор данных'], ['compromised', 'взломан'], ['anonymous', 'анонимный']]
      .filter(([key]) => r[key]).map(([, name]) => t(name));
    return block(t('Адрес ноды'), facts([
      ['IPv4', id.ipv4], ['IPv6', id.ipv6], [t('Сеть (AS)'), join(id.asn ? 'AS' + id.asn : '', id.as_name)], [t('Организация'), id.org],
      [t('Страна сети'), country(id.as_country)], [t('Провайдер'), r.provider], [t('Диапазон'), r.range], [t('Имя хоста'), r.hostname],
      [t('Город'), join(r.city, r.region, country(r.country_code) || r.country)], [t('Тип адреса'), r.type],
      [t('Риск'), r.error || !d.reputation ? '' : (r.risk || 0) + ' / 100' + (r.confidence ? ' · ' + t('уверенность ') + r.confidence + '%' : '')],
      [t('Признаки'), r.error || !d.reputation ? '' : flags.join(', ') || t('нет')], [t('Оператор'), r.operator],
      [t('Устройств на адресе'), r.devices_on_address], [t('Устройств в подсети'), r.devices_in_subnet],
      [t('В базе с'), r.first_seen], [t('Последняя отметка'), r.last_seen], [t('Репутация не проверена'), r.error],
      [t('Сетевой интерфейс'), via.interface], [t('Прокси'), via.proxy], ['DNS', via.resolver]]));
  }
  const findings = d => block(t('Замечания'), ...list(d.findings).map(f => line(f.title || f.id, f.detail, pill(f.severity))));
  function consensus(d) {
    const rows = [['IPv4', 'ipv4'], ['IPv6', 'ipv6']].flatMap(([name, key]) => list(d.consensus?.[key])
      .map(c => [name, country(c.code), c.count + ' / ' + c.total, Math.round(c.percent) + '%']));
    return block(t('Какую страну видит большинство'), table([t('Протокол'), t('Страна'), t('Проверок'), t('Доля')], rows));
  }
  const access = d => block(t('Доступность сервисов'), ...list(d.stash_checks)
    .map(x => line(x.name || x.id, join(country(x.region), x.detail, ms(x.rtt_ms), x.error), pill(x.state))));
  const ai = d => block(t('API ИИ-сервисов'), ...list(d.ai_endpoints)
    .map(x => line(x.name || x.id, join(x.vendor !== x.name ? x.vendor : '', x.http_status ? 'HTTP ' + x.http_status : '', x.detail, ms(x.rtt_ms), x.error), pill(x.state))));
  // Ответ проверки: страна, «да/нет» или текст ошибки.
  function answer(v) {
    if (!v) return '—';
    if (v.value) return WORDS[v.value] ? t(WORDS[v.value]) : country(v.value);
    return v.error || '—';
  }
  const geo = (d, key, title) => block(title, table([t('Сервис'), 'IPv4', 'IPv6'], list(d.geo?.[key]).map(x => [x.name || x.id, answer(x.ipv4), answer(x.ipv6)])));
  const online = d => block(t('Проверки подключения систем'), ...list(d.connectivity_checks?.endpoints)
    .map(x => line(x.name || x.id, join(x.status ? 'HTTP ' + x.status : '', x.detail, ms(x.rtt_ms), x.error), pill(x.verdict))));
  function paths(d) {
    const c = d.connectivity;
    if (!c) return null;
    return block(t('Маршруты до сервисов'), facts([[t('Оценка'), c.score ? c.score + ' / 100' : ''], [t('Задержка до ближайшего узла'), ms(c.latency_floor_ms)], [t('Подсказка'), c.hint]]),
      ...list(c.targets).map(x => {
        const loss = x.loss > 0 ? t('потери ') + percent(x.loss) : '';
        const head = line(x.name || x.id, join(ms(x.rtt_ms), x.jitter_ms > 0 ? t('разброс ') + ms(x.jitter_ms) : '', loss, x.dest_as_name, x.resolved, ...list(x.notes), x.error), pill(x.verdict));
        const hops = list(x.hops);
        if (!hops.length) return head;
        return h('div', {}, head, h('details', {}, text('summary', t('Узлов: ') + hops.length),
          table(['#', t('Узел'), t('Сеть (AS)'), t('Задержка'), t('Потери')], hops.map(p => [String(p.ttl), p.host || p.addr || '*',
            join(p.asn ? 'AS' + p.asn : '', p.as_name), ms(p.avg_ms) || '—', percent(p.loss)]))));
      }));
  }

  function full(r) {
    const d = r.detail;
    if (!d) return [muted(t('Подробностей у этого отчёта нет. Запустите проверку ещё раз.'))];
    const parts = [address(d), findings(d), consensus(d), access(d), ai(d), geo(d, 'services', t('Страна по мнению сервисов')),
      geo(d, 'geoip', t('Базы геолокации')), geo(d, 'cdn', t('Ближайшие серверы CDN')), online(d), paths(d)].filter(Boolean);
    return parts.length ? parts : [muted(t('В отчёте нет данных.'))];
  }
  function asUser(r) {
    if (!r.hosts.length) return [muted(t('Этот отчёт пользователям не показывается: ни один сервер не выходит через эту ноду.'))];
    return [muted(t('Так выглядит карточка сервера с сохранёнными настройками показа.')), h('div', {class: 'sub'}, h('h3', {text: r.hosts.join(', ')})),
      ...(r.user.length ? r.user.map(b => h('div', {class: 'sub'}, text('h3', b.title), ...b.lines.map(v => text('p', v)))) : [muted(t('Все блоки выключены в «Что показывать».'))])];
  }

  function show(name, r) {
    const dialog = h('dialog', {class: 'plan-dlg geo-dlg', 'aria-modal': 'true', 'aria-labelledby': 'geo-dlg-title'});
    const close = () => { dialog.close(); dialog.remove(); };
    const body = h('div', {class: 'plan-dlg-body'});
    const tabs = h('div', {class: 'tabs', role: 'tablist'});
    const panes = [[t('Подробно'), full(r)], [t('Как у пользователя'), asUser(r)]].map(([label, content], i) => {
      const pane = h('div', {role: 'tabpanel', 'aria-label': label, hidden: i > 0}, ...content);
      const tab = h('button', {type: 'button', role: 'tab', class: 'tab', text: label, 'aria-selected': String(i === 0), onclick: () => {
        for (const p of panes) {
          p.pane.hidden = p.pane !== pane;
          p.tab.setAttribute('aria-selected', String(p.pane === pane));
        }
        body.scrollTop = 0;
      }});
      tabs.append(tab);
      body.append(pane);
      return {pane, tab};
    });
    const took = r.detail?.duration_ms ? t('заняло ') + Math.round(r.detail.duration_ms / 1000) + t(' с') : '';
    dialog.append(h('div', {class: 'plan-dlg-head'}, h('div', {class: 'plan-dlg-title'}, h('h2', {id: 'geo-dlg-title', text: name}),
      muted(join(dateTime(r.checked_at), took, r.detail?.tool ? 'geocheck ' + r.detail.tool : ''))), closeButton(close)), tabs, body);
    if (r.detail) dialog.append(h('div', {class: 'plan-dlg-foot'}, button(t('Скачать JSON'), () => saveBlob(new Blob([JSON.stringify(r.detail, null, 2)], {type: 'application/json'}), 'geocheck.json'), 'btn sec sm')));
    dialog.addEventListener('cancel', event => { event.preventDefault(); close(); });
    dialog.addEventListener('click', event => { if (event.target === dialog) close(); });
    document.body.append(dialog);
    dialog.showModal();
  }

  return async (node, name, opener) => {
    opener.disabled = true;
    try {
      show(name, await request('/api/admin/geocheck/nodes/' + encodeURIComponent(node)));
    } catch (_) {
      uiAlert(t('Не удалось загрузить отчёт ноды.'));
    } finally {
      opener.disabled = false;
    }
  };
})();
