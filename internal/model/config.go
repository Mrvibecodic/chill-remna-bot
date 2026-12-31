package model

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	DBSQLite   = "sqlite"
	DBPostgres = "postgres"
)

const (
	ModeLocal  = "local"
	ModeRemote = "remote"
)

const (
	InstallDocs   = "docs"
	InstallEGames = "egames"
)

const (
	LangRU = "ru"
	LangEN = "en"
)

// Режимы публичности бота.
const (
	// AccessPublic — вход свободный: любой, кто открыл бота, регистрируется.
	AccessPublic = "public"
	// AccessInvite — вход только по одноразовой ссылке-приглашению
	// (t.me/<bot>?start=inv_<код>), которую генерит админ.
	AccessInvite = "invite"
	// AccessWhitelist — вход только тем, кого админ добавил в белый список.
	AccessWhitelist = "whitelist"
)

// NormalizeAccess приводит режим публичности к валидному значению и держит
// legacy-флаг WhitelistMode в синхроне с новым AccessMode.
//
// Legacy-флаг трактуется как «бот закрыт» (режим не публичный) — так откат на
// старую версию бота, которая знает только WhitelistMode, оставляет бота
// ЗАКРЫТЫМ, а не открывает его всем: приглашённые уже помечены whitelisted и
// проходят и по старой логике. Рассинхрон значений возможен только если конфиг
// писала старая версия — тогда верим её флагу.
func (c *BotConfig) NormalizeAccess() {
	valid := c.AccessMode == AccessPublic || c.AccessMode == AccessInvite || c.AccessMode == AccessWhitelist
	closed := c.AccessMode == AccessWhitelist || c.AccessMode == AccessInvite
	if !valid || c.WhitelistMode != closed {
		switch {
		case c.WhitelistMode && (!valid || c.AccessMode == AccessPublic):
			c.AccessMode = AccessWhitelist
		case !c.WhitelistMode:
			c.AccessMode = AccessPublic
		}
	}
	c.WhitelistMode = c.AccessMode != AccessPublic
}

// AccessClosed сообщает, ограничен ли вход в бота (любой режим кроме
// публичного).
func (c *BotConfig) AccessClosed() bool {
	return c.AccessMode == AccessWhitelist || c.AccessMode == AccessInvite
}

// Invite — одноразовая (или многоразовая) ссылка-приглашение в бота.
// Срок жизни и число регистраций задаёт админ при создании.
type Invite struct {
	Code      string
	MaxUses   int
	Used      int
	ExpiresAt string
	CreatedAt string
	Revoked   bool
	Note      string
}

// InviteUse — человек, пришедший по приглашению.
type InviteUse struct {
	Code       string
	TelegramID int64
	CreatedAt  string
}

// Active сообщает, можно ли ещё активировать приглашение на момент now
// (RFC3339-время в UTC).
func (i *Invite) Active(now time.Time) bool {
	if i == nil || i.Revoked {
		return false
	}
	if i.MaxUses > 0 && i.Used >= i.MaxUses {
		return false
	}
	if i.ExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339, i.ExpiresAt)
		if err == nil && !exp.After(now) {
			return false
		}
	}
	return true
}

// AutoPay — подключённое автосписание: сохранённый в ЮKassa способ оплаты,
// которым бот сам продлевает подписку пользователя.
type AutoPay struct {
	TelegramID int64
	Method     string
	MethodID   string
	Title      string
	Months     int
	Amount     string
	Currency   string
	Enabled    bool
	CreatedAt  string
	LastPayAt  string
	// PaidPeriod — дата окончания подписки, за продление которой уже списали
	// деньги. Защищает от повторного списания за тот же период, если продление
	// в панели не удалось и срок подписки не сдвинулся.
	PaidPeriod string
	NextTryAt  string
	Fails      int
	LastError  string

	// Snapshot — условия последнего продления. Нужен, чтобы заметить, что
	// тариф изменился, и предупредить человека: списание всегда идёт по
	// действующим условиям, а не по замороженным.
	Snapshot *PlanSnapshot
}

type PanelConfig struct {
	Mode        string `json:"mode"`
	InstallType string `json:"install_type"`
	BaseURL     string `json:"base_url"`
	APIToken    string `json:"api_token"`
	Cookie      string `json:"cookie"`
	APIKey      string `json:"api_key"`
}

type BotConfig struct {
	Installed bool            `json:"installed"`
	Language  string          `json:"language"`
	DBKind    string          `json:"db_kind"`
	Panel     PanelConfig     `json:"panel"`
	P2P       P2PConfig       `json:"p2p"`
	Stars     StarsConfig     `json:"stars"`
	YooKassa  YooKassaConfig  `json:"yookassa"`
	CryptoBot CryptoBotConfig `json:"cryptobot"`
	Platega   PlategaConfig   `json:"platega"`
	YooMoney  YooMoneyConfig  `json:"yoomoney"`
	Heleket   HeleketConfig   `json:"heleket"`
	Tribute   TributeConfig   `json:"tribute"`
	Webhook   WebhookConfig   `json:"webhook"`
	Torrent   TorrentConfig   `json:"torrent"`
	Reminders RemindersConfig `json:"reminders"`
	Referral  ReferralConfig  `json:"referral"`
	MoyNalog  MoyNalogConfig  `json:"moynalog"`

	// WhitelistMode — legacy-флаг «вайтлист включён». Оставлен ради обратной
	// совместимости со старыми конфигами и старым UI; актуальное состояние
	// хранится в AccessMode, NormalizeAccess синхронизирует их в обе стороны.
	WhitelistMode bool `json:"whitelist_mode"`
	// AccessMode — режим публичности бота: public / invite / whitelist.
	AccessMode string `json:"access_mode"`
	// RefAccess — в режиме «по приглашениям» реферальная ссылка ref_<id>
	// работает как приглашение: новичок, пришедший по ссылке человека с
	// доступом, получает доступ сам, а пригласивший записывается как обычно.
	RefAccess bool          `json:"ref_access,omitempty"`
	Pricing   Pricing       `json:"pricing"`
	Welcome   WelcomeConfig `json:"welcome"`

	PremiumEmoji map[string]string `json:"premium_emoji"`

	SubscriptionDomain string `json:"subscription_domain"`

	Contact ContactConfig `json:"contact"`

	// MenuButtons — свои кнопки админа в главном меню пользователя: внешние
	// ссылки и мини-аппы.
	MenuButtons MenuButtonsConfig `json:"menu_buttons"`

	Legal LegalConfig `json:"legal"`

	Plan SubscriptionPlan `json:"plan"`

	Trial TrialConfig `json:"trial"`

	// Grace — грейс после окончания оплаченного срока.
	Grace GraceConfig `json:"grace"`
	// GeoCheck — что видят сервисы на нодах: раздел для пользователя.
	GeoCheck GeoCheckConfig `json:"geocheck"`

	UpdateCheck UpdateCheckConfig `json:"update_check"`

	AddSub AddSubConfig `json:"addsub"`

	MiniApp MiniAppConfig `json:"miniapp"`

	// Devices — обзор подключённых устройств на клиентских экранах.
	Devices DevicesConfig `json:"devices"`

	Cabinet CabinetConfig `json:"cabinet"`

	// AdminCabinet is independent of the end-user cabinet and disabled by default.
	AdminCabinet AdminCabinetConfig `json:"admin_cabinet,omitempty"`

	// WebUI — дизайн мини-аппа и веб-кабинета и брендирование страниц.
	WebUI WebUIConfig `json:"webui"`

	Mail MailConfig `json:"mail"`

	Wallet WalletConfig `json:"wallet"`

	// PayAccess — где показывать способы оплаты (Telegram или сайт).
	PayAccess PayAccessConfig `json:"pay_access"`

	// Texts — свои тексты админа (раздел «Тексты бота»).
	Texts TextsConfig `json:"texts"`

	// Backup — только для переезда: раньше настройки бэкапа жили в конфиге,
	// теперь — в своей таблице (backup_state). Новые версии сюда не пишут.
	Backup *BackupConfig `json:"backup,omitempty"`
}

// AdminCabinetConfig is stored inside the encrypted bot configuration.
// PasswordHash is a one-way bcrypt hash; the plaintext is never persisted.
type AdminCabinetConfig struct {
	Enabled        bool   `json:"enabled"`
	Telegram       bool   `json:"telegram"`
	Login          string `json:"login,omitempty"`
	PasswordHash   string `json:"password_hash,omitempty"`
	SessionVersion uint64 `json:"session_version,omitempty"`
	// Path — путь страницы кабинета; пусто — DefaultAdminCabinetPath.
	Path string `json:"path,omitempty"`
	// PasswordOff — вход по логину и паролю выключен; сами они сохраняются.
	PasswordOff bool `json:"password_off,omitempty"`
}

// PasswordLogin — можно ли войти по логину и паролю.
func (c AdminCabinetConfig) PasswordLogin() bool {
	return !c.PasswordOff && c.Login != "" && c.PasswordHash != ""
}

