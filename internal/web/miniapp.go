package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// initDataTTL bounds how old Telegram init data may be (anti-replay).
// initDataTTL — сколько живёт подпись Telegram при обмене на пропуск.
//
// Сутки — это верхняя граница из примера референсной библиотеки, а не
// рекомендация: сама дока Telegram окна не называет и лишь советует проверять
// auth_date. Мини-апп открывается из чата, подпись по построению свежая, и
// сутки означали лишь одно — перехваченная подпись сутки конвертировалась в
// новые пропуска.
//
// Окно ОБЯЗАНО быть шире жизни пропуска (jwtTTL): Telegram фиксирует подпись в
// момент открытия мини-аппа и больше не обновляет её, а фронт при истёкшем
// пропуске повторяет обмен ТОЙ ЖЕ подписью. Окно короче пропуска делает этот
// путь недостижимым — человек с открытым мини-аппом упирается в 401 без
// возможности продолжить.
const initDataTTL = 2 * time.Hour

// jwtTTL is the lifetime of a Mini App session token.
const jwtTTL = 30 * time.Minute

// MiniProvider exposes the bot's existing data to the Mini App API as thin,
// read-mostly DTOs. The Mini App holds NO business logic of its own: every
// value here mirrors what the chat bot already computes/shows, so the two can
// never drift. Implemented by *app.App.
type MiniProvider interface {
	// MiniEnabled reports whether the Mini App feature flag is on.
	MiniEnabled() bool
	// MiniBotToken returns the Telegram bot token (for init-data validation).
	MiniBotToken() string

	MiniMe(ctx context.Context, tgID int64) MiniMeDTO
	MiniAvatar(ctx context.Context, tgID int64) ([]byte, bool)
	MiniMenu(ctx context.Context, tgID int64, web bool) MiniMenuDTO
	MiniSubscription(ctx context.Context, tgID int64) MiniSubDTO
	MiniPlans(ctx context.Context, tgID int64) MiniPlansDTO
	// MiniGeo — что видят сервисы на серверах человека (геочек нод).
	MiniGeo(ctx context.Context, tgID int64) MiniGeoDTO
	// MiniGeoWatch включает или выключает уведомления о сервисе.
	MiniGeoWatch(ctx context.Context, tgID int64, service string, on bool) MiniActionDTO
	// MiniGeoFind — ответ экрана конструктора на выбор человека.
	MiniGeoFind(ctx context.Context, tgID int64, sel MiniGeoSel) MiniGeoFindDTO

	// MiniTrial activates the free trial (mirrors the chat trial flow).
	MiniTrial(ctx context.Context, tgID int64) MiniActionDTO
	// MiniCheckout performs an in-app purchase of the given plan (empty plan
	// code = «Базовый», как слали старые фронты) for the period+method.
	// shownPrice — цена, которую фронт НАРИСОВАЛ человеку. Список тарифов
	// кэшируется до перезагрузки страницы, поэтому показанная цена может
	// отстать от прайса на часы; списание сверяется с ней.
	//
	// p2pInApp — перевод на карту оформляется прямо в мини-аппе (реквизиты и
	// загрузка чека на странице), а не уводом в чат. Старый фронт его не
	// присылает и получает прежнее поведение.
	MiniCheckout(ctx context.Context, tgID int64, plan string, months int, pack, method string, shownPrice string, web, p2pInApp bool) MiniActionDTO
	MiniTraffic(ctx context.Context, tgID int64) MiniTrafficDTO
	// MiniPlanLink открывает тариф по его ссылке (start-параметр plan_<код>):
	// тот же лимит перебора и тот же единственный ответ «недоступен», что в
	// чате. Открытый тариф после этого можно купить.
	MiniPlanLink(ctx context.Context, tgID int64, code string) MiniPlansDTO
	// MiniWallet — кошелёк: баланс и на сколько его хватит по своему тарифу.
	MiniWallet(ctx context.Context, tgID int64, web bool) MiniWalletDTO
	// MiniPayCheck перепроверяет у платёжек незакрытые счета человека — то же,
	// что кнопка «Проверить оплату» в чате.
	// since — когда выставлен счёт, которого ждёт экран (unix; 0 — не знаем):
	// оплата после него засчитывается, даже если счёт уже закрыл вебхук.
	MiniPayCheck(ctx context.Context, tgID, since int64) MiniPayCheckDTO
	// MiniStart разбирает start-параметр входа (inv_, ref_) и привязывает
	// аккаунт панели новичку — как /start в чате. Возвращает текст для
	// человека (пусто — сказать нечего).
	// cabinet — вход через кабинет (там новичков может одобрять админ).
	MiniStart(ctx context.Context, tgID int64, param string, cabinet bool) string
	// WebUI — выбранный дизайн и брендирование страниц.
	WebUI() WebUIDTO
	// BrandLogo — логотип, загруженный в бота (dark — для тёмной темы).
	BrandLogo(ctx context.Context, dark bool) ([]byte, bool)

	// MiniAutoPay reports the user's automatic-renewal state.
	MiniAutoPay(ctx context.Context, tgID int64) MiniAutoPayDTO
	// MiniSetAutoPay turns automatic renewal on/off for the user.
	MiniSetAutoPay(ctx context.Context, tgID int64, on bool) MiniActionDTO

	// MiniReferral returns the user's referral info (mirrors showReferral).
	MiniReferral(ctx context.Context, tgID int64) MiniReferralDTO
	// MiniPromo applies a promo code (mirrors the chat promo flow). web —
	// вход через кабинет на сайте, а не мини-апп в Telegram: место активации
	// записывается в историю кода.
	MiniPromo(ctx context.Context, tgID int64, code string, web bool) MiniPromoDTO
	// MiniTopUpOptions returns preset top-up amounts + enabled methods.
	MiniTopUpOptions(ctx context.Context, tgID int64, web bool) MiniTopUpOptionsDTO
	// MiniTopUp creates a balance top-up payment (yk/cb) and returns the URL.
	// web — запрос из браузерного кабинета: ссылка мини-аппа там не работает.
	MiniTopUp(ctx context.Context, tgID int64, kopecks int64, method string, web bool) MiniActionDTO

	// MiniConnect returns install apps + deeplinks for the user's subscription,
	// sourced from their subscription page (iOS + Android only).
	MiniConnect(ctx context.Context, tgID int64) MiniConnectDTO

	// MiniAcceptLegal records the user's consent to the service documents
	// (same acceptance the chat bot writes).
	MiniAcceptLegal(ctx context.Context, tgID int64) MiniActionDTO

	// MiniResetDevices rotates the user's credentials and clears all their HWID
	// devices (mirrors the chat "reset devices" flow). Available in the cabinet too.
	MiniResetDevices(ctx context.Context, tgID int64) MiniActionDTO

	// --- web cabinet (browser site; reuses everything above except trial) ---
	CabinetEnabled() bool
	CabinetPath() string
	CabinetBotUsername() string
	CabinetTitle() string
	CabinetDescription() string
	CabinetFavicon() string
	CabinetAntiFP() bool
	CabinetTGLoginNew() bool
	// CabinetChat — адрес скрипта стороннего чата и виден ли он до входа.
	CabinetChat() (src string, all bool)
	CabinetEnsureUser(ctx context.Context, tgID int64)
	// CabinetEmailRegister заводит аккаунт по почте; start — параметр ссылки,
	// по которой открыли кабинет (ref_ привязывает к пригласившему).
	CabinetEmailRegister(ctx context.Context, email, password, start string) (int64, error)
	CabinetEmailLogin(ctx context.Context, email, password string) (int64, error)
	CabinetGate(ctx context.Context, tgID int64, isEmail bool) error
	// CabinetApproval — модерация кабинета без проверки режима доступа бота
	// (её страж запросов уже сделал через MiniAccessDenied).
	CabinetApproval(ctx context.Context, tgID int64, isEmail bool) error
	// CabinetAccount — состояние аккаунта для экрана «Аккаунт».
	CabinetAccount(ctx context.Context, tgID int64) CabinetAccountDTO
	// CabinetMoneyBlocked — платные действия закрыты до подтверждения почты.
	CabinetMoneyBlocked(ctx context.Context, tgID int64) bool
	// CabinetTrialAllowed — аккаунту можно взять пробный период.
	CabinetTrialAllowed(ctx context.Context, tgID int64) bool
	// MailReady — отправка писем настроена.
	MailReady() bool
	CabinetSendVerify(ctx context.Context, tgID int64) error
	CabinetVerifyEmail(ctx context.Context, token string) error
	CabinetChangePassword(ctx context.Context, tgID int64, oldPass, newPass string) error
	CabinetForgotPassword(ctx context.Context, email string)
	CabinetResetPassword(ctx context.Context, token, newPass string) (int64, error)
	// CabinetBindTelegram привязывает Telegram к аккаунту, заведённому по
	// почте, и возвращает его новый (телеграмный) идентификатор.
	CabinetBindTelegram(ctx context.Context, tgID, newTgID int64) (int64, error)
	// CabinetBindName сохраняет имя и @username из подписи виджета входа.
	CabinetBindName(ctx context.Context, tgID int64, username, firstName string)
	CabinetP2PScreenshot(ctx context.Context, tgID, reqID int64, filename string, data []byte) error
	// MiniP2PCancel отменяет свою незакрытую заявку на перевод.
	MiniP2PCancel(ctx context.Context, tgID, reqID int64) MiniActionDTO
	// MiniBlocked reports whether the user is blocked by an admin.
	MiniBlocked(ctx context.Context, tgID int64) bool
	// MiniAccessDenied reports whether the bot's publicity mode (invite-only /
	// whitelist) keeps this user out — the Mini App and the cabinet must honour
	// the same gate as the chat bot.
	MiniAccessDenied(ctx context.Context, tgID int64) bool
	// CabinetFlag returns a self-hosted country-flag SVG by ISO code.
	CabinetFlag(code string) ([]byte, bool)
	// MiniLegalRequired reports whether the user must accept the service
	// documents before doing anything but reading them.
	MiniLegalRequired(ctx context.Context, tgID int64) bool
	// SessionEpoch — поколение пропусков ОДНОГО аккаунта: растёт при смене
	// пароля и при привязке Telegram, чтобы выбить чужие сессии, не трогая
	// остальных.
	SessionEpoch(ctx context.Context, tgID int64) int
	// SessionVersion — поколение сессий. Пропуска прежнего поколения
	// отвергаются: это единственный способ «разлогинить всех», потому что ключ
	// подписи выведен из токена бота и сам по себе не меняется.
	SessionVersion() int
}

