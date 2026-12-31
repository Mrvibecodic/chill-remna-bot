'use strict';
// Журнал администратора: действия словами. Действие в вебе — маршрут без
// «POST /api/admin/», в Telegram — данные кнопки (usr:blockbot) или вид ввода
// (input:bcast). Полноту проверяет TestAdminAuditLabelsComplete.

// [раздел, что сделано, действия].
const AUDIT_ACTIONS = [
  ['Пользователи', 'блокировка или разблокировка', 'users/{id}/access'],
  ['Пользователи', 'заблокирован', 'usr:blockbot usr:blocksub usr:blockboth'],
  ['Пользователи', 'разблокирован', 'usr:unblockbot usr:unblocksub usr:unblockboth'],
  ['Пользователи', 'удалён', 'users/{id}/delete usr:delfull usr:delbot'],
  ['Пользователи', 'выдана подписка', 'users/{id}/grant/commit usr:grok input:grant_days'],
  ['Пользователи', 'проверены условия выдачи', 'users/{id}/grant/preview'],
  ['Пользователи', 'сокращён срок', 'users/{id}/expiry'],
  ['Пользователи', 'добавлены дни', 'users/{id}/extend'],
  ['Пользователи', 'изменён лимит трафика', 'users/{id}/traffic-limit'],
  ['Пользователи', 'сброшен трафик', 'users/{id}/traffic-reset'],
  ['Пользователи', 'изменён лимит устройств', 'users/{id}/device-limit'],
  ['Пользователи', 'отключены устройства', 'users/{id}/devices/reset'],
  ['Пользователи', 'изменены сквады', 'users/{id}/squads users/{id}/external-squad'],
  ['Пользователи', 'отправлено сообщение', 'users/{id}/message'],
  ['Пользователи', 'изменён баланс', 'users/{id}/balance'],
  ['Пользователи', 'выгружен список', 'users/export'],
  ['Пользователи', 'изменён допуск к тарифу', 'users/{id}/plan-access usr:pg'],
  ['Пользователи', 'привязан аккаунт панели', 'users/{id}/link input:link_panel'],
  ['Пользователи', 'отвязан аккаунт панели', 'users/{id}/unlink usr:unlinkok'],
  ['Пользователи', 'изменён доступ к ручным платежам', 'users/{id}/p2p usr:p2pon usr:p2poff'],
  ['Пользователи', 'решение о доступе в кабинет', 'users/{id}/cabinet'],
  ['Заявки на доступ', 'решение по заявке', 'access-requests/decide adm:uok adm:uno adm:wok adm:wno'],
  ['Режим доступа', 'изменены настройки', 'access-mode access-mode/ref acc:mode acc:close acc:ref'],
  ['Белый список', 'изменён список', 'users/{id}/whitelist whitelist/add whitelist/{id}/remove usr:wlon usr:wloff usr:wldel input:wl_add'],
  ['Белый список', 'список очищен', 'whitelist/clear usr:wlclearok'],
  ['Список блокировок', 'загружен файл', 'blocklist/import input:blocklist'],
  ['Список блокировок', 'список очищен', 'blocklist/clear acc:blclearok'],
  ['Приглашения', 'создано', 'invites input:inv_days input:inv_uses'],
  ['Приглашения', 'отозвано или удалено', 'invites/{code}/revoke invites/{code}/delete acc:revoke acc:del'],

  ['Ручные платежи', 'платёж подтверждён', 'p2p/{id}/approve adm:pok'],
  ['Ручные платежи', 'платёж отклонён', 'p2p/{id}/reject adm:pno input:p2p_reject'],
  ['Ручные платежи', 'изменена сумма', 'p2p/{id}/amount input:p2p_amt'],
  ['Ручные платежи', 'изменены настройки', 'p2p/settings adm:toggle adm:rotate adm:openall input:cards input:p2p_cur'],
  ['Платежи', 'повторно отправлено подтверждение', 'payments/{id}/resend-receipt pay:noticeok'],
  ['Платежи', 'повторно отправлены данные подписки', 'payments/{id}/resend-subscription'],
  ['Платежи', 'скачан журнал', 'payment-log/export payment-log/errors/export'],
  ['Платежи', 'возврат Stars', 'stars/refunds star:refund'],
  ['Тарифы', 'создан тариф', 'plans pln:newk pln:dup'],
  ['Тарифы', 'удалён тариф', 'plans/{code}/delete pln:delyes'],
  ['Тарифы', 'импорт', 'plans/import/preview plans/import/commit pln:impok'],
  ['Тарифы', 'изменён порядок', 'plans/{code}/move pln:up pln:down'],
  ['Тарифы', 'включён или выключен', 'plans/{code}/enabled pln:toggle'],
  ['Тарифы', 'изменены название и описание', 'plans/{code}/text input:plan_name input:plan_desc input:plan_icon'],
  ['Тарифы', 'изменены цены и лимиты', 'plans/{code}/pricing plans/{code}/traffic plans/base/quick pln:pkxy pln:sts pln:tcl pln:rft plq:i plq:e plq:a input:price input:starprice ' +
    'input:baseprice input:ykprice input:traffic_gb input:device_per input:device_limit input:currency input:plan_t_price input:plan_t_stars input:plan_t_gb input:plan_t_refgb ' +
    'input:plan_pk_add input:plan_pk_gb input:plan_pk_price input:plan_pk_stars input:plan_q_price input:plan_q_traffic input:plan_q_hwid input:plan_traffic_gb'],
  ['Тарифы', 'изменён доступ', 'plans/{code}/access plans/{code}/access/link pln:avm pln:avmc pln:avlx pln:avrkc input:plan_access'],
  ['Тарифы', 'изменены сквады', 'plans/{code}/squads pln:sqc sqd:int sqd:ext'],
  ['Тарифы', 'изменена доп-подписка', 'plans/{code}/addsub pln:asm pln:asqc pln:asrs input:plan_addsub_name input:plan_addsub_desc input:plan_addsub_gb'],
  ['Пробный период', 'изменены настройки', 'trial trial/quick trial/squads trial:toggle trial:allowbuy trial:email trial:addsub trial:resettoggle trial:hwidset trial:setstrat trial:intsq trial:extsq ' +
    'input:trial_days input:trial_gb input:trial_hwid input:trial_reset_pct input:trial_reset_max input:trial_q_days input:trial_q_gb input:trial_q_hwid'],
  ['Грейс', 'изменены настройки', 'grace grace:toggle grace:exit grace:hwidset grace:setstrat grace:intsq grace:extsq input:grace_days input:grace_gb input:grace_hwid'],
  ['Допподписка', 'изменены настройки', 'addsub addsub:toggle addsub:int input:addsub_gb input:addsub_name input:addsub_desc'],
  ['Допподписка', 'синхронизация', 'addsub/sync addsub:sync addsub:sync_result'],
  ['Способы оплаты', 'изменены настройки', 'gateways/{kind} gateways/heleket/probe stars tribute/links yoomoney yoomoney/auth-url yoomoney/verify star:toggle yk:toggle yk:auto cb:toggle pl:toggle ' +
    'pl:method hl:toggle ym:toggle ym:paytype trb:toggle trb:ps trb:rm trb:fgy input:cb_token input:cb_asset input:hl_merchant input:hl_key input:hl_tocur input:hl_subtract input:hl_lifetime ' +
    'input:hl_return input:pl_merchant input:pl_secret input:pl_return input:yk_shop input:yk_secret input:yk_return input:yk_autodays input:yk_cur input:ym_receiver input:ym_secret ' +
    'input:ym_client input:ym_csecret input:ym_token input:ym_return input:trb_key input:trb_url input:trb_plid input:trb_plurl'],
  ['Доступность оплаты', 'изменены настройки', 'pay-access pacc:t'],
  ['Кошелёк', 'изменены настройки', 'wallet wal:topup wal:forecast'],
  ['Мой налог', 'изменены настройки', 'moynalog mn:toggle input:mn_login input:mn_pass input:mn_name'],

  ['Промокоды', 'создан или обновлён', 'promos input:promo_create'],
  ['Промокоды', 'включён или отключён', 'promos/disabled pr:on pr:off'],
  ['Промокоды', 'удалён', 'promos/delete pr:del'],
  ['Рассылка', 'предварительный просмотр', 'broadcast/preview input:bcast'],
  ['Рассылка', 'тестовая отправка', 'broadcast/test'],
  ['Рассылка', 'запущена', 'broadcast/start bc:send'],
  ['Рассылка', 'остановлена', 'broadcast/stop bc:stop'],
  ['Рассылка', 'завершена', 'bc:result'],
  ['Рефералы', 'изменены настройки', 'referral ref:toggle ref:kind ref:when ref:ikind input:ref_value input:ref_invitee_value input:ref_percent'],
  ['Напоминания', 'изменены настройки', 'reminders ntf:trial ntf:sub ntf:w input:ntf_trial_days'],

  ['Оформление', 'изменены настройки', 'web-ui web-ui/logo/{variant} wui:design wui:theme wui:best wui:logodel wui:logoddel wui:logoreset input:logo input:wui_name input:wui_accent input:wui_logourl input:wui_logodurl'],
  ['Оформление', 'изменён язык бота', 'bot-language botlang:ru botlang:en'],
  ['Тексты', 'изменён текст', 'texts tx:ok tx:ry tx:hdy tx:kp tx:ray tx:t input:text'],
  ['Приветствие', 'изменено', 'welcome welcome/image input:welcome'],
  ['Кнопки меню', 'изменены', 'menu-buttons mbt:top mbt:delok mbt:k mbt:a mbt:s mbt:h mbt:r mbt:up mbt:dn input:mbt_new_url input:mbt_text input:mbt_url input:mbt_icon'],
  ['Баннеры', 'изменены', 'banners/{key}/image banners/{key}/reset sec:reset input:banner'],
  ['Emoji', 'изменены', 'emojis input:emoji'],
  ['Контакты', 'изменены', 'contacts ctc:clear input:ctc_group input:ctc_support'],
  ['Геочек', 'изменены настройки', 'geocheck gadm:toggle gadm:b gadm:i gadm:set gadm:group gadm:cols gadm:hide gadm:style gadm:bu gadm:bd ' +
    'gadm:svh gadm:svt gadm:svu gadm:svd gadm:svr gadm:stt gadm:stx gadm:strst gadm:scf gadm:scu gadm:scd gadm:scs gadm:sca gadm:scg gadm:scp gadm:sck gadm:sct gadm:scc gadm:scx gadm:scrst input:geo_days input:geo_name input:geo_icon'],
  ['Геочек', 'запущена проверка нод', 'geocheck/run gadm:run'],
  ['Устройства', 'изменены настройки', 'devices devadm:list devadm:platform devadm:model devadm:ua devadm:hwid devadm:dates'],
  ['Правовые тексты', 'изменены', 'legal leg:menu leg:buy leg:start leg:pay input:leg_terms_text input:leg_terms_url input:leg_privacy_text input:leg_privacy_url'],
  ['Правовые тексты', 'сброшены согласия', 'legal/reset-consent leg:resetok'],

  ['Подключение панели', 'изменены настройки', 'panel panel/subdomain pauth:keyclear pauth:cookieclear pauth:force input:panel_url input:panel_token input:panel_apikey input:panel_cookie input:subdomain'],
  ['Вебхуки', 'изменены настройки', 'webhook wh:public input:wh_addr input:wh_base input:wh_secret input:wh_domain'],
  ['Вебхуки', 'применение адреса', 'webhook/apply wh:apply wh:apply_result wh:port_result'],
  ['Журнал панели', 'журнал очищен', 'panel-log/clear alog:clear'],
  ['Обновления', 'изменены настройки', 'updates upd:toggle upd:setchan'],
  ['Обновления', 'запущено обновление', 'updates/start upd:now'],
  ['Бэкапы', 'изменены настройки', 'backup backup/destination bk:h bk:dme bk:dnobot bk:destination_result input:bk_pass input:bk_chat input:bk_bot'],
  ['Бэкапы', 'создана копия', 'backup/send backup/download bk:now bk:send_result'],
  ['Бэкапы', 'проверен архив', 'backup/restore/preview'],
  ['Бэкапы', 'восстановление базы', 'backup/restore/apply bk:apply bk:restore_result'],
  ['Бэкапы', 'разрешено автопродление после восстановления', 'backup/restore/autopay bk:apon'],
  ['База данных', 'смена базы', 'database'],
  ['База данных', 'повторная настройка бота', 'reconfigure reconfigure:result'],
  ['Почта', 'изменены настройки', 'mail menu:mailtoggle menu:mailmode menu:mailtls input:mail_from input:mail_fromname input:mail_host input:mail_user input:mail_pass input:mail_apiurl input:mail_apikey'],
  ['Почта', 'проверочное письмо', 'mail/test'],
  ['Мини-приложение и кабинет', 'изменены настройки', 'miniapp user-cabinet menu:miniapptoggle menu:cabtoggle menu:cabapptg menu:cabappem menu:cabfp menu:cabtgl menu:cabchatvis ' +
    'input:cab_chat input:cab_path input:cab_title input:cab_desc input:cab_favicon'],
  ['Мини-приложение и кабинет', 'завершены сеансы клиентов', 'user-cabinet/revoke menu:cablogout'],
  ['Админ-кабинет', 'изменён вход', 'menu:adminwebtoggle menu:adminwebtg menu:adminwebpwd input:adminweb_login input:adminweb_pass input:adminweb_path'],
  ['Админ-кабинет', 'выход', 'logout menu:adminweblogout'],
  ['Импорт Remnashop', 'проверен дамп', 'rsimport/preview'],
  ['Импорт Remnashop', 'импорт', 'rsimport/apply rsimp:apply rsimp:result'],
  ['Торрент-блокер', 'изменены настройки', 'torrent torrent/text torj:tadm torj:tusr input:torrent_strike input:torrent_unblock_text'],
  ['Торрент-блокер', 'действие с блокировкой', 'torrent/actions/{action} torj:unb torj:ign torj:reset'],
  ['Торрент-блокер', 'проверка уведомления', 'torrent/test torj:test'],
];
const auditActions = new Map(AUDIT_ACTIONS.flatMap(([place, what, keys]) => keys.split(' ').map(key => [key, [place, what]])));

// Подпись действия; незнакомое (записано другой версией бота) — как есть.
function auditLabel(action) {
  const known = auditActions.get(action.replace('POST /api/admin/', ''));
  return known ? t(known[0]) + ': ' + t(known[1]) : action;
}
// Над кем или чем действие: у действий с пользователем номер открывает
// карточку, у платежей и заявок это номер записи.
function auditTarget({action, target}) {
  const person = /\/(users|whitelist)\//.test(action) || /^(usr:|adm:[uw])/.test(action);
  return h('span', {class: 'audit-target'}, ' · ', person ? personLink({id: target}) : '№ ' + target);
}