// DefaultAdminCabinetPath — путь кабинета администратора по умолчанию.
const DefaultAdminCabinetPath = "/admin/"

// PagePath — путь, по которому отдаётся страница кабинета.
func (c AdminCabinetConfig) PagePath() string {
	if c.Path == "" {
		return DefaultAdminCabinetPath
	}
	return c.Path
}

// adminPathReserved — первые части путей, которые бот занимает сам.
var adminPathReserved = map[string]bool{"api": true, "webhook": true, "miniapp": true, "brand": true, "flags": true}

// AdminPathShadows — путь веб-кабинета совпадает с путём админ-кабинета или
// лежит внутри него. Запрос сначала проверяется на админ-кабинет, и веб-кабинет
// по такому пути не открылся бы. Обратное (админ-кабинет внутри веб-кабинета,
// например веб-кабинет на «/») не мешает: встроенные файлы веб-кабинета лежат
// без папок, а админ-кабинет занимает только путь с косой чертой в конце.
func AdminPathShadows(adminPath, cabinetPath string) bool {
	return strings.HasPrefix(cabinetPath, adminPath)
}

// NormalizeAdminCabinetPath приводит путь кабинета администратора к виду
// «/часть/…/» и проверяет его: латиница, цифры и . _ ~ -, не занятый ботом
// и такой, чтобы веб-кабинет не оказался по нему или внутри него. Путь по
// умолчанию — пустая строка.
func NormalizeAdminCabinetPath(raw, cabinetPath string) (string, bool) {
	p := strings.Trim(strings.TrimSpace(raw), "/")
	if p == "" || len(p) > 100 {
		return "", false
	}
	parts := strings.Split(p, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._~-", r)) {
				return "", false
			}
		}
	}
	if adminPathReserved[strings.ToLower(parts[0])] {
		return "", false
	}
	p = "/" + p + "/"
	if cabinetPath != "" && AdminPathShadows(p, cabinetPath) {
		return "", false
	}
	if p == DefaultAdminCabinetPath {
		return "", true
	}
	return p, true
}

type AdminWebUser struct {
	ID                  string `json:"id"`
	Username            string `json:"username"`
	Name                string `json:"name"`
	Email               string `json:"email,omitempty"`
	Blocked             bool   `json:"blocked"`
	SubscriptionExpires string `json:"subscription_expires"`
	// Trial — подписка пробная; GraceUntil — до какого времени идёт грейс.
	Trial      bool   `json:"trial,omitempty"`
	GraceUntil string `json:"grace_until,omitempty"`
	// Plan — тариф действующей сделки, Balance — баланс в рублях, CreatedAt —
	// когда пришёл в бот (для строки списка).
	Plan      string `json:"plan,omitempty"`
	Balance   string `json:"balance,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

type AdminAccessResult struct {
	BotApplied          bool `json:"bot_applied"`
	SubscriptionApplied bool `json:"subscription_applied"`
	SubscriptionError   bool `json:"subscription_error"`
	// AddonError — статус доп-подписки не изменён: блокировка или
	// разблокировка подписки применена не полностью, её можно повторить.
	AddonError bool `json:"addon_error"`
}

type AdminDeleteUserResult struct {
	SubscriptionRequested bool `json:"subscription_requested"`
	SubscriptionDeleted   bool `json:"subscription_deleted"`
	// AddonDeleted — доп-подписки в панели больше нет (удалена или не было).
	AddonDeleted    bool `json:"addon_deleted"`
	PaymentsDeleted bool `json:"payments_deleted"`
	RequestsDeleted bool `json:"requests_deleted"`
	UserDeleted     bool `json:"user_deleted"`
}

type AdminPlanDeletePreview struct {
	Name         string `json:"name"`
	ActiveUsers  int    `json:"active_users"`
	AllowedUsers int    `json:"allowed_users"`
	Traffic      bool   `json:"traffic"`
	// Version — отпечаток тарифа: удаление принимается только для него.
	Version string `json:"version"`
}

type AdminGatewaySettings struct {
	Enabled     bool   `json:"enabled"`
	Identifier  string `json:"identifier"`
	SecretSet   bool   `json:"secret_set"`
	SecretHint  string `json:"secret_hint"`
	ReturnURL   string `json:"return_url"`
	Currency    string `json:"currency"`
	Asset       string `json:"asset"`
	AutoPay     bool   `json:"autopay"`
	AutoPayDays int    `json:"autopay_days"`
	Method      int    `json:"method"`
	Subtract    int    `json:"subtract"`
	Lifetime    int    `json:"lifetime"`
}

type AdminGatewayUpdate struct {
	Enabled     *bool   `json:"enabled"`
	Identifier  *string `json:"identifier"`
	Secret      *string `json:"secret"`
	ReturnURL   *string `json:"return_url"`
	Currency    *string `json:"currency"`
	Asset       *string `json:"asset"`
	AutoPay     *bool   `json:"autopay"`
	AutoPayDays *int    `json:"autopay_days"`
	Method      *int    `json:"method"`
	Subtract    *int    `json:"subtract"`
	Lifetime    *int    `json:"lifetime"`
}

type AdminYooMoneySettings struct {
	Enabled          bool   `json:"enabled"`
	Receiver         string `json:"receiver"`
	NotifySecretSet  bool   `json:"notify_secret_set"`
	NotifySecretHint string `json:"notify_secret_hint"`
	TokenSet         bool   `json:"token_set"`
	TokenHint        string `json:"token_hint"`
	ClientID         string `json:"client_id"`
	ClientSecretSet  bool   `json:"client_secret_set"`
	ClientSecretHint string `json:"client_secret_hint"`
	PayType          string `json:"pay_type"`
	ReturnURL        string `json:"return_url"`
}

type AdminYooMoneyUpdate struct {
	Enabled      *bool   `json:"enabled"`
	Receiver     *string `json:"receiver"`
	NotifySecret *string `json:"notify_secret"`
	Token        *string `json:"token"`
	ClientID     *string `json:"client_id"`
	ClientSecret *string `json:"client_secret"`
	PayType      *string `json:"pay_type"`
	ReturnURL    *string `json:"return_url"`
}

type AdminWebPayment struct {
	ID        string       `json:"id"`
	User      AdminUserRef `json:"user"`
	Method    string       `json:"method"`
	Amount    string       `json:"amount"`
	Status    string       `json:"status"`
	CreatedAt string       `json:"created_at"`
	// Kind — вид записи (subscription, topup, trial, grant, balance, pack,
	// pack_refund), PlanName — тариф сделки.
	Kind     string `json:"kind"`
	PlanName string `json:"plan_name"`
}

type AdminWebAnalytics struct {
	Today         float64        `json:"today_rub"`
	Days7         float64        `json:"days_7_rub"`
	Days30        float64        `json:"days_30_rub"`
	Total         float64        `json:"total_rub"`
	Payments      int            `json:"payments"`
	PaymentsToday int            `json:"payments_today"`
	Payments7     int            `json:"payments_7"`
	Payments30    int            `json:"payments_30"`
	Payers        int            `json:"payers"`
	Users         int            `json:"users"`
	Conversion    float64        `json:"conversion"`
	PopularMonths int            `json:"popular_months"`
	PopularCount  int            `json:"popular_count"`
	Methods       map[string]int `json:"methods"`
}

type AdminWebDashboard struct {
	Users        int `json:"users"`
	ActiveCached int `json:"active_cached"`
	TrialCached  int `json:"trial_cached"`
	// Разбивка пользователей бота: группы не пересекаются. Заблокированный
	// считается только заблокированным, ждущий одобрения — только ждущим;
	// NoSub — остальные, у кого нет действующей подписки по данным бота.
	NoSub   int `json:"no_sub"`
	Blocked int `json:"blocked"`
	Pending int `json:"pending"`
	// Expiring — подписка кончается в ближайшие дни (часть действующих).
	Expiring int `json:"expiring"`
	// Grace — в грейсе: оплаченный срок кончился, доступ продлён грейсом.
	Grace        int  `json:"grace"`
	GraceEnabled bool `json:"grace_enabled"`
	// AccessClosed — бот закрыт (приглашения или белый список): только тогда
	// у «ожидают одобрения» есть смысл.
	AccessClosed bool   `json:"access_closed"`
	Panel        string `json:"panel"`
	AdminDashboardExtra
}

type AdminWebPlanAccess struct {
	Mode  string   `json:"mode"`
	Link  string   `json:"link"`
	Items []string `json:"items"`
}

type AdminUserPlanAccess struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type AdminWebPlanImportPreview struct {
	Nonce       string `json:"nonce"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	AccessCount int    `json:"access_count"`
	Overwrite   bool   `json:"overwrite"`
	Base        bool   `json:"base"`
}

type AdminWebPaymentDetail struct {
	AdminWebPayment
	Term                  string        `json:"term"`
	Terms                 []string      `json:"terms,omitempty"`
	Comment               string        `json:"comment"`
	ExternalID            string        `json:"external_id"`
	Snapshot              *PlanSnapshot `json:"snapshot"`
	CanResendSubscription bool          `json:"can_resend_subscription"`
	CanResendReceipt      bool          `json:"can_resend_receipt"`
}