type MiniReferralDTO struct {
	Enabled       bool   `json:"enabled"`
	Link          string `json:"link,omitempty"`
	Count         int    `json:"count"`
	BonusValue    int    `json:"bonus_value"`
	BonusKind     string `json:"bonus_kind"`
	OnFirstPay    bool   `json:"on_first_pay"`
	EarnedKopecks int64  `json:"earned_kopecks"`
	InviteeKind   string `json:"invitee_kind,omitempty"`
	InviteeValue  int    `json:"invitee_value"`
	Percent       int    `json:"percent"`
	// CabinetLink — та же ссылка, но на сайт кабинета (для тех, кто без
	// Telegram); пусто, когда кабинет выключен.
	CabinetLink string `json:"cabinet_link,omitempty"`
	// CabinetFirst — у аккаунта нет Telegram: ссылку на кабинет показать первой.
	CabinetFirst bool   `json:"cabinet_first,omitempty"`
	Note         string `json:"note,omitempty"`
}

type MiniPromoDTO struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type MiniAmountDTO struct {
	Kopecks int64  `json:"kopecks"`
	Label   string `json:"label"`
}

type MiniTopUpOptionsDTO struct {
	Amounts []MiniAmountDTO `json:"amounts"`
	Methods []string        `json:"methods"`
	// MaxKopecks — потолок произвольной суммы (как в чате); 0 — своя сумма
	// недоступна.
	MaxKopecks int64 `json:"max_kopecks,omitempty"`
}

// MiniWalletDTO — кошелёк: баланс и доступно ли пополнение. Прогноз «на
// сколько хватит» живёт только в чате.
type MiniWalletDTO struct {
	BalanceK int64 `json:"balance_kopecks"`
	TopUpOn  bool  `json:"topup_on"`
}

