// Общая часть двух дизайнов кабинета и мини-аппа (index.html и minimal.html).
// Сервер вставляет этот файл в страницу на место своей метки — отдельного
// запроса за ним нет. Здесь только функции, одинаковые в обоих дизайнах:
// правка делается один раз. Глобальные WEB, STATE, api и прочее объявляет
// основной скрипт страницы, функции обращаются к ним в момент вызова.

// Сторонний чат поддержки: только кабинет в браузере, скрипт ставится один раз.
var CHAT_ON=false;
function mountChat(src){
  if(CHAT_ON||!WEB||!src||!/^https:\/\//i.test(src))return;
  CHAT_ON=true;
  var s=document.createElement('script');s.src=src;s.async=true;document.body.appendChild(s);
}
function guestChat(){api('/api/cabinet/config').then(function(c){mountChat(c.chat_src);},function(){});}
// Параметры ссылки, по которой открыли кабинет: ?promo=, ?plan=, ?ref=, ?inv=
// или ?start=. Работают как /start в чате, их можно сочетать. Хранятся одной
// строкой через перевод строки.
function startParams(){
  var out=[];
  try{var q=new URLSearchParams(location.search);
    ['ref','inv','promo','plan'].forEach(function(k){var v=q.get(k);if(v)out.push(k+'_'+v);});
    var s=q.get('start');if(s)out.push(s);
  }catch(e){}
  // Разделитель — перевод строки: в коде промокода бывает что угодно, кроме
  // пробельных символов.
  return out.map(function(t){return t.replace(/\s/g,'').slice(0,64);}).filter(Boolean).join('\n');
}
// На сервер при входе уходит одно: приглашение в закрытый бот или
// пригласивший друг.
function serverStart(s){
  var t=String(s||'').split('\n');
  return t.filter(function(x){return x.indexOf('inv_')===0;})[0]||t.filter(function(x){return x.indexOf('ref_')===0;})[0]||'';
}
function setDesk(){DESK=!!(DESKMQ&&DESKMQ.matches);try{document.body.classList.toggle('desk',DESK);}catch(e){}}
function avaHTML(ini){return AVA&&AVA_ID&&AVA_ID===avaID()?'<img src="'+AVA+'" alt="">':esc(ini);}
function loadAva(){
  var id=avaID();
  if(!TOKEN||id<=0||AVA_ID===id)return;
  AVA_ID=id;if(AVA){try{URL.revokeObjectURL(AVA);}catch(e){}AVA='';}
  fetch('/api/miniapp/avatar',{headers:{'Authorization':'Bearer '+TOKEN}}).then(function(r){return r.ok?r.blob():null;}).then(function(b){
    if(!b||AVA_ID!==id||!window.URL)return;
    AVA=URL.createObjectURL(b);
    Array.prototype.forEach.call(document.querySelectorAll('[data-ava]'),function(e){e.innerHTML='<img src="'+AVA+'" alt="">';});
  }).catch(function(){});
}
/* Ссылки приходят с сервера, но часть — из конфига страницы подписки: исполняемые схемы не открываем. */
function safeURL(u){return !/^\s*(javascript|data|vbscript|file):/i.test(String(u||''));}
// Ссылку со своей схемой (appone://…) встроенный браузер Telegram не открывает,
// а tg.openLink берёт только http(s). В мини-аппе такие ссылки идут через
// страницу сервера (via): Telegram открывает её во внешнем браузере, а она —
// приложение. В браузере (кабинет) ссылка открывается напрямую.
function openApp(u,via){
  if(!u||!safeURL(u))return;
  if(!WEB&&via&&tg&&tg.openLink){try{tg.openLink(new URL(via,location.href).href);return;}catch(e){}}
  if(/^https?:\/\//i.test(u)){openL(u);return;}
  try{window.location.href=u;}catch(e){}
}
// Переходник живёт сутки от загрузки экрана «Подключить»; экран, открытый
// дольше половины этого срока, при возврате в мини-апп перезапрашивается.
function connectStale(at){return !WEB&&!!at&&Date.now()-at>12*3600*1000;}
function onAppReturn(fn){
  document.addEventListener('visibilitychange',function(){if(!document.hidden)fn();});
  try{if(tg&&tg.onEvent)tg.onEvent('activated',fn);}catch(e){}
}
// Флаг страны картинкой: Windows флаги-эмодзи не рисует.
function flagHTML(code){return /^[a-z]{2}$/.test(String(code||''))?'<img class="flag" loading="lazy" alt="" src="/flags/'+code+'.svg" onerror="this.remove()">':'';}
// Название сервера: флаги внутри него — тоже картинками.
function serverHTML(name){
  return esc(name).replace(/[\u{1F1E6}-\u{1F1FF}]{2}/gu,function(f){
    var code='';Array.from(f).forEach(function(c){code+=String.fromCharCode(97+c.codePointAt(0)-0x1F1E6);});
    return flagHTML(code);
  });
}
// Экран «Сервисы и страны»: выбранный сервер или сервис, а без выбора —
// единственный.
function geoServer(list,id){
  var s=null;(list||[]).forEach(function(x){if(x.id===id)s=x;});
  return s||((list||[]).length===1?list[0]:null);
}
// Вид раздела: названный, а если он выключен — первый из включённых.
function geoMode(r,mode){var m=geoTabs(r);return m.indexOf(mode)>=0?mode:(m[0]||'servers');}
// Таблица — ещё один вид, только на широком экране.
function geoTabs(r){var m=((r&&r.modes)||[]).slice();if(DESK&&r&&r.table)m.push('table');return m;}
function geoTabName(m,x){return m==='services'?x.tab_services:m==='table'?x.tab_table:x.tab_servers;}
function geoHint(r,x,mode){return mode==='services'?x.hint_services:mode==='table'?x.hint_table:[x.hint_servers,r.marks].filter(Boolean).join(' ');}
// Выбранные сервис или подборка: списки у них разные, а экран один.
function geoPicked(r,list,mode,id){return geoServer(mode==='services'?(r.sets||[]).concat(list):list,id);}
function geoTableHTML(t){
  var h='<div class="geot"><table><thead><tr><th></th>'+t.servers.map(function(n){return '<th scope="col">'+serverHTML(n)+'</th>';}).join('')+'</tr></thead><tbody>';
  t.rows.forEach(function(r){
    h+='<tr><th scope="row">'+(r.icon?esc(r.icon)+' ':'')+esc(r.name)+'</th>';
    r.cells.forEach(function(c){
      var tip=[c.text,c.country&&c.country.name].filter(Boolean).join(' · ');
      h+='<td title="'+esc(tip)+'" aria-label="'+esc(tip)+'">'+(c.icon?'<span>'+esc(c.icon)+'</span> ':'')+flagHTML(c.country&&c.country.code)+'</td>';
    });
    h+='</tr>';
  });
  return h+'</tbody></table></div>';
}
// Кнопка «Сообщать об изменениях»: у подборок и сервисов без проверки её нет.
function geoWatchHTML(s,x){
  if(s.watch===undefined)return '';
  return '<button class="btn sec" style="margin-top:14px" onclick="geoWatchFlip(\''+jsq(s.id)+'\',this)">'+esc(s.watch?x.watch_off:x.watch_on)+'</button>';
}
async function geoWatchSet(r,id){
  var s=geoServer(r.services,id),a=await post('/api/miniapp/geocheck/watch',{service:id,on:!s.watch});
  if(!a.ok)throw new Error(a.error||'');
  s.watch=!s.watch;
}
// Кнопка раздела: эмодзи из своей подписи встаёт на место стандартного значка.
function geoMenuIcon(){var i=STATE.sub&&STATE.sub.geo_icon;return i?'<span class="gi">'+esc(i)+'</span>':IC.globe;}
function geoLabel(){return (STATE.sub&&STATE.sub.geo_label)||'';}
// Заголовок группы серверов у сервиса и страна строки там, где группа — не страна.
function geoGroupHTML(g){return g.country?flagHTML(g.country.code)+esc(g.country.name):esc(g.title);}
function geoRowCountry(r){return r.country?flagHTML(r.country.code)+esc(r.country.name)+(r.tone==='warn'?' · '+esc(r.text):''):'';}
function geoGrouped(b){return b.id==='services'||b.id==='geoip';}
function isTgLink(u){return /^(https:\/\/t\.me\/|tg:\/\/)/i.test(String(u||''));}
function planTitle(p){return (p.icon?p.icon+' ':'')+(p.name||p.code);}
function daysLeft(ts){var d=Math.ceil((ts*1000-Date.now())/86400000);return d>0?d:0;}
function payTabDrop(w){try{if(w&&!w.closed)w.close();}catch(e){}}
function legalDocs(){return (STATE.menu&&STATE.menu.legal)||[];}
// tgNonce — пара verifier/nonce: nonce уходит в Telegram и попадает в токен,
// verifier — только на наш сервер. Без verifier перехваченный токен не годится.
function tgNonce(){
  try{
    if(!(window.crypto&&crypto.subtle&&crypto.getRandomValues&&window.TextEncoder))return Promise.resolve({v:'',n:''});
    var b=new Uint8Array(32);crypto.getRandomValues(b);
    var v=btoa(String.fromCharCode.apply(null,b)).replace(/\+/g,'-').replace(/\//g,'_').replace(/=+$/,'');
    return crypto.subtle.digest('SHA-256',new TextEncoder().encode(v)).then(function(h){
      return {v:v,n:Array.prototype.map.call(new Uint8Array(h),function(x){return ('0'+x.toString(16)).slice(-2);}).join('')};
    },function(){return {v:'',n:''};});
  }catch(e){return Promise.resolve({v:'',n:''});}
}

// Значение внутри onclick="…('значение')": экранируются и HTML, и строка JS,
// включая переводы строк — иначе обработчик кнопки ломается.
function jsq(s){return String(s==null?'':s).replace(/\\/g,'\\\\').replace(/'/g,"\\'").replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/\n/g,'\\n').replace(/\r/g,'\\r');}
// Копирование без Clipboard API (старые WebView).
function fallbackCopy(t){try{var ta=document.createElement('textarea');ta.value=t;ta.setAttribute('readonly','');ta.style.position='fixed';ta.style.left='-9999px';document.body.appendChild(ta);ta.select();ta.setSelectionRange(0,String(t).length);var ok=document.execCommand('copy');document.body.removeChild(ta);return ok;}catch(e){return false;}}
async function post(path,body){return api(path,{method:'POST',body:JSON.stringify(body||{})});}
function mkErr(st,m){var e=new Error(m||('HTTP '+st));e.status=st;return e;}
// true — ссылку открыл сам Telegram.
function openSmart(u){if(isTgLink(u)&&tg&&tg.openTelegramLink){try{tg.openTelegramLink(u);return true;}catch(e){}}openL(u);return false;}