type AdminWebUserPayments struct {
	Items           []AdminWebPayment `json:"items"`
	Total           int               `json:"total"`
	Page            int               `json:"page"`
	Paid            string            `json:"paid"`
	Refunded        string            `json:"refunded"`
	HasBalance      bool              `json:"has_balance"`
	TotalsTruncated bool              `json:"totals_truncated"`
}

type AdminWebP2PRequest struct {
	ID        string       `json:"id"`
	User      AdminUserRef `json:"user"`
	Price     string       `json:"price"`
	Months    int          `json:"months"`
	Purpose   string       `json:"purpose"`
	Status    string       `json:"status"`
	CreatedAt string       `json:"created_at"`
	Receipt   string       `json:"receipt"`
	IsTopUp   bool         `json:"is_topup"`
	// Currency — валюта суммы, PlanName — тариф, Card — реквизит, на который
	// просили перевести, Comment — комментарий (у решённой — причина отказа).
	Currency  string `json:"currency"`
	PlanName  string `json:"plan_name,omitempty"`
	Card      string `json:"card,omitempty"`
	Comment   string `json:"comment,omitempty"`
	DecidedAt string `json:"decided_at,omitempty"`
}

type AdminWebUserDetail struct {
	User                AdminWebUser `json:"user"`
	BlockReason         string       `json:"block_reason,omitempty"`
	CreatedAt           string       `json:"created_at"`
	Whitelisted         bool         `json:"whitelisted"`
	P2PApproved         bool         `json:"p2p_approved"`
	WebApproved         bool         `json:"web_approved"`
	WebDenied           bool         `json:"web_denied"`
	SubscriptionState   string       `json:"subscription_state"`
	SubscriptionStatus  string       `json:"subscription_status,omitempty"`
	SubscriptionExpires string       `json:"subscription_expires,omitempty"`
	SubscriptionURL     string       `json:"subscription_url,omitempty"`
	TrafficUsedBytes    string       `json:"traffic_used_bytes,omitempty"`
	TrafficLimitBytes   string       `json:"traffic_limit_bytes,omitempty"`
	TrafficNextReset    string       `json:"traffic_next_reset,omitempty"`
	// Balance — баланс в рублях, BalanceKopecks — он же для правки;
	// RefEarned — реферальные начисления за всё время, если были.
	Balance        string `json:"balance"`
	BalanceKopecks string `json:"balance_kopecks"`
	RefEarned      string `json:"ref_earned,omitempty"`
	// Plan — тариф действующей сделки; пусто — сделок не было.
	Plan string `json:"plan,omitempty"`
	// Traffic — трафик-тариф: срока у подписки нет.
	Traffic bool `json:"traffic_plan,omitempty"`
	// TrafficBonus — сейчас накинут разовый подарочный трафик.
	TrafficBonus bool              `json:"traffic_bonus,omitempty"`
	Referrer     *AdminUserRef     `json:"referrer,omitempty"`
	Referrals    int               `json:"referrals"`
	AutoPay      *AdminUserAutoPay `json:"autopay,omitempty"`
	// PaidUntil — когда кончился оплаченный срок у того, кто в грейсе.
	PaidUntil string `json:"paid_until,omitempty"`
	// Сведения о пользователе в боте: принятие условий, триал, отправленные
	// напоминания текущего срока (за сколько дней), промокоды, приглашение.
	TermsAcceptedAt string           `json:"terms_accepted_at,omitempty"`
	TrialUsedAt     string           `json:"trial_used_at,omitempty"`
	RemindersSent   []int            `json:"reminders_sent,omitempty"`
	Promos          []AdminUserPromo `json:"promos,omitempty"`
	InviteCode      string           `json:"invite_code,omitempty"`
	InviteAt        string           `json:"invite_at,omitempty"`
}

type AdminGrantPreview struct {
	Nonce           string        `json:"nonce"`
	Snapshot        *PlanSnapshot `json:"snapshot"`
	CurrentExpiry   string        `json:"current_expiry"`
	EstimatedExpiry string        `json:"estimated_expiry"`
	Warnings        []string      `json:"warnings"`
}

type AdminGrantResult struct {
	Partial      bool     `json:"partial,omitempty"`
	ExpireAt     string   `json:"expire_at"`
	AutopayMoved bool     `json:"autopay_moved"`
	ListState    int      `json:"list_state"`
	ClientState  int      `json:"client_state"`
	Warnings     []string `json:"warnings,omitempty"`
}

type AdminBroadcastPreview struct {
	Nonce    string `json:"nonce"`
	Count    int    `json:"count"`
	Audience string `json:"audience"`
}
type AdminBroadcastStatus struct {
	Running   bool   `json:"running"`
	Total     int    `json:"total"`
	Processed int    `json:"processed"`
	Sent      int    `json:"sent"`
	Failed    int    `json:"failed"`
	Gone      int    `json:"gone"`
	Started   string `json:"started,omitempty"`
	Finished  bool   `json:"finished,omitempty"`
	Stage     string `json:"stage,omitempty"`
	Message   string `json:"message,omitempty"`
}

// BackupConfig — бэкап базы по расписанию.
type BackupConfig struct {
	// Hours — интервал в часах из BackupIntervals; 0 — расписание выключено.
	Hours int `json:"hours"`
	// ChatID — куда слать файлы; 0 — админу бота.
	ChatID int64 `json:"chat_id"`
	// Password запирает файл бэкапа. Пока он пуст, бэкапы не создаются.
	Password string `json:"password"`
	// LastAt — время последнего отправленного бэкапа (RFC3339, UTC).
	LastAt string `json:"last_at"`
	// BotToken — токен отдельного бота, который шлёт файлы вместо этого
	// (пусто — шлёт этот бот); BotName — его @username для экрана.
	BotToken string `json:"bot_token,omitempty"`
	BotName  string `json:"bot_name,omitempty"`
	// Guard — метка восстановления базы из бэкапа (nil — не восстанавливали).
	Guard *RestoreGuard `json:"restore_guard,omitempty"`
}

// RestoreGuard — что бот обязан сделать после восстановления базы из бэкапа.
//
// Восстановленная база не знает об оплатах после даты файла, а панель знает.
// Пока сроки не сверены с панелью, автопродление списало бы деньги повторно,
// а сверки оплат выдали бы дни ещё раз. Поэтому: сначала сверка сроков,
// а оплаты, которые сверки найдут по счетам до восстановления, — только админу.
type RestoreGuard struct {
	// At — момент восстановления (RFC3339, UTC). Счета и оплаты звёздами
	// раньше него сверки сами не выдают.
	At string `json:"at"`
	// BackupAt — дата восстановленного файла.
	BackupAt string `json:"backup_at"`
	// Synced — сроки подписок сверены с панелью.
	Synced bool `json:"synced"`
	// Changed — у кого срок в панели разошёлся с файлом: им сверка лимитов
	// не откатывает условия к последней покупке из файла.
	Changed []int64 `json:"changed,omitempty"`
	// Chat — кому написать после перезапуска; Notified — уже написали.
	Chat     int64 `json:"chat"`
	Notified bool  `json:"notified"`
	// AutoPayHeld — автопродление стоит, пока админ не включит его сам:
	// согласие на списания восстанавливается из файла, а человек мог его
	// отозвать уже после даты бэкапа.
	AutoPayHeld bool `json:"autopay_held"`
	// P2PNoted — заявки на перевод из файла дошли до админа.
	P2PNoted bool `json:"p2p_noted,omitempty"`
}

// RestoreAt — момент восстановления базы; ok=false — не восстанавливали.
func (g *RestoreGuard) RestoreAt() (time.Time, bool) {
	if g == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, g.At)
	return t, err == nil
}

// BackupIntervals — допустимые интервалы бэкапа в часах.
var BackupIntervals = []int{1, 2, 4, 6, 12, 24}

// Normalize выключает расписание с недопустимым интервалом.
func (c *BackupConfig) Normalize() {
	for _, h := range BackupIntervals {
		if c.Hours == h {
			return
		}
	}
	c.Hours = 0
}

// TextsConfig — свои тексты админа поверх стандартных.
type TextsConfig struct {
	// Overrides: язык → ключ → свой текст.
	Overrides map[string]map[string]TextOverride `json:"overrides,omitempty"`
	// NotifiedStale — отпечаток набора текстов, о которых админ уже
	// предупреждён «стандартный вариант обновился»: чтобы не повторять.
	NotifiedStale string `json:"notified_stale,omitempty"`
}

// TextOverride — свой текст одного ключа.
type TextOverride struct {
	// Text — текст с переменными в каноническом виде ({plan}).
	Text string `json:"text"`
	// Base — отпечаток стандартного текста на момент правки.
	Base string `json:"base"`
	At   string `json:"at,omitempty"`
}