// MiniPayCheckDTO — итог ручной перепроверки счетов.
type MiniPayCheckDTO struct {
	OK bool `json:"ok"`
	// Paid — хотя бы один счёт оказался оплаченным (подписка или баланс уже
	// обновлены).
	Paid bool `json:"paid"`
	// Pending — сколько счетов всё ещё ждут оплаты.
	Pending int    `json:"pending"`
	Error   string `json:"error,omitempty"`
}

// MiniActionDTO is the result of an action (trial/checkout): on success it
// carries the fresh subscription link + expiry; otherwise an error message or
// a Redirect hint (use the bot for this payment method).
type MiniActionDTO struct {
	OK       bool   `json:"ok"`
	SubURL   string `json:"sub_url,omitempty"`
	ExpireAt string `json:"expire_at,omitempty"`
	Error    string `json:"error,omitempty"`
	Redirect bool   `json:"redirect,omitempty"`
	// Message is a human-readable note shown on a redirect (e.g. P2P -> bot).
	Message string `json:"message,omitempty"`
	// PayURL is set for external methods: a payment page/redirect URL, or a
	// Telegram invoice link when Invoice=true (front opens it via openInvoice).
	PayURL  string `json:"pay_url,omitempty"`
	Invoice bool   `json:"invoice,omitempty"`
	// P2P web flow: the card to transfer to + the request id the cabinet uploads
	// a payment screenshot against.
	// Идентификатор заявки — метка времени в наносекундах, больше 2^53:
	// числом JSON браузер его округляет и шлёт обратно чужой id, поэтому
	// он уходит строкой.
	P2PCard   string `json:"p2p_card,omitempty"`
	P2PAmount string `json:"p2p_amount,omitempty"`
	P2PReqID  int64  `json:"p2p_req_id,omitempty,string"`
	// P2PTopUp — заявка на пополнение баланса, а не на покупку.
	P2PTopUp bool `json:"p2p_topup,omitempty"`
	// IssuedAt — когда выставлен счёт по PayURL (unix, время сервера): экран
	// ожидания спрашивает, была ли оплата после этого момента.
	IssuedAt int64 `json:"issued_at,omitempty"`
	Done     bool  `json:"done,omitempty"`
}

// MiniAutoPayDTO describes automatic renewal for the current user: whether the
// shop offers it at all, whether it is on for this user, and what will be
// charged. Days is how many days before expiry the charge happens.
type MiniAutoPayDTO struct {
	Available bool   `json:"available"`
	On        bool   `json:"on"`
	Months    int    `json:"months,omitempty"`
	Title     string `json:"title,omitempty"`
	Days      int    `json:"days"`
	// CanEnable is true when a saved payment method already exists, so the user
	// can switch renewal back on without paying again.
	CanEnable bool `json:"can_enable"`
}

type MiniMeDTO struct {
	TgID     int64  `json:"tg_id"`
	Lang     string `json:"lang"`
	BalanceK int64  `json:"balance_kopecks"`
	Name     string `json:"name,omitempty"`
	Email    string `json:"email,omitempty"`
	// ChatSrc — скрипт стороннего чата; заполняется только для кабинета.
	// Едет с профилем, а не с меню: профиль читается из базы и отвечает, даже
	// когда панель недоступна и остальной кабинет не загрузился.
	ChatSrc string `json:"chat_src,omitempty"`
}

// CabinetAccountDTO — экран «Аккаунт» веб-кабинета: чем человек входит, что
// подтверждено и что из-за этого закрыто.
type CabinetAccountDTO struct {
	TgID int64  `json:"tg_id"`
	Name string `json:"name,omitempty"`
	// Email/HasPassword — есть ли вход по паролю (у аккаунтов, вошедших только
	// через Telegram, его нет).
	Email       string `json:"email,omitempty"`
	HasPassword bool   `json:"has_password"`
	// EmailVerified — адрес подтверждён по ссылке из письма.
	EmailVerified bool `json:"email_verified"`
	// TgLinked — Telegram привязан (или это изначально телеграм-аккаунт).
	TgLinked bool `json:"tg_linked"`
	// TgName — @username привязанного Telegram, без него имя; пусто — бот
	// его ещё не знает.
	TgName string `json:"tg_name,omitempty"`
	// MailOn — отправка писем настроена. Без неё кабинет не предлагает ни
	// подтверждение, ни восстановление пароля.
	MailOn bool `json:"mail_on"`
	// MoneyBlocked — платные действия закрыты до подтверждения адреса.
	MoneyBlocked bool `json:"money_blocked"`
	// TrialAfterVerify — после подтверждения адреса аккаунту станет доступен
	// пробный период.
	TrialAfterVerify bool `json:"trial_after_verify,omitempty"`
}

// MiniMenuDTO mirrors navRow predicates so the front-end shows exactly the
// actions the chat bot would show this user.
type MiniMenuDTO struct {
	HasSub         bool `json:"has_sub"`
	CanRenew       bool `json:"can_renew"`
	TrialAvailable bool `json:"trial_available"`
	ReferralOn     bool `json:"referral_on"`
	// TopUpOn — включено ли пополнение баланса. Кошелёк в меню показывается,
	// пока пополнение включено или на балансе есть деньги (рефералка,
	// промокод), — как в чате; тратить баланс можно всегда.
	TopUpOn    bool     `json:"topup_on"`
	PayMethods []string `json:"pay_methods"`
	// PayLabels / PayNotes — названия и описания способов оплаты по коду
	// способа (и по коротким кодам пополнения yk, cb, hl).
	PayLabels  map[string]string `json:"pay_labels,omitempty"`
	PayNotes   map[string]string `json:"pay_notes,omitempty"`
	SupportURL string            `json:"support_url"`
	GroupURL   string            `json:"group_url"`

	// Legal — документы сервиса (соглашение, политика конфиденциальности) в
	// том же составе, что показывает чат-бот.
	Legal []MiniLegalDTO `json:"legal,omitempty"`
	// LegalAccept — требуется согласие с документами перед покупкой. В
	// кабинете принять его больше негде: у e-mail-аккаунта чата нет.
	LegalAccept bool `json:"legal_accept,omitempty"`
	// LegalOnPay — показывать ссылки на документы на экране оплаты.
	LegalOnPay bool `json:"legal_on_pay,omitempty"`
	// LegalInMenu — показывать документы отдельным разделом (тот же тумблер,
	// что рисует кнопку «Документы» в меню чата).
	LegalInMenu bool `json:"legal_in_menu,omitempty"`
	// LegalGateStart — согласие спрашивается на входе, а не только перед
	// оплатой: мини-апп и кабинет держат тот же гейт, что и чат.
	LegalGateStart bool `json:"legal_gate_start,omitempty"`

	// OwnPlan — код тарифа последней покупки: «Продлить» ведёт на него, как в
	// чате. RenewNote — условия этого тарифа изменились с прошлой оплаты;
	// RenewGone — тарифа больше нет или он закрыт покупателю.
	OwnPlan   string `json:"own_plan,omitempty"`
	RenewNote string `json:"renew_note,omitempty"`
	RenewGone bool   `json:"renew_gone,omitempty"`

	TrafficOwner bool `json:"traffic_owner,omitempty"`
}

