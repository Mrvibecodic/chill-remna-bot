package model

import "errors"

// Сведения веб-админки сверх настроек: обзор, активность пользователя,
// итоги грейса, отборы списков.

// AdminResources — ресурсы сервера бота. MemoryScope — container (лимит
// cgroup) или process (память процесса, лимита нет). CPUPercent — nil, если
// загрузку не узнать; LoadAvg — пусто вне Linux.
type AdminResources struct {
	MemoryUsed  int64    `json:"memory_used"`
	MemoryLimit int64    `json:"memory_limit"`
	MemoryScope string   `json:"memory_scope"`
	CPUPercent  *float64 `json:"cpu_percent"`
	Cores       int      `json:"cores"`
	LoadAvg     string   `json:"load_avg"`
}

// AdminExpiringUser — у кого подписка скоро кончится.
type AdminExpiringUser struct {
	User    AdminUserRef `json:"user"`
	Expires string       `json:"expires"`
}

// AdminDashboardExtra — «Обзор» сверх разбивки пользователей.
type AdminDashboardExtra struct {
	// NewToday и New7 — новые пользователи бота за сегодня (по Москве) и
	// за 7 дней с сегодняшним.
	NewToday int `json:"new_today"`
	New7     int `json:"new_7"`
	// ExpiringSoon — ближайшие истекающие (до 5), раньше кончаются — выше.
	ExpiringSoon []AdminExpiringUser `json:"expiring_soon"`
	// AutoPayFailed — включённые автоплатежи с неудачной последней попыткой.
	AutoPayFailed int `json:"autopay_failed"`
	// PayErrors24h — ошибок платежей в журнале за сутки.
	PayErrors24h int `json:"pay_errors_24h"`
	// BackupHours — интервал бэкапа (0 — выключен), BackupLastAt — последний.
	BackupHours  int    `json:"backup_hours"`
	BackupLastAt string `json:"backup_last_at"`
	// UpdateAvailable — ежедневная проверка, сделанная работающей сборкой,
	// видела сборку новее.
	UpdateAvailable bool `json:"update_available"`
}

// AdminAnalyticsMethod — выручка способа оплаты за период (рубли, без оплат
// с баланса) и число оплат.
type AdminAnalyticsMethod struct {
	Method   string  `json:"method"`
	Amount   float64 `json:"amount_rub"`
	Payments int     `json:"payments"`
}

// AdminAnalyticsCurrency — оплаты не в рублях (Stars, валюта Tribute): их
// нельзя сложить с рублями, поэтому — отдельной строкой.
type AdminAnalyticsCurrency struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
	Payments int     `json:"payments"`
}

// AdminAnalyticsExtra — отчёт за период сверх итогов.
type AdminAnalyticsExtra struct {
	Methods []AdminAnalyticsMethod   `json:"methods"`
	Other   []AdminAnalyticsCurrency `json:"other"`
	// Refunds и RefundsRub — возвращённые платежи, проведённые в периоде.
	Refunds    int     `json:"refunds"`
	RefundsRub float64 `json:"refunds_rub"`
	// Churned — подписок кончилось в периоде и не продлено до сих пор (без
	// триала, заблокированных и тех, кто в грейсе).
	Churned int `json:"churned"`
	// Откуда новые клиенты периода: пришли по реферальной ссылке, по
	// приглашению или сами.
	SourceRef    int `json:"source_ref"`
	SourceInvite int `json:"source_invite"`
	SourceSelf   int `json:"source_self"`
	// Trials — триалов взято в периоде, TrialsPaid — из них потом оплатили.
	Trials     int `json:"trials"`
	TrialsPaid int `json:"trials_paid"`
}

// Исход грейса.
const (
	GraceGranted = "granted" // выдан срок: покупка, бонус, выдача админом
	GraceChanged = "changed" // срок изменён в панели
	GraceExpired = "expired" // грейс истёк
	GraceGone    = "gone"    // учётки в панели больше нет
)

// GraceOutcome — законченный грейс.
type GraceOutcome struct {
	TelegramID int64
	StartedAt  string
	EndedAt    string
	Outcome    string
}