// Clone возвращает независимую копию конфига.
//
// Нужна на записи в базу. Хранилище получало живой указатель и превращало
// конфиг в JSON уже без замка, а внутри конфига десяток карт, которые админка
// правит под замком: обход карты одновременно с записью в неё убивает процесс
// без всякой возможности перехватить. Копия снимается под замком, дальше в
// хранилище едет она, и записывается ровно то состояние, что было на момент
// снятия.
//
// Круг через JSON выбран намеренно: конфиг и хранится как JSON, то есть круг по
// определению переносит всё, что вообще подлежит сохранению, и не требует
// дописывать копию для каждого нового поля — иначе первое же добавленное поле
// осталось бы поделённым между копиями молча.
func (c *BotConfig) Clone() (*BotConfig, error) {
	if c == nil {
		return nil, nil
	}
	raw, err := c.SnapshotJSON()
	if err != nil {
		return nil, err
	}
	return ConfigFromJSON(raw)
}

// SnapshotJSON и ConfigFromJSON — те же две половины копии, но по отдельности.
// Замок конфига защищает не только конфиг: под ним же лежат хранилище, клиент
// панели и состояния экранов, и берут его на каждом сообщении. Обход карт
// (Marshal) обязан идти под замком, а вот разбор обратно — уже нет, и держать
// на нём общий замок бота незачем.
func (c *BotConfig) SnapshotJSON() ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	return json.Marshal(c)
}