// MiniLegalDTO — один документ сервиса: ссылка на страницу и/или текст,
// приведённый к безопасной разметке.
type MiniLegalDTO struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	HTML  string `json:"html,omitempty"`
}

type MiniSubDTO struct {
	Active      bool   `json:"active"`
	Status      string `json:"status"`
	ExpireAt    string `json:"expire_at"`
	ExpireTS    int64  `json:"expire_ts,omitempty"`
	Eternal     bool   `json:"eternal,omitempty"`
	SubURL      string `json:"sub_url"`
	DevicesUsed int    `json:"devices_used"`
	DeviceLimit int    `json:"device_limit"`
	HasLimit    bool   `json:"has_limit"`
	DevicesOK   bool   `json:"devices_ok"`
	// PlanTitle — тариф текущей подписки (на триале — «Пробный период»);
	// пусто — тариф неизвестен, фронт строку не показывает.
	PlanTitle string `json:"plan_title,omitempty"`
	// TrafficUsed/TrafficLimit — трафик текущего периода в байтах (лимит 0 —
	// безлимит); TrafficOK — сервер их прислал.
	TrafficOK    bool  `json:"traffic_ok"`
	TrafficUsed  int64 `json:"traffic_used"`
	TrafficLimit int64 `json:"traffic_limit"`
	// TrafficResetTS — когда панель обнулит трафик (unix); 0 — не обнулит.
	TrafficResetTS int64 `json:"traffic_reset_ts,omitempty"`
	// Geo — есть экран «Сервисы и страны» (подписка действует, раздел включён
	// и ноды проверены).
	Geo bool `json:"geocheck,omitempty"`
	// GeoLabel и GeoIcon — подпись кнопки раздела и эмодзи вместо
	// стандартного значка.
	GeoLabel string `json:"geo_label,omitempty"`
	GeoIcon  string `json:"geo_icon,omitempty"`
	// Devices — сами устройства, если владелец бота разрешил их показывать.
	// Пусто — на экране остаётся только счётчик.
	Devices []MiniDeviceDTO `json:"devices,omitempty"`

	// AddSub* describe the add-on ("доп-сервер") subscription that the
	// subscription middleware merges into the same link. AddSubOK is false when
	// the feature is off or the user has none — the front-end shows nothing then.
	AddSubOK        bool  `json:"addsub_ok"`
	AddSubUsed      int64 `json:"addsub_used,omitempty"`
	AddSubLimit     int64 `json:"addsub_limit,omitempty"`
	AddSubExhausted bool  `json:"addsub_exhausted,omitempty"`
	AddSubOff       bool  `json:"addsub_off,omitempty"`
	// AddSubName — название опции по тарифу пользователя (пусто — фронт
	// показывает стандартное «Доп-сервер»).
	AddSubName string `json:"addsub_name,omitempty"`
}

// MiniDeviceDTO — одно подключённое устройство. Сервер уже собрал обе строки
// по набору полей из админки: фронт ничего не решает и не знает про тумблеры.
type MiniDeviceDTO struct {
	Name string `json:"name"`
	Meta string `json:"meta,omitempty"`
}

// MiniPlanDTO — один ТАРИФ витрины (v2: раньше это был один срок «Базового»;
// схема ломающая, фронт обновляется тем же релизом).
type MiniPlanDTO struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	// Strategy — traffic reset strategy ЭТОГО тарифа
	// (NO_RESET/DAY/WEEK/MONTH/MONTH_ROLLING).
	Strategy string `json:"strategy,omitempty"`
	// AddSubName/AddSubDesc — опция доп-подписки тарифа; непустое имя означает
	// «опция продаётся с тарифом», иначе фронт её не показывает.
	AddSubName string `json:"addsub_name,omitempty"`
	AddSubDesc string `json:"addsub_desc,omitempty"`
	// AddSubTrafficGB и AddSubCountries — трафик (0 — безлимит) и страны
	// опции; присылаются вместе с названием.
	AddSubTrafficGB *int             `json:"addsub_traffic_gb,omitempty"`
	AddSubCountries []MiniCountryDTO `json:"addsub_countries,omitempty"`
	// Tribute — тариф продаётся через Tribute (привязана подписка). Способ
	// общий в списке, но кнопка есть только у таких тарифов.
	Tribute bool `json:"tribute,omitempty"`
	// TributeHint — какие сроки подписки Tribute выдают доступ: тот же текст,
	// что в чате (пусто — периоды неизвестны или текст убран).
	TributeHint string `json:"tribute_hint,omitempty"`
	// Durations — продаваемые сроки тарифа.
	Durations []MiniDurationDTO `json:"durations"`
	// Own — тариф последней покупки человека (показывается и тогда, когда
	// витрина прячет его режимом «по ссылке»: продление своего не отрезается).
	Own         bool   `json:"own,omitempty"`
	Kind        string `json:"kind,omitempty"`
	TrafficNote string `json:"traffic_note,omitempty"`
	ReplaceNote string `json:"replace_note,omitempty"`
}