// AdminGraceStats — итоги грейсов за период. Paid — во время грейса была
// оплата (покупка, в том числе с баланса); Renewed — срок выдан или изменён
// без оплаты; Expired — грейс истёк; Started — грейсов началось.
type AdminGraceStats struct {
	Started int `json:"started"`
	Paid    int `json:"paid"`
	Renewed int `json:"renewed"`
	Expired int `json:"expired"`
}

// AdminUserActivity — активность пользователя по данным панели. Пустые
// поля — панель их не знает или не отдаёт.
type AdminUserActivity struct {
	Present          bool   `json:"present"`
	OnlineAt         string `json:"online_at,omitempty"`
	FirstConnectedAt string `json:"first_connected_at,omitempty"`
	LastNode         string `json:"last_node,omitempty"`
	LastNodeCountry  string `json:"last_node_country,omitempty"`
	LifetimeBytes    string `json:"lifetime_bytes,omitempty"`
	// Devices — подключённых устройств; DeviceLimit — лимит (0 — без
	// ограничения), DeviceLimitKnown — лимит известен.
	Devices          *int `json:"devices,omitempty"`
	DeviceLimit      int  `json:"device_limit"`
	DeviceLimitKnown bool `json:"device_limit_known"`
	// Requests — последние обращения клиентов за подпиской (панель 3.x);
	// SubOpenedAt и SubUserAgent — то же у старых панелей.
	Requests     []AdminSubRequest `json:"requests,omitempty"`
	SubOpenedAt  string            `json:"sub_opened_at,omitempty"`
	SubUserAgent string            `json:"sub_user_agent,omitempty"`
	AddSub       *AdminUserAddSub  `json:"addsub,omitempty"`
}

type AdminSubRequest struct {
	At        string `json:"at"`
	UserAgent string `json:"user_agent"`
}

// AdminUserAddSub — доп-подписка пользователя в панели.
type AdminUserAddSub struct {
	Username     string `json:"username"`
	Status       string `json:"status"`
	ExpireAt     string `json:"expire_at"`
	URL          string `json:"url,omitempty"`
	TrafficUsed  string `json:"traffic_used_bytes"`
	TrafficLimit string `json:"traffic_limit_bytes"`
}

// ReferralRow — приглашённый: когда пришёл и платил ли.
type ReferralRow struct {
	TelegramID int64
	CreatedAt  string
	Paid       bool
}

// AdminUserReferral — приглашённый в карточке пригласившего.
type AdminUserReferral struct {
	User      AdminUserRef `json:"user"`
	CreatedAt string       `json:"created_at"`
	Paid      bool         `json:"paid"`
}

// AdminUserPromo — активированный пользователем промокод.
type AdminUserPromo struct {
	Code      string `json:"code"`
	CreatedAt string `json:"created_at"`
	Source    string `json:"source,omitempty"`
}

// PaymentFilter — отбор списка платежей. Пустые поля не сужают отбор; From и
// To — даты по Москве (ГГГГ-ММ-ДД, включительно).
type PaymentFilter struct {
	UserID int64
	Status string
	Method string
	Kind   string
	From   string
	To     string
}

// AdminAuditFilter — отбор журнала действий. UserID — действия над этим
// пользователем. From и To приходят датами по Москве (ГГГГ-ММ-ДД,
// включительно); в хранилище уходят моментами RFC3339 в UTC: From — начало
// первого дня, To — начало дня после последнего (не включая).
type AdminAuditFilter struct {
	Source  string
	ActorID int64
	UserID  int64
	From    string
	To      string
}

// ErrAdminBadQuery — негодный отбор или страница в запросе веб-админки:
// ошибка запроса, а не сбой сервера.
var ErrAdminBadQuery = errors.New("invalid query")

// AdminUsersQuery — запрос списка пользователей: поиск, отбор по состоянию
// (AdminUsers*), код тарифа (действующая подписка на нём), сортировка.
type AdminUsersQuery struct {
	Query  string
	Filter string
	Plan   string
	Sort   string
	Page   int
}

// Сортировки списка пользователей; пусто — по умолчанию.
const (
	AdminUsersSortNew     = "new"     // сначала новые
	AdminUsersSortExpires = "expires" // сначала кто раньше кончается
	AdminUsersSortBalance = "balance" // сначала с большим балансом
)