// ConfigFromJSON собирает конфиг из снимка. Пустой снимок — пустой конфиг без
// ошибки: так вызывающему не приходится отличать «конфига нет» от сбоя.
func ConfigFromJSON(raw []byte) (*BotConfig, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out BotConfig
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type UpdateCheckConfig struct {
	Enabled    bool   `json:"enabled"`
	Hour       int    `json:"hour"`
	LastSeenAt string `json:"last_seen_sha"`
	// SeenFrom — сборка бота, которая видела LastSeenAt. После обновления
	// LastSeenAt остаётся прежним до следующей проверки, и сравнивать его
	// с новой сборкой нельзя: «есть обновление» верно, только пока работает
	// та же сборка, что проверяла.
	SeenFrom string `json:"seen_from,omitempty"`
	Init     bool   `json:"init"`
	// Channel selects the update channel / git branch: "stable" (main) or "dev".
	Channel string `json:"channel"`
	// ChannelChosen is false until the admin has explicitly picked a channel.
	// Used for the transitional migration that obliges a choice after update.
	ChannelChosen bool `json:"channel_chosen"`
}

func (c *BotConfig) NormalizeUpdateCheck() {
	u := &c.UpdateCheck
	if !u.Init {
		u.Enabled = true
		u.Hour = 12
		u.Init = true
	}
	if u.Hour < 0 || u.Hour > 23 {
		u.Hour = 12
	}
	if u.Channel != "dev" && u.Channel != "stable" {
		u.Channel = "stable"
	}
}

// AddSubConfig configures the optional second ("add-on") panel subscription B.
// Only squads and traffic are configurable; expiry, reset strategy and device
// limit are inherited from the main subscription A at sync time.
type AddSubConfig struct {
	Enabled        bool     `json:"enabled"`
	UsernameSuffix string   `json:"username_suffix"`
	TrafficGB      int      `json:"traffic_gb"`
	InternalSquads []string `json:"internal_squads"`
	Init           bool     `json:"init"`
	// Name и Description — общие название и описание опции для витрины и
	// экранов подписки; тариф может переопределить их своими (Plan.AddSubName,
	// Plan.AddSubDesc). Пустые — стандартный текст.
	//
	// ⚠ Поля живут в конфиге: предыдущий образ бота при сохранении конфига их
	// молча выбрасывает. Потеря косметическая (тексты вводятся заново), ради
	// неё отдельную таблицу не заводим.
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

func (c *BotConfig) NormalizeAddSub() {
	a := &c.AddSub
	if !a.Init {
		a.Enabled = false
		a.UsernameSuffix = "_addsub"
		a.Init = true
	}
	if a.UsernameSuffix == "" {
		a.UsernameSuffix = "_addsub"
	}
}

type TrialConfig struct {
	Enabled           bool     `json:"enabled"`
	Days              int      `json:"days"`
	TrafficGB         int      `json:"traffic_gb"`
	DeviceLimit       int      `json:"device_limit"`
	InternalSquads    []string `json:"internal_squads"`
	ExternalSquadUUID string   `json:"external_squad_uuid"`
	// Strategy — своя стратегия сброса трафика триала; пусто — как у сетки
	// «Базового» (историческое поведение). ⚠ Поле живёт в конфиге-блобе:
	// старый образ при сохранении конфига его молча выбрасывает — триал
	// вернётся к стратегии сетки. Потеря косметическая.
	Strategy string `json:"strategy,omitempty"`
	// AllowBuy — разрешить покупку тарифа, пока триал ещё идёт. По умолчанию
	// выключено: витрина закрыта до последних суток триала, чтобы его дни не
	// сгорали. ⚠ Поле живёт в конфиге-блобе, старый образ его выбрасывает.
	AllowBuy bool `json:"allow_buy,omitempty"`
	// ResetUnused — возвращать пробный период тем, кто взял его и не
	// воспользовался. ⚠ Поле живёт в конфиге-блобе: старый образ при
	// сохранении конфига его выбрасывает, и возврат просто выключается —
	// уже выданные повторы при этом остаются в силе.
	ResetUnused bool `json:"reset_unused,omitempty"`
	// ResetUnusedPct — порог «не воспользовался»: сколько процентов лимита
	// трафика разрешено потратить. 0 — не потрачено вообще ничего.
	ResetUnusedPct int `json:"reset_unused_pct,omitempty"`
	// ResetUnusedMax — сколько раз одному человеку можно вернуть пробный
	// период. 0 выключает возврат: без потолка тот, кто никогда не купит,
	// крутил бы триал бесконечно.
	ResetUnusedMax int `json:"reset_unused_max,omitempty"`
	// Email — выдавать пробный период и аккаунтам кабинета по почте (только с
	// подтверждённой почтой или одобренным администратором). ⚠ Поле живёт в
	// конфиге-блобе: старый образ его выбрасывает, и триал по почте
	// выключается.
	Email bool `json:"email,omitempty"`
	// AddSub — выдавать доп-подписку вместе с триалом (при включённой общей
	// настройке). По умолчанию выключено. ⚠ Поле живёт в конфиге-блобе, старый
	// образ его выбрасывает.
	AddSub bool `json:"addsub,omitempty"`
}

type SubscriptionPlan struct {
	ActiveInternalSquads []string `json:"active_internal_squads"`
	ExternalSquadUUID    string   `json:"external_squad_uuid"`
}

type ContactConfig struct {
	GroupURL   string `json:"group_url"`
	SupportURL string `json:"support_url"`
	// TermsText — легаси-поле «текст соглашения». Актуальное хранилище —
	// LegalConfig; поле остаётся зеркалом текста соглашения, чтобы откат на
	// старый образ не потерял документ (см. NormalizeLegal).
	TermsText string `json:"terms_text"`
}

// Виды юридических документов бота.
const (
	LegalTerms   = "terms"
	LegalPrivacy = "privacy"
)

// LegalDoc — один документ: текст в боте и/или ссылка на внешнюю страницу.
// Заданными считаются оба варианта: текст показывается сообщением, ссылка —
// кнопкой. Платёжные провайдеры (Platega, ЮKassa) требуют, чтобы документы
// были доступны покупателю до оплаты, а не только в момент покупки.
type LegalDoc struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// Set — задан ли документ хоть как-нибудь.
func (d LegalDoc) Set() bool { return d.Text != "" || d.URL != "" }

// LegalConfig — документы сервиса и места их показа. Каждое место включается
// отдельно: гейт перед покупкой не заменяет кнопку в меню, а требование
// провайдера «документы доступны всегда» не должно вынуждать включать гейт.
type LegalConfig struct {
	Terms   LegalDoc `json:"terms"`
	Privacy LegalDoc `json:"privacy"`

	// InMenu — кнопка «Документы» в главном меню пользователя.
	InMenu bool `json:"in_menu"`
	// GateBuy — экран согласия перед первой покупкой (старое поведение).
	GateBuy bool `json:"gate_buy"`
	// GateStart — экран согласия при первом входе в бота.
	GateStart bool `json:"gate_start"`
	// OnPay — приписка со ссылками на экране способов оплаты.
	OnPay bool `json:"on_pay"`

	// Migrated — легаси-соглашение из ContactConfig уже перенесено. Без флага
	// перенос повторялся бы после каждой очистки документа и воскрешал бы его
	// на следующем запуске (см. NormalizeLegal).
	Migrated bool `json:"migrated"`
	// Mirror — значение, которое мы сами записали в легаси-поле в прошлый раз.
	// По расхождению видно, что текст правили СТАРЫМ образом после отката, и
	// такую правку надо принять, а не затереть.
	Mirror string `json:"mirror"`
}

// LegalItem — документ вместе с его видом (terms/privacy).
type LegalItem struct {
	Kind string
	Doc  LegalDoc
}

// Docs возвращает заданные документы в порядке показа.
func (l LegalConfig) Docs() []LegalItem {
	var out []LegalItem
	if l.Terms.Set() {
		out = append(out, LegalItem{Kind: LegalTerms, Doc: l.Terms})
	}
	if l.Privacy.Set() {
		out = append(out, LegalItem{Kind: LegalPrivacy, Doc: l.Privacy})
	}
	return out
}

// Any — задан ли хоть один документ.
func (l LegalConfig) Any() bool { return l.Terms.Set() || l.Privacy.Set() }

// ConsentRequired — нужно ли вообще спрашивать согласие: без документов
// спрашивать нечего, а без включённого гейта — незачем.
func (l LegalConfig) ConsentRequired() bool { return l.Any() && (l.GateBuy || l.GateStart) }

// NormalizeLegal переносит легаси-соглашение из ContactConfig в LegalConfig и
// держит легаси-поле зеркалом текста соглашения.
//
// Перенос: старый конфиг знал единственный текст, который показывался перед
// первой покупкой, — ровно это поведение и восстанавливается (GateBuy), плюс
// кнопка в меню, раз документ у оператора уже есть.
//
// Зеркало: старый образ читает только Contact.TermsText, и после отката бот
// обязан продолжить показывать соглашение. Обратное направление — текст
// правили старым образом — видно по расхождению с Mirror: такую правку
// принимаем, а не затираем своим значением.
func (c *BotConfig) NormalizeLegal() {
	switch {
	case !c.Legal.Migrated:
		c.Legal.Migrated = true
		if c.Contact.TermsText != "" && c.Legal.Terms.Text == "" {
			c.Legal.Terms.Text = c.Contact.TermsText
			if !c.Legal.GateBuy && !c.Legal.GateStart && !c.Legal.InMenu && !c.Legal.OnPay {
				c.Legal.GateBuy = true
				c.Legal.InMenu = true
			}
		}
	case c.Contact.TermsText != c.Legal.Mirror:
		c.Legal.Terms.Text = c.Contact.TermsText
	}
	c.Contact.TermsText = c.Legal.Terms.Text
	c.Legal.Mirror = c.Legal.Terms.Text
}

type WelcomeConfig struct {
	ImageFileID string          `json:"image_file_id"`
	ImageURL    string          `json:"image_url"`
	Text        string          `json:"text"`
	Entities    json.RawMessage `json:"entities"`
}

var PlanMonths = []int{1, 3, 6, 12}

const (
	P2PAwaiting  = "awaiting"
	P2PSubmitted = "submitted"
	P2PApproved  = "approved"
	P2PRejected  = "rejected"
)

const (
	PayMethodP2P       = "p2p"
	PayMethodStars     = "stars"
	PayMethodYooKassa  = "yookassa"
	PayMethodCryptoBot = "cryptobot"
	PayMethodPlatega   = "platega"
	PayMethodYooMoney  = "yoomoney"
	PayMethodHeleket   = "heleket"
	PayMethodTribute   = "tribute"
	PayMethodBalance   = "balance"
	// PayMethodTrial — запись о выданном пробном периоде. Денег за ней нет:
	// все выборки «человек нам платил» обязаны её исключать.
	PayMethodTrial = "trial"
	// PayMethodGrant — подписка, выданная администратором без оплаты. Это
	// сделка (по ней продлевают и сверяют лимиты), но не деньги: выборки
	// выручки и «человек платил» обязаны её исключать.
	PayMethodGrant = "grant"
)

const (
	PaymentPaid     = "paid"
	PaymentRejected = "rejected"
	// PaymentRefunded — деньги возвращены плательщику. Все выборки платежей
	// фильтруют по PaymentPaid, поэтому возвращённый платёж автоматически
	// перестаёт считаться выручкой, закрывать тариф «только новым» и открывать
	// «только действующим». Доступ при этом НЕ отзывается: возврат мог сделать
	// сам админ по договорённости — решение остаётся за человеком.
	PaymentRefunded = "refunded"
)

type StarsConfig struct {
	Enabled bool        `json:"enabled"`
	Prices  map[int]int `json:"prices"`
}

type YooKassaConfig struct {
	Enabled   bool           `json:"enabled"`
	ShopID    string         `json:"shop_id"`
	SecretKey string         `json:"secret_key"`
	ReturnURL string         `json:"return_url"`
	Currency  string         `json:"currency"`
	Prices    map[int]string `json:"prices"`
	// AutoPay включает автопродление: при оплате бот просит ЮKassa сохранить
	// способ оплаты, а потом сам списывает деньги перед окончанием подписки.
	// Требует, чтобы в личном кабинете ЮKassa магазину были включены
	// автоплатежи (рекуррентные платежи).
	AutoPay bool `json:"autopay"`
	// AutoPayDays — за сколько дней до конца подписки списывать (0 = в день
	// окончания). Нормализуется в диапазон 0..14.
	AutoPayDays int `json:"autopay_days"`
}

// NormalizeYooKassa приводит настройки автосписания к валидным значениям.
func (c *BotConfig) NormalizeYooKassa() {
	y := &c.YooKassa
	if y.AutoPayDays < 0 {
		y.AutoPayDays = 0
	}
	if y.AutoPayDays > 14 {
		y.AutoPayDays = 14
	}
}

// AutoPayMaxFails — после скольких неудачных попыток подряд автосписание
// выключается само (пользователю приходит уведомление).
const AutoPayMaxFails = 3

type Payment struct {
	ID         int64
	TelegramID int64
	Method     string
	Months     int
	Amount     string
	Status     string
	Comment    string
	ExtID      string
	CreatedAt  string

	// Snapshot — условия, на которых платёж был проведён (см. PlanSnapshot).
	Snapshot *PlanSnapshot
}

type PendingInvoice struct {
	ID         int64
	Method     string
	ExtID      string
	TelegramID int64
	Months     int
	CreatedAt  string
	Resolved   bool

	Purpose string

	Kopecks int64

	Snapshot *PlanSnapshot
}

type P2PConfig struct {
	Enabled bool `json:"enabled"`
	// OpenForAll делает перевод обычным способом оплаты: реквизиты выдаются
	// всем сразу, без ручного одобрения каждого пользователя админом.
	// Скриншот и подтверждение платежа админом при этом остаются.
	OpenForAll bool           `json:"open_for_all"`
	Cards      []string       `json:"cards"`
	Rotate     bool           `json:"rotate"`
	RotateIdx  int            `json:"rotate_idx"`
	Prices     map[int]string `json:"prices"`
	Currency   string         `json:"currency"`
	SquadUUID  string         `json:"squad_uuid"`
}

type User struct {
	TelegramID      int64
	Username        string
	FirstName       string
	P2PApproved     bool
	Blocked         bool
	CreatedAt       string
	TermsAcceptedAt string
	TrialUsedAt     string
	// TrialResets — сколько раз бот возвращал этому человеку неиспользованный
	// пробный период. В выгрузке нужен обязательно: без него смена движка БД
	// (SQLite↔Postgres идёт через Export/Import) обнуляла бы потолок повторов
	// и раздавала всем ещё круг бесплатных триалов.
	TrialResets int
	// TrafficBonus — разовый подарочный трафик, если он сейчас накинут.
	TrafficBonus *TrafficBonus

	SubExpireAt string

	NotifyKind string

	NotifySent string

	Balance int64

	ReferredBy   int64
	RefBonusPaid bool
	// RefOnPay — разовые бонусы приглашения ждут первой оплаты приглашённого,
	// даже в режиме «за регистрацию» (аккаунт по почте, вход в кабинет до
	// ручной проверки).
	RefOnPay    bool
	RefEarned   int64
	Whitelisted bool
	WebApproved bool
	// WebDenied: админ явно отклонил заявку на вход в веб-кабинет. Пока флаг
	// стоит, повторные заявки админу не шлются, а юзер при попытке входа видит
	// «доступ отклонён». Снимается ручным одобрением (adm:wok).
	WebDenied bool

	// Snapshot — условия действующей подписки. Локальной сущности подписки у
	// бота нет, истина в панели; снимок нужен, чтобы знать, что именно
	// продано, и уметь это восстановить.
	Snapshot *PlanSnapshot

	// SessEpoch — поколение пропусков этого аккаунта. Растёт при смене пароля
	// и при привязке Telegram: выданные ранее пропуска живут семь суток, и без
	// счётчика смена пароля не выбивала бы того, кто уже сидит в кабинете.
	SessEpoch int
}

type P2PRequest struct {
	ID         int64
	TelegramID int64
	Months     int
	Price      string
	Status     string
	Screenshot string
	Comment    string
	CreatedAt  string
	DecidedAt  string
	// Card — выданные по заявке реквизиты. Пусто у заявок, созданных до
	// появления поля: для них повторный показ выдаёт карту по ротации, как
	// раньше.
	Card string
	// Purpose — P2PPurposeTopUp у пополнения баланса, пусто у покупки.
	// Kopecks — сумма пополнения; админ может исправить её до одобрения.
	Purpose string
	Kopecks int64

	Snapshot *PlanSnapshot
}

// P2PPurposeTopUp — назначение заявки на перевод «пополнение баланса».
const P2PPurposeTopUp = "topup"

// IsTopUp — заявка на пополнение баланса, а не на покупку подписки.
func (r *P2PRequest) IsTopUp() bool { return r != nil && r.Purpose == P2PPurposeTopUp }

type WebhookConfig struct {
	Enabled         bool   `json:"enabled"`
	ListenAddr      string `json:"listen_addr"`
	PublicBaseURL   string `json:"public_base_url"`
	RemnawaveSecret string `json:"remnawave_secret"`
	Domain          string `json:"domain"`
	TLS             bool   `json:"tls"`
}

// TorrentConfig — реакция бота на отчёты торрент-блокера панели
// (вебхук torrent_blocker.report плагина ноды).
type TorrentConfig struct {
	NotifyAdmin bool `json:"notify_admin"`
	NotifyUser  bool `json:"notify_user"`
	// UnblockText/UnblockEntities — заданный админом текст сообщения о снятии
	// блокировки (с телеграмным форматированием 1-в-1, как у приветствия).
	// Пустой текст = стандартное сообщение из i18n.
	UnblockText     string          `json:"unblock_text"`
	UnblockEntities json.RawMessage `json:"unblock_entities"`
	Init            bool            `json:"init"`
	// StrikeLimit — сколько нарушений за 30 дней автоматически отключают
	// подписку. 0 — политика выключена (значение по умолчанию: отключать
	// платящего человека без ведома владельца бот сам не должен).
	StrikeLimit int `json:"strike_limit"`
}

// NormalizeTorrent включает оба уведомления по умолчанию для конфигов,
// созданных до появления настройки.
func (c *BotConfig) NormalizeTorrent() {
	t := &c.Torrent
	if t.Init {
		return
	}
	t.NotifyAdmin = true
	t.NotifyUser = true
	t.Init = true
}

type CryptoBotConfig struct {
	Enabled  bool   `json:"enabled"`
	Token    string `json:"token"`
	Currency string `json:"currency"`
	Asset    string `json:"asset"`
}

type PayLogEntry struct {
	ID         int64
	ExtID      string
	TelegramID int64
	Method     string
	Stage      string
	Detail     string
	CreatedAt  string
}

// TorrentReport — запись журнала торрент-блокера (одна на каждый отчёт
// панели torrent_blocker.report).
type TorrentReport struct {
	ID              int64
	TelegramID      int64
	Username        string
	Node            string
	IP              string
	Protocol        string
	Inbound         string
	Source          string
	Destination     string
	BlockSeconds    int
	WillUnblockAt   string
	UnblockNotified bool
	CreatedAt       string
}

type RemindersConfig struct {
	Enabled         bool  `json:"enabled"`
	DaysList        []int `json:"days_list"`
	TrialEnabled    bool  `json:"trial_enabled"`
	TrialDaysBefore int   `json:"trial_days_before"`
	Init            bool  `json:"init"`
}

func (c *BotConfig) NormalizeReminders() {
	r := &c.Reminders
	if r.Init {
		return
	}
	r.Enabled = true
	r.DaysList = []int{3, 1}
	r.TrialEnabled = true
	r.TrialDaysBefore = 1
	r.Init = true
}

var ReminderWindows = []int{7, 3, 1}

func (r RemindersConfig) HasReminderDay(d int) bool {
	for _, x := range r.DaysList {
		if x == d {
			return true
		}
	}
	return false
}

type ReferralConfig struct {
	Enabled    bool   `json:"enabled"`
	BonusKind  string `json:"bonus_kind"`
	BonusValue int    `json:"bonus_value"`
	OnFirstPay bool   `json:"on_first_pay"`
	// InviteeKind/InviteeValue: a welcome bonus for the invited friend
	// ("" = off, balance, days). Paid together with the referrer bonus (once).
	InviteeKind  string `json:"invitee_kind"`
	InviteeValue int    `json:"invitee_value"`
	// Percent: share of every invitee payment credited to the referrer balance.
	Percent int  `json:"percent"`
	Init    bool `json:"init"`
}

func (c *BotConfig) NormalizeReferral() {
	r := &c.Referral
	if !r.Init {
		r.Enabled = false
		r.BonusKind = ReferralBonusBalance
		r.BonusValue = 50
		r.OnFirstPay = true
		r.Init = true
	}
	if r.BonusKind != ReferralBonusBalance && r.BonusKind != ReferralBonusDays {
		r.BonusKind = ReferralBonusBalance
	}
	if r.BonusValue < 0 {
		r.BonusValue = 0
	}
	if r.InviteeKind != ReferralBonusBalance && r.InviteeKind != ReferralBonusDays {
		r.InviteeKind = ""
	}
	if r.InviteeValue < 0 {
		r.InviteeValue = 0
	}
	if r.Percent < 0 {
		r.Percent = 0
	}
	if r.Percent > 100 {
		r.Percent = 100
	}
}

const (
	ReferralBonusBalance = "balance"
	ReferralBonusDays    = "days"
)

type PromoCode struct {
	Code      string
	Kind      string
	Value     int
	MaxUses   int
	Used      int
	ExpiresAt string
	CreatedAt string
	// Disabled — код отключён админом: активировать его нельзя, но он и все
	// его активации остаются на месте, и код можно включить обратно.
	Disabled bool
}

// PromoRedemption — одна активация промокода: кто, когда и откуда.
type PromoRedemption struct {
	TelegramID int64
	CreatedAt  string
	// Source — где активировали (PromoSource*); пусто — активация записана до
	// того, как место стали запоминать, или перенесена импортом.
	Source string
}

// Место активации промокода.
const (
	PromoSourceBot     = "bot"
	PromoSourceMiniApp = "miniapp"
	PromoSourceWeb     = "web"
)

const (
	PromoKindBalance = "balance"
	PromoKindDays    = "days"
	// PromoKindTraffic — РАЗОВЫЙ подарок трафика, значение в ГБ. Потолок в
	// панели поднимается, и бот забирает прибавку обратно, как только панель
	// обнулит счётчик расхода: иначе при стратегии MONTH подарок «+100 ГБ»
	// повторялся бы каждый месяц оплаченного года.
	PromoKindTraffic = "traffic"
	// PromoKindTrafficPeriod — ПОСТОЯННАЯ прибавка к потолку: те же гигабайты
	// сверх тарифа в каждом периоде, пока человек не оплатит следующий срок.
	//
	// Старый образ бота обоих видов не знает и уводит их в ветку баланса:
	// человек получит рубли вместо гигабайтов. Поэтому коды на трафик заводить
	// только после того, как обновление прижилось.
	PromoKindTrafficPeriod = "traffic_period"
)

type MoyNalogConfig struct {
	Enabled     bool   `json:"enabled"`
	Login       string `json:"login"`
	Password    string `json:"password"`
	ServiceName string `json:"service_name"`
}

type PlategaConfig struct {
	Enabled    bool   `json:"enabled"`
	MerchantID string `json:"merchant_id"`
	Secret     string `json:"secret"`
	Method     int    `json:"method"`
	ReturnURL  string `json:"return_url"`
}

// YooMoneyConfig — переводы на кошелёк ЮMoney через форму quickpay.
// Способ продаётся, только когда заданы все три секрета: номер кошелька,
// секрет HTTP-уведомлений и токен API (им проверяется оплата по метке).
type YooMoneyConfig struct {
	Enabled bool `json:"enabled"`
	// Receiver — номер кошелька-получателя.
	Receiver string `json:"receiver"`
	// NotifySecret — секрет из настроек HTTP-уведомлений кошелька.
	NotifySecret string `json:"notify_secret"`
	// Token — OAuth-токен API кошелька (история операций, номер счёта).
	Token string `json:"token"`
	// ClientID / ClientSecret — приложение, зарегистрированное владельцем на
	// yoomoney.ru, через которое бот получает токен. Секрет нужен только
	// приложениям «с проверкой подлинности».
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// PayType — чем платит покупатель: AC (карта) или PC (кошелёк ЮMoney).
	PayType   string `json:"pay_type"`
	ReturnURL string `json:"return_url"`
}

// Ready — все секреты на месте: без любого из них способ не включается.
func (c YooMoneyConfig) Ready() bool {
	return c.Receiver != "" && c.NotifySecret != "" && c.Token != ""
}

// HeleketConfig — крипто-шлюз Heleket. Счёт выставляется в валюте прайса
// (₽), клиент выбирает криптовалюту и сеть уже на странице оплаты.
type HeleketConfig struct {
	Enabled    bool   `json:"enabled"`
	MerchantID string `json:"merchant_id"`
	// APIKey — ПЛАТЁЖНЫЙ ключ мерчанта. У выплат в Heleket ключ отдельный,
	// перепутанный не пройдёт ни в запросах, ни при проверке вебхука.
	APIKey string `json:"api_key"`
	// ToCurrency — криптовалюта, в которую Heleket конвертирует полученные
	// средства (например USDT — защита от волатильности). Пусто — как настроено
	// в личном кабинете мерчанта.
	ToCurrency string `json:"to_currency"`
	// Subtract — какой процент комиссии сети платит клиент (0..100). Указатель
	// намеренно: у обычного int ноль неотличим от «не задано», и вариант
	// «комиссию платит магазин» молча превратился бы в дефолт.
	Subtract *int `json:"subtract"`
	// Lifetime — срок жизни счёта в секундах (300..43200), 0 — дефолт 3600.
	Lifetime  int    `json:"lifetime"`
	ReturnURL string `json:"return_url"`
}

// Значения по умолчанию для Heleket.
const (
	HeleketDefaultSubtract = 100
	HeleketDefaultLifetime = 3600
	HeleketMinLifetime     = 300
	HeleketMaxLifetime     = 43200
)

// SubtractOrDefault — процент комиссии, который платит клиент.
func (c HeleketConfig) SubtractOrDefault() int {
	if c.Subtract == nil {
		return HeleketDefaultSubtract
	}
	v := *c.Subtract
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// LifetimeOrDefault — срок жизни счёта в пределах, которые принимает Heleket.
func (c HeleketConfig) LifetimeOrDefault() int {
	if c.Lifetime < HeleketMinLifetime || c.Lifetime > HeleketMaxLifetime {
		return HeleketDefaultLifetime
	}
	return c.Lifetime
}

type TributeConfig struct {
	Enabled bool   `json:"enabled"`
	APIKey  string `json:"api_key"`
	// PayURL — ссылка на подписку Tribute тарифа «Базовый».
	PayURL string `json:"pay_url"`
	// Links — привязки тарифов к подпискам Tribute. По subscription_id из
	// вебхука бот узнаёт, какой тариф оплачен. Подписка без привязки выдаёт
	// «Базовый» по периоду — пока у самого «Базового» не задан ID подписки.
	// У тарифа одна текущая подписка и сколько угодно прежних (Old).
	Links []TributeLink `json:"links,omitempty"`
}

// TributeLink — подписка Tribute, продающая тариф.
type TributeLink struct {
	Plan  string `json:"plan"`
	SubID int64  `json:"sub_id"`
	// Name и Periods — название и периоды подписки на момент привязки, для
	// экрана админки. На выдачу не влияют.
	Name    string   `json:"name,omitempty"`
	Periods []string `json:"periods,omitempty"`
	// URL — ссылка оплаты тарифа. У «Базового» не используется: его ссылка —
	// PayURL.
	URL string `json:"url,omitempty"`
	// Old — прежняя подписка тарифа (тариф перепривязали или отвязали):
	// кнопки оплаты у неё нет, но продления её подписчиков по-прежнему выдают
	// тариф — они платят именно за него.
	Old bool `json:"old,omitempty"`
}

// Clone — копия с собственным срезом привязок: конфиг читают без замка.
func (c TributeConfig) Clone() TributeConfig {
	if c.Links != nil {
		links := make([]TributeLink, len(c.Links))
		for i, l := range c.Links {
			l.Periods = append([]string(nil), l.Periods...)
			links[i] = l
		}
		c.Links = links
	}
	return c
}

// LinkFor — текущая привязка тарифа или nil.
func (c TributeConfig) LinkFor(plan string) *TributeLink {
	for i := range c.Links {
		if c.Links[i].Plan == plan && !c.Links[i].Old {
			return &c.Links[i]
		}
	}
	return nil
}

// LinkBySub — привязка подписки Tribute (текущая или прежняя) или nil.
func (c TributeConfig) LinkBySub(subID int64) *TributeLink {
	if subID == 0 {
		return nil
	}
	for i := range c.Links {
		if c.Links[i].SubID == subID {
			return &c.Links[i]
		}
	}
	return nil
}

// StrictSubs — задан ли ID подписки у «Базового». Тогда подписки без
// привязки не выдают ничего: их продают чужие каналы автора.
func (c TributeConfig) StrictSubs() bool {
	l := c.LinkFor(PlanCodeBase)
	return l != nil && l.SubID != 0
}

// MiniAppConfig toggles the Telegram Mini App / web cabinet. Disabled by
// default; when off, the /api/miniapp/* routes and static app are not served.
type MiniAppConfig struct {
	Enabled bool `json:"enabled"`
	Init    bool `json:"init"`
}

// WalletConfig управляет кошельком. TopUp — можно ли класть деньги на баланс:
// у владельца бота это способ не собирать чужие деньги вперёд и не разбирать
// потом требования вернуть неистраченное. Оплата с баланса при выключенном
// пополнении ОСТАЁТСЯ: на баланс приходят реферальные начисления и промокоды,
// и их надо чем-то тратить.
type WalletConfig struct {
	TopUp bool `json:"topup"`
	Init  bool `json:"init"`
	// HideForecast прячет блок «На сколько хватит» в кошельке. Нулевое
	// значение — блок показан, как до появления настройки.
	HideForecast bool `json:"hide_forecast,omitempty"`
}

type AdminWebWallet struct {
	TopUp        bool   `json:"topup"`
	HideForecast bool   `json:"hide_forecast"`
	HeldKopecks  string `json:"held_kopecks"`
	Holders      int    `json:"holders"`
}

// PayAccessConfig — способы оплаты, снятые с одного из мест: Telegram (чат и
// мини-апп) или сайт (веб-кабинет). Хранятся именно снятые: у конфигов без
// настройки списки пустые, и всё показывается везде, как раньше.
type PayAccessConfig struct {
	TelegramOff []string `json:"telegram_off,omitempty"`
	WebOff      []string `json:"web_off,omitempty"`
}

type AdminWebPayAccessItem struct {
	Method  string `json:"method"`
	Enabled bool   `json:"enabled"`
}

type AdminWebSquads struct {
	Internal      map[string]string `json:"internal"`
	External      map[string]string `json:"external"`
	InternalKnown bool              `json:"internal_known"`
	ExternalKnown bool              `json:"external_known"`
}

// NormalizeWallet включает пополнение для всех, кто обновился с версии без
// этой настройки: молча заморозить чужие балансы обновлением образа нельзя.
func (c *BotConfig) NormalizeWallet() {
	if !c.Wallet.Init {
		c.Wallet.TopUp = true
		c.Wallet.Init = true
	}
}

func (c *BotConfig) NormalizeMiniApp() {
	if !c.MiniApp.Init {
		c.MiniApp.Enabled = false
		c.MiniApp.Init = true
	}
}

// DevicesConfig — что человек видит про свои подключённые устройства. Панель
// отдаёт по каждому отпечаток, платформу, версию ОС, модель и две даты; какие
// из них показывать клиенту, решает владелец бота: отпечаток никому ни о чём
// не говорит, а кому-то он единственный способ опознать устройство, когда
// клиент не прислал ни модели, ни платформы.
type DevicesConfig struct {
	// List — показывать сам список (иначе остаётся только счётчик, как было
	// до появления обзора).
	List     bool `json:"list"`
	Platform bool `json:"platform"`
	Model    bool `json:"model"`
	// UA — подпись клиентского приложения из заголовка User-Agent.
	UA    bool `json:"ua"`
	HWID  bool `json:"hwid"`
	Dates bool `json:"dates"`
	Init  bool `json:"init"`
	// UAInit — отметка, что поле «приложение» уже разбиралось. Оно появилось
	// позже остальных, и у тех, кто успел обновиться на версию без него,
	// общий Init уже выставлен: без отдельной отметки приложение осталось бы
	// выключенным навсегда, хотя владелец его не выключал.
	UAInit bool `json:"ua_init"`
}

// AnyField — есть ли хоть одно поле к показу. Список из строк «Устройство»
// без единой приметы не помогает никому, поэтому при пустом наборе обзор
// не выводится вовсе.
func (d DevicesConfig) AnyField() bool {
	return d.Platform || d.Model || d.UA || d.HWID || d.Dates
}

// Show — показывать ли обзор устройств на клиентских экранах.
func (d DevicesConfig) Show() bool { return d.List && d.AnyField() }

// NormalizeDevices включает обзор тем, кто обновился с версии без этой
// настройки: платформа, модель и даты. Отпечаток по умолчанию скрыт — он
// техническая строка и на экране только мешает, пока владелец сам его не
// включит.
func (c *BotConfig) NormalizeDevices() {
	if !c.Devices.Init {
		c.Devices.List = true
		c.Devices.Platform = true
		c.Devices.Model = true
		c.Devices.UA = true
		c.Devices.Dates = true
		c.Devices.HWID = false
		c.Devices.Init = true
		c.Devices.UAInit = true
		return
	}
	// Разовое включение приложения тем, кто настроен ещё без этого поля.
	if !c.Devices.UAInit {
		c.Devices.UA = true
		c.Devices.UAInit = true
	}
}

// CabinetConfig toggles the web cabinet (a browser site, not inside Telegram)
// and the URL path it is served at. Disabled by default.
type CabinetConfig struct {
	Enabled bool   `json:"enabled"`
	Path    string `json:"path"`
	// Approval gates new web sign-ins requiring admin approval:
	// "" / "off" (none), "tg", "email", "all".
	Approval string `json:"approval"`
	// Branding / privacy: page <title>, meta description, favicon URL, and an
	// anti-fingerprint mode (randomize markers so the cabinet is harder to
	// identify as this bot).
	Title   string `json:"title"`
	Desc    string `json:"desc"`
	Favicon string `json:"favicon"`
	AntiFP  bool   `json:"anti_fp"`
	// TGLoginNew — вход через Telegram новой библиотекой Telegram (в @BotFather
	// включён Login Widget с Redirect URIs); false — прежний виджет. Временный
	// переключатель на переход: старый виджет Telegram выключает только тем
	// ботам, у которых в @BotFather включён новый способ.
	TGLoginNew bool `json:"tg_login_new,omitempty"`
	// ChatSrc — адрес скрипта стороннего чата поддержки: страница кабинета
	// подключает его сама. ChatAll — чат виден и на экране входа; false —
	// только вошедшему.
	ChatSrc string `json:"chat_src,omitempty"`
	ChatAll bool   `json:"chat_all,omitempty"`
	// SessionVer — поколение выданных пропусков. Ключ подписи выведен из токена
	// бота и не меняется даже при перезапуске, а в самом пропуске нет ни
	// идентификатора, ни срока отзыва — поэтому «разлогинить всех» делается
	// только поднятием этого числа. Пропуска прежнего поколения перестают
	// приниматься немедленно.
	SessionVer int  `json:"session_ver,omitempty"`
	Init       bool `json:"init"`
}

// WebUIConfig — какой дизайн отдают мини-апп и веб-кабинет и как брендированы
// страницы. Нулевое значение — классический дизайн, как до появления выбора:
// существующие установки после обновления не меняются.
type WebUIConfig struct {
	// Design — "classic" (прежний) или "minimal" (новый).
	Design string `json:"design,omitempty"`
	// Theme — тема по умолчанию для нового дизайна: "auto" (как в Telegram или
	// в системе), "light", "dark". Человек может переключить её сам.
	Theme string `json:"theme,omitempty"`
	// Name — название сервиса в шапке страниц.
	Name string `json:"name,omitempty"`
	// Accent — фирменный цвет кнопок, #rrggbb. Пусто — цвет дизайна.
	Accent string `json:"accent,omitempty"`
	// Логотип задаётся ссылкой или загрузкой в бота. Загруженный хранится
	// идентификатором файла Telegram (байты скачиваются при первом показе) и
	// перекрывает ссылку. Второй логотип — для тёмной темы: светлый знак на
	// тёмном фоне часто нужен отдельно.
	LogoURL      string `json:"logo_url,omitempty"`
	LogoFile     string `json:"logo_file,omitempty"`
	LogoDarkURL  string `json:"logo_dark_url,omitempty"`
	LogoDarkFile string `json:"logo_dark_file,omitempty"`
	LogoData     []byte `json:"logo_data,omitempty"`
	LogoDarkData []byte `json:"logo_dark_data,omitempty"`
	// HideBest — не отмечать в мини-аппе и кабинете срок с лучшей ценой за
	// месяц (плашка «Выгодно»). Нулевое значение — плашка есть, как раньше.
	HideBest bool `json:"hide_best,omitempty"`
}

// Дизайны и темы веб-интерфейса.
const (
	WebDesignClassic = "classic"
	WebDesignMinimal = "minimal"

	WebThemeAuto  = "auto"
	WebThemeLight = "light"
	WebThemeDark  = "dark"
)

// Normalized возвращает копию с допустимыми значениями: неизвестный дизайн —
// классический, неизвестная тема — автоматическая, цвет — только #rrggbb.
func (w WebUIConfig) Normalized() WebUIConfig {
	if w.Design != WebDesignMinimal {
		w.Design = WebDesignClassic
	}
	switch w.Theme {
	case WebThemeLight, WebThemeDark:
	default:
		w.Theme = WebThemeAuto
	}
	w.Accent = NormalizeHexColor(w.Accent)
	return w
}

// NormalizeHexColor приводит цвет к виду #rrggbb; всё прочее — пустая строка.
// Цвет попадает в CSS страницы, поэтому пропускается только этот вид.
func NormalizeHexColor(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return ""
		}
	}
	return "#" + s
}

// Cabinet approval modes.
const (
	CabinetApprovalOff   = "off"
	CabinetApprovalTG    = "tg"
	CabinetApprovalEmail = "email"
	CabinetApprovalAll   = "all"
)

func (c *BotConfig) NormalizeCabinet() {
	cab := &c.Cabinet
	if !cab.Init {
		cab.Enabled = false
		cab.Path = "/cabinet/"
		cab.Init = true
	}
	p := strings.TrimSpace(cab.Path)
	if p == "" {
		p = "/cabinet/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	cab.Path = p
	switch cab.Approval {
	case CabinetApprovalTG, CabinetApprovalEmail, CabinetApprovalAll:
	default:
		cab.Approval = CabinetApprovalOff
	}
}

// Режимы доставки писем.
const (
	MailModeSMTP = "smtp"
	MailModeAPI  = "api"
)

// Как шифруется соединение с почтовым сервером.
const (
	MailTLSStartTLS = "starttls" // 587: открытое соединение, апгрейд командой
	MailTLSImplicit = "tls"      // 465: TLS с первого байта
	MailTLSNone     = "none"     // только для сервера в той же приватной сети
)

// DefaultMailAPIURL — приёмник по умолчанию для режима «внешний API».
// Совместимые шлюзы отличаются только адресом, поэтому он настраивается.
const DefaultMailAPIURL = "https://api.resend.com/emails"

// MailConfig — доставка писем кабинета: подтверждение адреса и сброс пароля.
//
// Два режима намеренно: SMTP закрывает и собственный сервер, и любой
// коммерческий релей (у всех он есть), а «внешний API» нужен там, где
// исходящий 25/465/587 закрыт хостером наглухо и остаётся только HTTPS.
//
// Выключенная почта — рабочее состояние: кабинет тогда живёт как раньше, без
// подтверждения и без восстановления пароля.
type MailConfig struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	// From — адрес отправителя, FromName — подпись перед ним. Имя лучше не
	// оставлять пустым: без него письмо приходит от голого адреса и чаще
	// попадает в спам.
	From     string `json:"from"`
	FromName string `json:"from_name"`

	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	TLS      string `json:"tls"`

	APIKey string `json:"api_key"`
	APIURL string `json:"api_url"`
}

// MailReady — настроек хватает, чтобы попытаться отправить письмо.
func (m MailConfig) MailReady() bool {
	if !m.Enabled || m.From == "" {
		return false
	}
	if m.Mode == MailModeAPI {
		return m.APIKey != ""
	}
	return m.Host != ""
}

// NormalizeMail приводит режим, порт и шифрование к допустимым значениям.
//
// Порт выводится из способа шифрования, а не наоборот: админ выбирает «465 или
// 587» кнопкой, и вводить второе число тем же руками — лишний шанс ошибиться.
func (c *BotConfig) NormalizeMail() {
	m := &c.Mail
	m.From = strings.TrimSpace(m.From)
	m.FromName = strings.TrimSpace(m.FromName)
	m.Host = strings.TrimSpace(m.Host)
	m.APIURL = strings.TrimSpace(m.APIURL)
	switch m.Mode {
	case MailModeAPI:
	default:
		m.Mode = MailModeSMTP
	}
	switch m.TLS {
	case MailTLSImplicit, MailTLSNone:
	default:
		m.TLS = MailTLSStartTLS
	}
	if m.Port <= 0 || m.Port > 65535 {
		if m.TLS == MailTLSImplicit {
			m.Port = 465
		} else {
			m.Port = 587
		}
	}
}

// Назначения одноразовых ссылок из писем.
const (
	EmailPurposeVerify = "verify" // подтверждение адреса
	EmailPurposeReset  = "reset"  // сброс забытого пароля
)

// EmailToken — одноразовая ссылка из письма.
//
// В базе лежит только Hash (SHA-256 от самого значения): значение уходит
// человеку в письме и больше нигде не хранится, поэтому утечка базы не даёт
// войти в чужой кабинет и не даёт сменить чужой пароль.
type EmailToken struct {
	Hash      string
	TgID      int64
	Purpose   string
	Email     string
	CreatedAt string
	ExpiresAt string
	UsedAt    string
}

// WebUser is an email+password account for the web cabinet. TgID is a synthetic
// negative identity that maps the account into the bot's telegram-id-keyed
// system (so it can buy/manage like any user); it never collides with a real
// Telegram id (those are positive).
type WebUser struct {
	TgID      int64
	Email     string
	PassHash  string
	CreatedAt string
	// VerifiedAt — когда подтверждён адрес. Пустая строка = не подтверждён:
	// такому аккаунту закрыты покупка, пополнение, промокод и доступ к
	// тарифам «по списку», потому что все они завязаны на почту.
	VerifiedAt string
	// PrevTgID — прежний номер аккаунта, если он переехал на телеграмный при
	// привязке Telegram; 0 — не переезжал. По нему работают старые
	// реферальные ссылки.
	PrevTgID int64
}