// MiniDurationDTO — один срок тарифа.
type MiniDurationDTO struct {
	Months   int    `json:"months"`
	Price    string `json:"price"`
	Currency string `json:"currency"`
	Stars    int    `json:"stars,omitempty"`
	// TrafficGB is the duration's traffic allowance in GB; 0 means unlimited.
	TrafficGB int `json:"traffic_gb"`
	// TrafficText — тот же лимит с периодом сброса («100 ГБ в месяц»), как в
	// чате; пусто — безлимит.
	TrafficText string `json:"traffic_text,omitempty"`
	// TrafficTerm — трафик за весь срок («300 ГБ», «≈1300 ГБ»); пусто — в срок
	// укладывается один период или строка убрана в «Текстах бота».
	TrafficTerm string `json:"traffic_term,omitempty"`
	// Devices — лимит устройств срока: свой у тарифа, а без него — по
	// умолчанию панели; 0 — показать нечего. DevicesUnlim — панель устройства
	// не ограничивает (контроль устройств выключен).
	Devices      int  `json:"devices"`
	DevicesUnlim bool `json:"devices_unlim,omitempty"`
	// Countries are the distinct countries available to the duration's squads.
	Countries []MiniCountryDTO `json:"countries,omitempty"`
	// Servers — хосты панели, которые получит подписка срока (как строка
	// «Серверов: N» в чате); 0 — не показывать.
	Servers int `json:"servers,omitempty"`
	// Works — сервисы, которые по геочеку работают на серверах срока.
	Works []string `json:"works,omitempty"`
	// Best — сервер отмечает самый выгодный срок (лучшая цена за месяц);
	// раньше фронт подсвечивал третью позицию из четырёх.
	Best bool `json:"best,omitempty"`
	// Preferred — тот же лучший срок, но для выбора по умолчанию: ставится и
	// тогда, когда плашка «Выгодно» выключена в админке.
	Preferred bool `json:"preferred,omitempty"`
	// Discount — готовая подпись скидки срока («(Скидка 16%)»); пусто —
	// скидки нет или админ убрал её текст.
	Discount string `json:"discount,omitempty"`
	// SwitchDays — зачёт остатка при смене тарифа: на сколько дней сдвинется
	// конец срока сверх обычного продления (обычно отрицательное при
	// апгрейде). 0 — зачёта нет (нет активной подписки или тариф тот же).
	SwitchDays int `json:"switch_days,omitempty"`
}

type MiniTrafficDTO struct {
	Owner   bool          `json:"owner"`
	Notice  string        `json:"notice,omitempty"`
	Plan    string        `json:"plan,omitempty"`
	Code    string        `json:"code,omitempty"`
	LimitOK bool          `json:"limit_ok,omitempty"`
	Used    int64         `json:"used,omitempty"`
	Limit   int64         `json:"limit,omitempty"`
	Packs   []MiniPackDTO `json:"packs,omitempty"`
}

type MiniPackDTO struct {
	ID       string `json:"id"`
	GB       int    `json:"gb"`
	Price    string `json:"price,omitempty"`
	Currency string `json:"currency,omitempty"`
	Stars    int    `json:"stars,omitempty"`
}

// MiniCountryDTO is one destination country available to a plan.
type MiniCountryDTO struct {
	Flag string `json:"flag,omitempty"`
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
}

// Тон строки геочека: по нему фронт выбирает цвет.
const (
	GeoToneOK   = "ok"
	GeoToneWarn = "warn"
	GeoToneBad  = "bad"
)

// MiniGeoDTO — экран «Сервисы и страны»: серверы человека и что видят на них
// сервисы. Error — панель не ответила.
type MiniGeoDTO struct {
	// Modes — виды раздела в порядке показа: model.GeoMode* и коды Screens.
	Modes    []string            `json:"modes"`
	Screens  []MiniGeoTabDTO     `json:"screens,omitempty"`
	Servers  []MiniGeoServerDTO  `json:"servers"`
	Services []MiniGeoServiceDTO `json:"services"`
	// Sets — подборки сервисов, показаны так же, как сервис.
	Sets []MiniGeoServiceDTO `json:"sets,omitempty"`
	// Table — сервисы и серверы одной таблицей, для широкого экрана.
	Table *MiniGeoTableDTO `json:"table,omitempty"`
	// Marks — что значат метки у серверов.
	Marks string `json:"marks,omitempty"`
	// Watch — «Мои сервисы»: за чем можно следить; нет — следить нельзя.
	Watch []MiniGeoWatchDTO `json:"watch,omitempty"`
	Texts MiniGeoTextsDTO   `json:"texts"`
	Error string            `json:"error,omitempty"`
}

// MiniGeoTabDTO — экран конструктора в списке видов.
type MiniGeoTabDTO struct {
	ID   string `json:"id"`
	Icon string `json:"icon,omitempty"`
	Name string `json:"name"`
}

// MiniGeoWatchDTO — источник, об изменениях которого можно сообщать; On — уже
// сообщается.
type MiniGeoWatchDTO struct {
	MiniGeoTabDTO
	On bool `json:"on"`
}

// MiniGeoSel — выбор человека на экране конструктора: ключи из MiniGeoPickDTO,
// пусто — «любой».
type MiniGeoSel struct {
	Screen  string `json:"screen"`
	Server  string `json:"server"`
	Source  string `json:"source"`
	Country string `json:"country"`
}

// MiniGeoFindDTO — экран конструктора: из чего выбирать и ответ.
type MiniGeoFindDTO struct {
	MiniGeoTabDTO
	Picks  []MiniGeoPickDTO  `json:"picks"`
	Groups []MiniGeoGroupDTO `json:"groups"`
	// Note — вместо ответа или после него: ничего не нашлось, нужно выбрать,
	// показано не всё.
	Note string `json:"note,omitempty"`
	// Source — единственный источник ответа: за ним можно следить.
	Source  string `json:"source,omitempty"`
	Checked string `json:"checked,omitempty"`
	Stale   string `json:"stale,omitempty"`
	Advice  string `json:"advice,omitempty"`
}

// MiniGeoPickDTO — один выбор: Dim — model.GeoDim*, Any — слова для «любой»,
// Value — ключ выбранного, пусто — любой.
type MiniGeoPickDTO struct {
	Dim     string             `json:"dim"`
	Title   string             `json:"title"`
	Any     string             `json:"any"`
	Value   string             `json:"value"`
	Options []MiniGeoOptionDTO `json:"options"`
}

