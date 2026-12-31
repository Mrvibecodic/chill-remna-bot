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
// Раздел «Сервисы и страны»: ответ сервера, который сейчас на экране. find —
// экраны конструктора по id: dto — показанный ответ, n — номер последнего
// запроса, busy — он ещё идёт, error — почему показать нечего.
var GEO=null;
// Выбранный сервер или сервис, а без выбора — единственный.
function geoServer(list,id){
  var s=null;(list||[]).forEach(function(x){if(x.id===id)s=x;});
  return s||((list||[]).length===1?list[0]:null);
}
// Вид раздела: названный, а если он выключен — первый из включённых.
function geoMode(mode){var m=geoTabs();return m.indexOf(mode)>=0?mode:(m[0]||'servers');}
// Таблица — ещё один вид, только на широком экране.
function geoTabs(){var m=((GEO&&GEO.modes)||[]).slice();if(DESK&&GEO&&GEO.table)m.push('table');return m;}
function geoScreen(mode){return ((GEO&&GEO.screens)||[]).filter(function(s){return s.id===mode;})[0];}
function geoTabName(m,x){
  var s=geoScreen(m);
  if(s)return (s.icon?s.icon+' ':'')+s.name;
  return m==='services'?x.tab_services:m==='table'?x.tab_table:x.tab_servers;
}
function geoTabsHTML(x,mode){
  var tabs=geoTabs();
  if(tabs.length<2)return '';
  return '<div class="gtabs">'+tabs.map(function(m){return '<button class="gtab'+(m===mode?' on" aria-current="true':'')+'" onclick="geoSwitch(\''+jsq(m)+'\')">'+esc(geoTabName(m,x))+'</button>';}).join('')+'</div>';
}
// Экран встал на место: открытая вкладка видна в ряду, конструктор — с ответом.
function geoReady(mode){
  var t=document.querySelector('.gtab.on');
  if(t)t.parentNode.scrollLeft=t.offsetLeft-(t.parentNode.clientWidth-t.offsetWidth)/2;
  if(geoScreen(mode))geoFindShow(mode);
}
// Вкладки перерисованы вместе с экраном — фокус возвращается на открытую.
function geoTabFocus(){var t=document.querySelector('.gtab.on');if(t)t.focus({preventScroll:true});}
// У экрана конструктора подсказки нет: его название уже на вкладке, а без
// вкладок оно стоит на месте подсказки.
function geoHint(x,mode){
  if(geoScreen(mode))return geoTabs().length>1?'':geoTabName(mode,x);
  return mode==='services'?x.hint_services:mode==='table'?x.hint_table:[x.hint_servers,GEO.marks].filter(Boolean).join(' ');
}
// Выбранные сервис или подборка: списки у них разные, а экран один.
function geoPicked(list,mode,id){return geoServer(mode==='services'?(GEO.sets||[]).concat(list):list,id);}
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
// За чем человек следит, знает только GEO.watch: кнопка у сервиса, кнопка на
// экране конструктора и «Мои сервисы» показывают его. Нет источника в списке —
// следить за ним нельзя.
function geoWatchOf(id){return ((GEO&&GEO.watch)||[]).filter(function(w){return w.id===id;})[0];}
function geoWatchCount(){return ((GEO&&GEO.watch)||[]).filter(function(w){return w.on;}).length;}
function geoWatchHTML(id,x){
  var w=geoWatchOf(id);
  return w?'<button class="btn sec" style="margin-top:14px" data-watch="'+esc(id)+'" onclick="geoWatchFlip(\''+jsq(id)+'\')">'+esc(w.on?x.watch_off:x.watch_on)+'</button>':'';
}
function geoWatchList(x){
  if(!GEO.watch||!GEO.watch.length)return '';
  return '<details class="gwatch"'+(GEO.watchOpen?' open':'')+' ontoggle="GEO.watchOpen=this.open"><summary><span>'+esc(x.watch_title)+'</span><b id="gwatched">'+geoWatchCount()+'</b></summary><div class="hint">'+esc(x.watch_hint)+'</div>'+
    GEO.watch.map(function(w){return '<label><span>'+(w.icon?'<span class="gi">'+esc(w.icon)+'</span> ':'')+esc(w.name)+'</span><input type="checkbox" role="switch" class="switch" data-watch="'+esc(w.id)+'"'+(w.on?' checked':'')+' onchange="geoWatchFlip(\''+jsq(w.id)+'\')"></label>';}).join('')+'</details>';
}
function geoWatchDraw(){
  Array.prototype.forEach.call(document.querySelectorAll('[data-watch]'),function(e){
    var w=geoWatchOf(e.getAttribute('data-watch'));
    if(!w)return;
    if(e.type==='checkbox')e.checked=w.on;else e.textContent=w.on?GEO.texts.watch_off:GEO.texts.watch_on;
  });
  var n=document.getElementById('gwatched');if(n)n.textContent=geoWatchCount();
}
// Отметка меняется сразу, при ошибке возвращается. Нажатия во время запроса не
// теряются: следом уходит последнее.
async function geoWatchFlip(id){
  var w=geoWatchOf(id);
  haptic('tap');w.on=!w.on;geoWatchDraw();
  if(w.busy)return;
  w.busy=true;
  var saved=!w.on;
  while(w.on!==saved){
    var on=w.on;
    try{var a=await post('/api/miniapp/geocheck/watch',{service:id,on:on});if(!a.ok)throw new Error(a.error||'');saved=on;}
    catch(e){w.on=saved;geoFail(e);}
  }
  w.busy=false;geoWatchDraw();
}
// Экран конструктора: выборы и под ними (на широком экране — рядом) ответ.
// Выборы не перерисовываются, а обновляются на месте: иначе терялся бы фокус и
// закрывался открытый список. Диктору читается только итог, а не все строки.
function geoPicksHTML(reset){
  return '<div class="gfind"><div id="gpicks"></div><div class="gfoot" hidden><span class="hint" id="gchecked"></span><button id="greset" hidden onclick="geoPickReset()">'+esc(reset)+'</button></div></div>';
}
function geoAnswerHTML(id){return '<div id="gans" tabindex="-1" data-screen="'+esc(id)+'"></div><div id="gsay" class="sr" role="status" aria-live="polite"></div>';}
function geoAnswerBox(id){var e=document.getElementById('gans');return e&&e.getAttribute('data-screen')===id?e:null;}
function geoFindShow(id){
  GEO.find=GEO.find||{};
  var f=GEO.find[id]=GEO.find[id]||{n:0};
  if(f.dto||f.busy)geoFindDraw(id);else geoFindAsk(id,{});
}
async function geoFindAsk(id,sel){
  var r=GEO,f=r.find[id],n=++f.n,failed=null,box=geoAnswerBox(id);
  f.busy=true;
  if(f.dto)box.setAttribute('aria-busy','true');else geoFindDraw(id);
  try{
    var d=await api('/api/miniapp/geocheck/find?'+new URLSearchParams(Object.assign({screen:id},sel)));
    if(n===f.n)f.dto=d;
  }catch(e){failed=e;}
  // Ответ на прежний выбор не показывается.
  if(n!==f.n)return;
  f.busy=false;f.error=failed?geoErr(failed):'';
  if(GEO!==r||!geoAnswerBox(id))return;
  geoFindDraw(id);
  if(failed&&f.dto)geoFail(failed);
}
function geoFindDraw(id){
  var f=GEO.find[id],d=f.dto,box=geoAnswerBox(id);
  box.setAttribute('aria-busy',String(!!f.busy));
  if(!d){box.innerHTML=f.busy?'<div class="sk" style="height:180px;margin-top:14px"></div>':geoNote(f.error);return;}
  var had=document.getElementById('gpicks').contains(document.activeElement);
  geoPicksDraw(d.picks);
  // Выбор, в котором стоял фокус, исчез: в нём остался один вариант.
  if(had&&!document.getElementById('gpicks').contains(document.activeElement))box.focus({preventScroll:true});
  document.getElementById('gchecked').textContent=d.checked||'';
  var reset=document.getElementById('greset');
  reset.hidden=!d.picks.some(function(p){return p.value;});
  reset.parentNode.hidden=reset.hidden&&!d.checked;
  box.innerHTML=geoTips(d)+geoGroups(d.groups,true)+(d.note?geoNote(d.note):'')+geoWatchHTML(d.source,GEO.texts);
  document.getElementById('gsay').textContent=d.groups.slice(0,5).map(function(g){return (g.country?g.country.name:g.title)+' — '+g.rows.length;}).concat(d.note||[]).join(', ');
}
function geoPickSelects(){return Array.prototype.slice.call(document.querySelectorAll('#gpicks select'));}
function geoPicksDraw(picks){
  var box=document.getElementById('gpicks');
  geoPickSelects().forEach(function(s){if(!picks.some(function(p){return p.dim===s.name;}))s.parentNode.remove();});
  picks.forEach(function(p,i){
    var id='gp-'+p.dim,s=document.getElementById(id);
    if(!s){
      var row=document.createElement('div');row.className='gpick';
      row.innerHTML='<label for="'+esc(id)+'">'+esc(p.title)+'</label><select class="field" id="'+esc(id)+'" name="'+esc(p.dim)+'" onchange="geoPickSend()"></select>';
      box.insertBefore(row,box.children[i]||null);s=row.lastChild;
    }
    var opts=[{key:'',name:p.any}].concat(p.options).map(function(o){return '<option value="'+esc(o.key)+'">'+esc(o.name)+'</option>';}).join('');
    if(s.innerHTML!==opts)s.innerHTML=opts;
    s.value=p.value;s.classList.toggle('on',!!p.value);
  });
}
function geoPickSend(){
  haptic('tap');
  var sel={};
  geoPickSelects().forEach(function(s){sel[s.name]=s.value;s.classList.toggle('on',!!s.value);});
  geoFindAsk(document.getElementById('gans').getAttribute('data-screen'),sel);
}
function geoPickReset(){
  geoPickSelects().forEach(function(s){s.value='';});
  document.getElementById('gans').focus({preventScroll:true});
  geoPickSend();
}
// Кнопка раздела: эмодзи из своей подписи встаёт на место стандартного значка.
function geoMenuIcon(){var i=STATE.sub&&STATE.sub.geo_icon;return i?'<span class="gi">'+esc(i)+'</span>':IC.globe;}
function geoLabel(){return (STATE.sub&&STATE.sub.geo_label)||'';}
// Заголовок группы и страна строки там, где группа — не страна. Рядом со страной
// ответ назван словом: цвета мало. У сервиса (full не задан) о нём уже говорит
// заголовок группы, кроме ограничений.
function geoGroupHTML(g){return g.country?flagHTML(g.country.code)+esc(g.country.name):serverHTML(g.title);}
function geoRowCountry(r,full){
  var word=full||r.tone==='warn'?r.text:'';
  return r.country?flagHTML(r.country.code)+esc(r.country.name)+(word?' · '+esc(word):''):'';
}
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
