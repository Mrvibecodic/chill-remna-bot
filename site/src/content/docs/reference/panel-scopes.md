---
title: Права токена панели
description: Права API-токена Remnawave, которые нужны боту, — готовый список и разбивка по функциям.
---

С версии **2.8.0** у API-токена панели Remnawave есть права (скоупы): токену доступно только то, что в них перечислено. Если права не хватает, панель отвечает `403 Forbidden`, и функция не работает.

На панели **2.7.x** прав у токена нет, и эта страница не нужна. Токены, созданные до обновления панели, получают полный доступ (`*`) сами.

## Готовый список

Всё, что нужно боту со всеми функциями. Блок нужно вставить целиком.

```json
[
  "system:remnawave-health",
  "system:stats",
  "users:list",
  "users:stream",
  "users:by-id",
  "users:by-username",
  "users:create",
  "users:update",
  "users:delete",
  "users:reset-traffic",
  "users:revoke-subscription",
  "internal-squads:list",
  "external-squads:list",
  "hosts:list",
  "hwid-user-devices:list-by-user",
  "hwid-user-devices:delete-all",
  "node-plugins:list",
  "node-plugins:update",
  "node-plugins:executor",
  "subscription-page-configs:list",
  "subscription-page-configs:get",
  "subscriptions:subpage-config",
  "subscription-settings:get"
]
```

**Как вставить.** В панели: **Настройки Remnawave → Токены API → Создать токен API**, кнопка «Вставить» (значок буфера обмена). Панель принимает только такой JSON-массив. Список строками без скобок и кавычек не принимается.

**Панель 2.8.x.** К списку нужно добавить `"users:by-telegram-id"`, `"users:by-uuid"` и `"users:by-email"`: на 2.8 бот ищет и открывает аккаунты по старым адресам.

**Геочек, панель 3.3.0 и новее.** К списку нужно добавить `"nodes:list"`, `"connections:geocheck"` и `"connections:geocheck-result"`. Панель старше 3.3.0 двух последних прав не знает и токен с ними не создаст.

## Обязательный минимум

Без этих прав бот не работает: не проверяет связь, не находит пользователя, не выдаёт и не продлевает подписку.

| Право | Зачем |
|---|---|
| `system:remnawave-health` | Проверка связи с панелью. С неё начинаются мастер и экран «Подключение к панели». |
| `system:stats` | Число пользователей панели — часть проверки токена; ещё `/status` и раздел «Система». |
| `users:stream` | Поиск аккаунта по Telegram ID и по почте аккаунта кабинета. На 2.8 — `users:by-telegram-id` и `users:by-email`. |
| `users:by-username` | Поиск аккаунтов без Telegram ID — например, зарегистрированных в кабинете по почте. |
| `users:by-id` | Открытие аккаунта панели по его номеру — например, при привязке в админке. На 2.8 — `users:by-uuid`. |
| `users:list` | Обход всех аккаунтов: переезд с другого бота, сверки, доп-подписка. |
| `users:create` | Новая подписка и триал. |
| `users:update` | Продление, лимиты, сквады, блокировка и разблокировка. |
| `users:delete` | Удаление аккаунта из админки и снятие доп-подписки. |
| `users:reset-traffic` | Обнуление трафика. |
| `users:revoke-subscription` | Перевыпуск ссылки подписки. |
| `internal-squads:list` | Выбор внутренних сквадов в мастере, тарифах и триале. |
| `external-squads:list` | Выбор внешнего сквада. |

## По функциям

Нужны, только если функция используется. Без них остальное работает.

| Функция | Права | Что будет без них |
|---|---|---|
| Страны и число серверов в карточке тарифа | `hosts:list` | Строк со странами и серверами нет. На продажу не влияет. |
| Лимит устройств по умолчанию панели в тарифе и в подписке | `subscription-settings:get` | У тарифов без своего лимита нет строки устройств, в подписке — только число подключённых. |
| «Мои устройства»: список и сброс | `hwid-user-devices:list-by-user`, `hwid-user-devices:delete-all` | Список пуст, сброс отвечает ошибкой. |
| Торрент-блокер: «Снять блокировку IP» и «В исключения» | `node-plugins:list`, `node-plugins:update`, `node-plugins:executor` | Кнопки отвечают `403`. |
| [Геочек](/admin/interface/#geochek-servisy-i-strany): сервисы и страны на серверах | `connections:geocheck`, `connections:geocheck-result`, `nodes:list`, `hosts:list`, `internal-squads:list` | Ноды не проверяются, у пользователя нет кнопки «Сервисы и страны». |
| Экран «Подключить»: приложения и разделы инструкции из настроек страницы подписки | `subscription-page-configs:list`, `subscription-page-configs:get`, `subscriptions:subpage-config` | Бот берёт их с самой страницы подписки — она должна открываться с его сервера. Если не открывается — списка приложений на экране нет, остаётся ссылка подписки. |

## Короткий вариант

Панель принимает и широкие права: `*` (всё), `ресурс:*` (например, `users:*`), `ресурс:read` или `ресурс:write` (все чтения или все записи ресурса). Вместо списка выше подходит такой:

```json
[
  "users:*",
  "system:read",
  "internal-squads:list",
  "external-squads:list",
  "hosts:list",
  "hwid-user-devices:*",
  "node-plugins:*",
  "subscription-page-configs:list",
  "subscription-page-configs:get",
  "subscriptions:subpage-config",
  "subscription-settings:get"
]
```

Прав в нём больше, чем нужно боту. Подходит и для 2.8.x.

## Если панель отвечает 403

| Что видно | Каких прав нет |
|---|---|
| Токен не сохраняется: «панель отклонила доступ (HTTP 403)» | `system:remnawave-health` или `system:stats` — с них начинается проверка токена. |
| 403 на кнопках торрент-блокера | `node-plugins:update` или `node-plugins:executor`. |
| Покупка или продление завершаются с 403 | `users:stream` и `users:by-username`; на 2.8 — `users:by-telegram-id` и `users:by-email`. |

Токен меняется в боте: **Система → 🔌 Подключение к панели → 🔑 API-token**. Бот проверяет его на панели до сохранения, нехватка прав видна сразу.