type MiniGeoOptionDTO struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// MiniGeoTableDTO — таблица «сервисы × серверы»: ячеек в строке столько же,
// сколько серверов.
type MiniGeoTableDTO struct {
	Servers []string             `json:"servers"`
	Rows    []MiniGeoTableRowDTO `json:"rows"`
}

type MiniGeoTableRowDTO struct {
	Icon  string           `json:"icon,omitempty"`
	Name  string           `json:"name"`
	Cells []MiniGeoCellDTO `json:"cells"`
}

// MiniGeoCellDTO — значок состояния и пояснение; без проверки доступа — только
// страна.
type MiniGeoCellDTO struct {
	Icon    string          `json:"icon,omitempty"`
	Text    string          `json:"text,omitempty"`
	Country *MiniCountryDTO `json:"country,omitempty"`
}

// MiniGeoTextsDTO — слова страницы: их меняет админ в «Текстах бота».
type MiniGeoTextsDTO struct {
	Title        string `json:"title"`
	HintServers  string `json:"hint_servers"`
	HintServices string `json:"hint_services"`
	PickServer   string `json:"pick_server"`
	PickService  string `json:"pick_service"`
	TabServers   string `json:"tab_servers"`
	TabServices  string `json:"tab_services"`
	None         string `json:"none"`
	Empty        string `json:"empty"`
	ServiceEmpty string `json:"service_empty"`
	TabTable     string `json:"tab_table"`
	HintTable    string `json:"hint_table"`
	PickSet      string `json:"pick_set"`
	WatchOn      string `json:"watch_on"`
	WatchOff     string `json:"watch_off"`
	WatchTitle   string `json:"watch_title"`
	WatchHint    string `json:"watch_hint"`
}

// MiniGeoServiceDTO — сервис и серверы, разложенные по группам. Title — всё
// название, Icon и Name — оно же по частям: эмодзи и остальное.
type MiniGeoServiceDTO struct {
	ID    string `json:"id"`
	Title string `json:"-"`
	Icon  string `json:"icon,omitempty"`
	Name  string `json:"name"`
	// Count — «работает на 3 из 5»; пусто — доступ у сервиса не проверяется.
	Count   string `json:"count,omitempty"`
	Checks  bool   `json:"-"`
	Works   int    `json:"works"`
	Total   int    `json:"total"`
	Checked string `json:"checked"`
	// Stale — предупреждение о давней проверке, Advice — какой сервер включить.
	Stale  string            `json:"stale,omitempty"`
	Advice string            `json:"advice,omitempty"`
	Groups []MiniGeoGroupDTO `json:"groups"`
}

// MiniGeoGroupDTO — серверы, где сервис видит одну страну (Country) или
// отвечает одинаково (Title).
type MiniGeoGroupDTO struct {
	Title   string          `json:"title,omitempty"`
	Country *MiniCountryDTO `json:"country,omitempty"`
	Rows    []MiniGeoRowDTO `json:"rows"`
}

// MiniGeoServerDTO — серверы подписки с одним выходом (их сервисы видят
// одинаково).
type MiniGeoServerDTO struct {
	ID      string   `json:"id"`
	Names   []string `json:"names"`
	Checked string   `json:"checked"`
	Stale   string   `json:"stale,omitempty"`
	// Marks — эмодзи подборок, которые на сервере работают целиком.
	Marks  string            `json:"marks,omitempty"`
	Blocks []MiniGeoBlockDTO `json:"blocks"`
}

type MiniGeoBlockDTO struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Rows  []MiniGeoRowDTO `json:"rows"`
}

type MiniGeoRowDTO struct {
	Name    string          `json:"name"`
	Text    string          `json:"text"`
	Tone    string          `json:"tone,omitempty"`
	Country *MiniCountryDTO `json:"country,omitempty"`
}

type MiniPlansDTO struct {
	Plans   []MiniPlanDTO `json:"plans"`
	Traffic []MiniPlanDTO `json:"traffic,omitempty"`
	// Notice — почему витрина пуста (активный триал), текст для экрана.
	Notice string `json:"notice,omitempty"`
}

// MiniConnectButtonDTO is one install button (store link) for an app.
type MiniConnectButtonDTO struct {
	Text string `json:"text"`
	URL  string `json:"url"`
	// Copy — кнопка копирует URL, а не открывает его.
	Copy bool `json:"copy,omitempty"`
	// OpenURL — переходник для ссылки со своей схемой (только мини-апп).
	OpenURL string `json:"open_url,omitempty"`
}

// MiniConnectBlockDTO — раздел инструкции приложения после добавления
// подписки: название, текст и кнопки.
type MiniConnectBlockDTO struct {
	Title   string                 `json:"title"`
	Text    string                 `json:"text,omitempty"`
	Buttons []MiniConnectButtonDTO `json:"buttons,omitempty"`
}

// MiniConnectAppDTO is one VPN client app the user can install and import the
// subscription into via its deeplink.
type MiniConnectAppDTO struct {
	ID       string                 `json:"id"`
	Name     string                 `json:"name"`
	Featured bool                   `json:"featured,omitempty"`
	Deeplink string                 `json:"deeplink,omitempty"`
	AddDesc  string                 `json:"add_desc,omitempty"`
	Installs []MiniConnectButtonDTO `json:"installs,omitempty"`
	// Copies — кнопки копирования из блоков установки и добавления подписки.
	Copies []MiniConnectButtonDTO `json:"copies,omitempty"`
	// More — остальные разделы инструкции, фронт показывает их свёрнутыми.
	More []MiniConnectBlockDTO `json:"more,omitempty"`
	// OpenURL — переходник для Deeplink (только мини-апп).
	OpenURL string `json:"open_url,omitempty"`
}

// MiniConnectDTO carries the subscription URL plus the iOS/Android app lists.
type MiniConnectPlatformDTO struct {
	Key   string              `json:"key"`
	Label string              `json:"label"`
	Apps  []MiniConnectAppDTO `json:"apps"`
}

type MiniConnectDTO struct {
	SubURL    string                   `json:"sub_url,omitempty"`
	Username  string                   `json:"username,omitempty"`
	Platforms []MiniConnectPlatformDTO `json:"platforms,omitempty"`
	Android   []MiniConnectAppDTO      `json:"android,omitempty"`
	IOS       []MiniConnectAppDTO      `json:"ios,omitempty"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// requireAuth extracts and verifies the Bearer JWT, returning the Telegram id.
func (s *Server) miniAuth(r *http.Request) (id int64, web bool, ok bool) {
	if s.mini == nil {
		return 0, false, false
	}
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return 0, false, false
	}
	id, web, epoch, err := parseJWT(strings.TrimPrefix(h, "Bearer "), jwtKey(s.mini.MiniBotToken()), s.mini.SessionVersion())
	if err != nil {
		return 0, false, false
	}
	// Поколение пропусков аккаунта: смена пароля и привязка Telegram обязаны
	// выбить прежние сессии немедленно. Общего поколения для этого мало — оно
	// выбивает всех сразу, поэтому им и не пользуются.
	// Отрицательное поколение — аккаунта больше нет: пропуск, выписанный в
	// гонке с удалением, совпал бы с ним и жил бы весь срок.
	if cur := s.mini.SessionEpoch(r.Context(), id); cur < 0 || epoch != cur {
		return 0, false, false
	}
	return id, web, true
}

// handleMiniAuth exchanges Telegram init data for a short-lived JWT.
func (s *Server) handleMiniAuth(w http.ResponseWriter, r *http.Request) {
	if s.mini == nil || !s.mini.MiniEnabled() {
		http.NotFound(w, r)
		return
	}
	body, err := readAllLimited(r, 16*1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		InitData string `json:"init_data"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	tgID, err := validateInitData(req.InitData, s.mini.MiniBotToken(), initDataTTL)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	// start_param входит в подписанные данные — подделать его нельзя.
	notice := ""
	if p := initDataStartParam(req.InitData); p != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		notice = s.mini.MiniStart(ctx, tgID, p, false)
		cancel()
	}
	tok := issueJWT(tgID, false, jwtKey(s.mini.MiniBotToken()), jwtTTL, s.mini.SessionVersion(), s.mini.SessionEpoch(r.Context(), tgID))
	resp := map[string]any{"token": tok, "expires_in": int(jwtTTL.Seconds())}
	if notice != "" {
		resp["notice"] = notice
	}
	writeJSON(w, http.StatusOK, resp)
}

// legalFreePaths — ручки, доступные до принятия документов. Без них человек не
// смог бы увидеть сами документы и нажать «принимаю» — экран согласия
// зациклился бы.
func legalFreePaths(path string) bool {
	switch path {
	case "/api/miniapp/me", "/api/miniapp/menu", "/api/miniapp/legal/accept",
		"/api/miniapp/subscription", "/api/miniapp/connect":
		return true
	}
	return false
}

// moneyPath — ручки, за которыми стоят деньги или выдача дней. Ровно этот
// список закрыт до подтверждения почты; чтение подписки, ссылок и документов
// остаётся доступным, иначе человек не увидел бы даже того, за что уже платил.
// Пробного периода здесь нет: у него свой гейт (handleMiniTrial).
func moneyPath(path string) bool {
	switch path {
	case "/api/miniapp/checkout", "/api/miniapp/topup", "/api/miniapp/promo",
		"/api/miniapp/autopay", "/api/cabinet/p2p/screenshot":
		return true
	}
	return false
}

func (s *Server) miniGuard(w http.ResponseWriter, r *http.Request) (id int64, web bool, ok bool) {
	if s.mini == nil || (!s.mini.MiniEnabled() && !s.mini.CabinetEnabled()) {
		http.NotFound(w, r)
		return 0, false, false
	}
	id, web, ok = s.miniAuth(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return 0, false, false
	}
	// Признак поверхности из пропуска сверяется с тем, включена ли она.
	// Раньше страж пускал, если включена ЛЮБАЯ из двух: админ выключал
	// кабинет, страница и вход исчезали, а выданные пропуска ещё неделю читали
	// подписки, создавали счета и тратили баланс — выключатель был иллюзией.
	// Кабинет пользуется тем же API мини-аппа, поэтому проверка здесь.
	if web && !s.mini.CabinetEnabled() {
		http.NotFound(w, r)
		return 0, false, false
	}
	if !web && !s.mini.MiniEnabled() {
		http.NotFound(w, r)
		return 0, false, false
	}
	if s.mini.MiniBlocked(r.Context(), id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "доступ заблокирован"})
		return 0, false, false
	}
	if s.mini.MiniAccessDenied(r.Context(), id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "доступ к боту ограничен"})
		return 0, false, false
	}
	// Модерация кабинета проверяется на КАЖДОМ запросе, а не только на входе:
	// пропуск живёт семь суток, и без этого отзыв доступа не действовал бы всю
	// неделю.
	if web {
		if err := s.mini.CabinetApproval(r.Context(), id, id < 0); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return 0, false, false
		}
	}
	// Гейт документов — одной точкой на все ручки. Раньше он стоял только на
	// оформлении счёта, и триал, промокод, пополнение и сброс устройств
	// проходили мимо согласия целиком.
	//
	// Только на действиях: чтение (витрина, кошелёк, рефералка) согласия не
	// требует. Раньше гейт стоял и на чтении, и при «согласии перед покупкой»
	// мини-апп не открывался вовсе — стартовая загрузка витрины получала отказ
	// раньше, чем человек видел экран с документами.
	if r.Method != http.MethodGet && !legalFreePaths(r.URL.Path) && s.mini.MiniLegalRequired(r.Context(), id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "сначала примите документы сервиса"})
		return 0, false, false
	}
	// Гейт подтверждения почты — тоже одной точкой и ровно на платных ручках.
	// Аккаунт, чья личность подтверждена только введённым адресом, не должен
	// ни покупать, ни пополнять, ни гасить промокод: по почте сопоставляются
	// списки допущенных, и неподтверждённый адрес — это чужой адрес.
	// Только на записи: у автопродления и промокода по этому же пути живёт
	// чтение состояния, и закрывать его значило бы ломать экран, который как раз
	// и объясняет человеку, почему оплата недоступна.
	if r.Method == http.MethodPost && moneyPath(r.URL.Path) && s.mini.CabinetMoneyBlocked(r.Context(), id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "подтвердите почту — на неё отправлено письмо"})
		return 0, false, false
	}
	return id, web, true
}

func (s *Server) handleMiniMe(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	me := s.mini.MiniMe(ctx, id)
	if web {
		me.ChatSrc, _ = s.mini.CabinetChat()
	}
	writeJSON(w, http.StatusOK, me)
}

// handleMiniAvatar отдаёт фото профиля Telegram владельца пропуска. Ссылка на
// CDN Telegram страницу не нужна: браузер посетителя не ходит к третьим лицам.
func (s *Server) handleMiniAvatar(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	data, ok := s.mini.MiniAvatar(ctx, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// Адрес у всех один, а браузерный кэш пропуск в заголовке не различает:
	// сохранённое фото досталось бы следующему на том же компьютере. Фото
	// кэширует сервер, а страница держит его в памяти до смены аккаунта.
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleMiniMenu(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniMenu(ctx, id, web))
}

func (s *Server) handleMiniAcceptLegal(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniAcceptLegal(ctx, id))
}

func (s *Server) handleMiniSubscription(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniSubscription(ctx, id))
}

func (s *Server) handleMiniGeo(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniGeo(ctx, id))
}

func (s *Server) handleMiniGeoFind(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	q := r.URL.Query()
	writeJSON(w, http.StatusOK, s.mini.MiniGeoFind(ctx, id, MiniGeoSel{Screen: q.Get("screen"), Server: q.Get("server"), Source: q.Get("source"), Country: q.Get("country")}))
}

func (s *Server) handleMiniGeoWatch(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	var req struct {
		Service string `json:"service"`
		On      bool   `json:"on"`
	}
	body, err := readAllLimited(r, 4*1024)
	if err != nil || json.Unmarshal(body, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniGeoWatch(ctx, id, req.Service, req.On))
}

func (s *Server) handleMiniPlans(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if code := strings.TrimSpace(r.URL.Query().Get("link")); code != "" {
		writeJSON(w, http.StatusOK, s.mini.MiniPlanLink(ctx, id, code))
		return
	}
	writeJSON(w, http.StatusOK, s.mini.MiniPlans(ctx, id))
}

func (s *Server) handleMiniTrial(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	// Вошедший через Telegram — тот же проверенный аккаунт, что и в чате.
	// Аккаунт по почте заводится на любой ящик: ему триал выдаётся, только
	// если это включено и почта подтверждена либо аккаунт одобрен
	// администратором. Общий гейт подтверждения почты этот путь не закрывает:
	// одобренному подтверждение не требуется.
	if !s.mini.CabinetTrialAllowed(ctx, id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "пробный период недоступен"})
		return
	}
	writeJSON(w, http.StatusOK, s.mini.MiniTrial(ctx, id))
}

func (s *Server) handleMiniCheckout(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 8*1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		// Plan — код тарифа; пустой (старый фронт из кэша) = «Базовый».
		Plan   string `json:"plan"`
		Months int    `json:"months"`
		Method string `json:"method"`
		// Price — цена, показанная на экране оформления. Пусто у старого
		// фронта из кэша: тогда сверять не с чем и поведение прежнее.
		Price string `json:"price"`
		// P2PInApp — фронт умеет принять реквизиты перевода и чек на месте.
		P2PInApp bool   `json:"p2p_inapp"`
		Pack     string `json:"pack"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	issued := time.Now().Unix()
	res := s.mini.MiniCheckout(ctx, id, req.Plan, req.Months, req.Pack, req.Method, req.Price, web, req.P2PInApp)
	if res.PayURL != "" {
		res.IssuedAt = issued
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMiniTraffic(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniTraffic(ctx, id))
}

// handleMiniAutoPay returns the user's automatic-renewal state.
func (s *Server) handleMiniAutoPay(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniAutoPay(ctx, id))
}

// handleMiniSetAutoPay turns automatic renewal on/off for the user.
func (s *Server) handleMiniSetAutoPay(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4*1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniSetAutoPay(ctx, id, req.On))
}

func (s *Server) handleMiniReferral(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniReferral(ctx, id))
}

func (s *Server) handleMiniPromo(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4*1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniPromo(ctx, id, req.Code, web))
}

func (s *Server) handleMiniTopUpOptions(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniTopUpOptions(ctx, id, web))
}

func (s *Server) handleMiniTopUp(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4*1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		Kopecks int64  `json:"kopecks"`
		Method  string `json:"method"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	issued := time.Now().Unix()
	res := s.mini.MiniTopUp(ctx, id, req.Kopecks, req.Method, web)
	if res.PayURL != "" {
		res.IssuedAt = issued
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMiniP2PCancel(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req struct {
		ReqID jsonID `json:"req_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.ReqID == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniP2PCancel(ctx, id, int64(req.ReqID)))
}

// jsonID — 64-битный идентификатор во входящем JSON: принимается и строкой
// (так его отдаёт сервер), и числом (старая страница из кэша браузера).
type jsonID int64

func (v *jsonID) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*v = 0
		return nil
	}
	// Только цифры: знак и прочее id заявки не бывает.
	if s[0] < '0' || s[0] > '9' {
		return strconv.ErrSyntax
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*v = jsonID(n)
	return nil
}

func (s *Server) handleMiniConnect(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	d := s.mini.MiniConnect(ctx, id)
	if !web {
		d = withOpenLinks(d, openLinkKey(s.mini.MiniBotToken()), time.Now())
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleMiniResetDevices(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniResetDevices(ctx, id))
}

// handleMiniWallet — кошелёк: баланс и прогноз по своему тарифу.
func (s *Server) handleMiniWallet(w http.ResponseWriter, r *http.Request) {
	id, web, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniWallet(ctx, id, web))
}

// handleMiniPayCheck — ручная перепроверка незакрытых счетов человека.
func (s *Server) handleMiniPayCheck(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.miniGuard(w, r)
	if !ok {
		return
	}
	// Тело необязательное: старый фронт из кэша шлёт пустой объект.
	var req struct {
		Since int64 `json:"since"`
	}
	if body, err := readAllLimited(r, 1024); err == nil && len(body) > 0 {
		_ = json.Unmarshal(body, &req)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.mini.MiniPayCheck(ctx, id, req.Since))
}
