package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

// ErrUnauthorized — вебхук не прошёл проверку подписи. Обработчик отдаёт на
// него 401, а не 500: платёжки (в частности Tribute) сутки повторяют доставку
// при 5xx, а ретраить заведомо чужой запрос незачем.
var ErrUnauthorized = errors.New("webhook: unauthorized")

// ErrBadWebhookPayload identifies invalid webhook data and is returned as 400.
var ErrBadWebhookPayload = errors.New("webhook: invalid payload")

// ErrRetryLater — штатная просьба повторить доставку (операция ещё не видна
// в API провайдера). Обработчик отвечает 500, как и на сбой, но в лог пишет
// предупреждение, а не ошибку.
var ErrRetryLater = errors.New("webhook: retry later")

type Handlers interface {
	Healthy(ctx context.Context) error

	HandleYooKassaWebhook(ctx context.Context, body []byte) (handled bool, err error)

	HandleCryptoBotWebhook(ctx context.Context, signatureHex string, body []byte) (handled bool, err error)

	HandleRemnawaveWebhook(ctx context.Context, signatureHex string, body []byte) (handled bool, err error)

	HandlePlategaWebhook(ctx context.Context, merchantID, secret string, body []byte) (handled bool, err error)

	HandleHeleketWebhook(ctx context.Context, body []byte) (handled bool, err error)

	HandleTributeWebhook(ctx context.Context, signatureHex string, body []byte) (handled bool, err error)

	// ЮMoney: уведомление о переводе (form-urlencoded), поля формы оплаты для
	// страницы /webhook/yoomoney/pay/<метка>, форма запроса разрешения и
	// редирект с кодом авторизации.
	HandleYooMoneyWebhook(ctx context.Context, form url.Values) (handled bool, err error)
	YooMoneyPayForm(ctx context.Context, label string) (action string, fields [][2]string, ok bool)
	YooMoneyAuthForm(state string) (action string, fields [][2]string, ok bool)
	HandleYooMoneyOAuth(ctx context.Context, state, code, errCode string) (message string)
}

type Server struct {
	log              *slog.Logger
	handlers         Handlers
	srv              *http.Server
	domain           string
	cacheDir         string
	mini             MiniProvider
	authLimiter      *rateLimiter
	moneyLimiter     *rateLimiter
	readLimiter      *rateLimiter
	adminReadLimiter *rateLimiter
	adminLoginFails  *rateLimiter
	staticDir        string
	// allowPlainHTTP снимает требование HTTPS целиком. Нужен установкам, чей
	// прокси не выставляет X-Forwarded-Proto: до этой правки у них всё
	// работало по открытому HTTP молча, и апдейт не должен их ронять.
	allowPlainHTTP bool
	tgKeys         *tgJWKS
	tgUsed         *tgReplay
	tgAlgWarn      atomic.Int64
	adminMu        sync.Mutex
	adminSessions  map[[32]byte]adminSession
	adminPreauth   map[[32]byte]adminPreauth
	// adminSessionFile — передача сеансов админки через перезапуск при
	// обновлении (admin_session_store.go).
	adminSessionFile string
}

// SetMiniApp wires the Mini App data provider. Routes read it live, so it may
// be set after construction (before Run). When nil or disabled, /api/miniapp/*
// and the static app return 404.
func (s *Server) SetMiniApp(p MiniProvider) { s.mini = p }

func (s *Server) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)
	mux.HandleFunc("GET /flags/{code}", s.handleFlag)
	mux.HandleFunc("POST /webhook/yookassa", s.handleYooKassa)
	mux.HandleFunc("POST /webhook/cryptobot", s.handleCryptoBot)
	mux.HandleFunc("POST /webhook/remnawave", s.handleRemnawave)
	mux.HandleFunc("POST /webhook/platega", s.handlePlatega)
	mux.HandleFunc("POST /webhook/heleket", s.handleHeleket)
	mux.HandleFunc("POST /webhook/tribute", s.handleTribute)
	mux.HandleFunc("POST /webhook/yoomoney", s.handleYooMoney)
	// Страницы ЮMoney живут под /webhook/: установки за своим прокси часто
	// пробрасывают к боту только этот префикс (так советует экран «Вебхуки»).
	mux.HandleFunc("GET /webhook/yoomoney/pay/{label}", s.handleYooMoneyPay)
	mux.HandleFunc("GET /webhook/yoomoney/auth", s.handleYooMoneyAuth)
	mux.HandleFunc("GET /webhook/yoomoney/oauth", s.handleYooMoneyOAuth)

	mux.HandleFunc("POST /api/miniapp/auth", s.handleMiniAuth)
	mux.HandleFunc("GET /api/miniapp/me", s.handleMiniMe)
	mux.HandleFunc("GET /api/miniapp/avatar", s.handleMiniAvatar)
	mux.HandleFunc("GET /api/miniapp/menu", s.handleMiniMenu)
	mux.HandleFunc("POST /api/miniapp/legal/accept", s.handleMiniAcceptLegal)
	mux.HandleFunc("GET /api/miniapp/subscription", s.handleMiniSubscription)
	mux.HandleFunc("GET /api/miniapp/geocheck", s.handleMiniGeo)
	mux.HandleFunc("GET /api/miniapp/geocheck/find", s.handleMiniGeoFind)
	mux.HandleFunc("POST /api/miniapp/geocheck/watch", s.handleMiniGeoWatch)
	mux.HandleFunc("GET /api/miniapp/plans", s.handleMiniPlans)
	mux.HandleFunc("GET /api/miniapp/traffic", s.handleMiniTraffic)
	mux.HandleFunc("POST /api/miniapp/trial", s.handleMiniTrial)
	mux.HandleFunc("POST /api/miniapp/checkout", s.handleMiniCheckout)
	mux.HandleFunc("GET /api/miniapp/referral", s.handleMiniReferral)
	mux.HandleFunc("POST /api/miniapp/promo", s.handleMiniPromo)
	mux.HandleFunc("GET /api/miniapp/topup/options", s.handleMiniTopUpOptions)
	mux.HandleFunc("POST /api/miniapp/topup", s.handleMiniTopUp)
	mux.HandleFunc("GET /api/miniapp/connect", s.handleMiniConnect)
	mux.HandleFunc("POST /api/miniapp/devices/reset", s.handleMiniResetDevices)
	mux.HandleFunc("GET /api/miniapp/autopay", s.handleMiniAutoPay)
	mux.HandleFunc("POST /api/miniapp/autopay", s.handleMiniSetAutoPay)
	mux.HandleFunc("GET /api/miniapp/wallet", s.handleMiniWallet)
	mux.HandleFunc("POST /api/miniapp/paycheck", s.handleMiniPayCheck)
	mux.HandleFunc("GET /miniapp/", s.handleMiniStatic)
	mux.HandleFunc("GET "+openLinkPath+"{token}", s.handleMiniOpen)
	mux.HandleFunc("GET /brand/logo", s.handleBrandLogo)
	mux.HandleFunc("GET /brand/logo-dark", s.handleBrandLogo)
	mux.HandleFunc("GET /api/cabinet/config", s.handleCabinetConfig)
	mux.HandleFunc("GET /api/admin/config", s.handleAdminConfig)
	mux.HandleFunc("POST /api/admin/auth/password", s.handleAdminPassword)
	mux.HandleFunc("GET /api/admin/auth/csrf", s.handleAdminCSRF)
	mux.HandleFunc("POST /api/admin/auth/telegram", s.handleAdminTelegram)
	mux.HandleFunc("GET /api/admin/session", s.handleAdminSession)
	mux.HandleFunc("GET /api/admin/bot-language", s.handleAdminBotLanguage)
	mux.HandleFunc("POST /api/admin/bot-language", s.handleAdminBotLanguageSave)
	mux.HandleFunc("GET /api/admin/users", s.handleAdminUsers)
	mux.HandleFunc("GET /api/admin/access-requests", s.handleAdminAccessRequests)
	mux.HandleFunc("POST /api/admin/access-requests/decide", s.handleAdminAccessDecision)
	mux.HandleFunc("GET /api/admin/panel-user-search", s.handleAdminPanelUserSearch)
	mux.HandleFunc("GET /api/admin/users/{id}", s.handleAdminUserDetail)
	mux.HandleFunc("GET /api/admin/users/{id}/unlink", s.handleAdminUnlinkPreview)
	mux.HandleFunc("POST /api/admin/users/{id}/unlink", s.handleAdminUnlink)
	mux.HandleFunc("POST /api/admin/users/{id}/link", s.handleAdminLink)
	mux.HandleFunc("GET /api/admin/users/{id}/payments", s.handleAdminUserPayments)
	mux.HandleFunc("GET /api/admin/users/{id}/torrent", s.handleAdminUserTorrentReports)
	mux.HandleFunc("POST /api/admin/users/{id}/access", s.handleAdminUserAccess)
	mux.HandleFunc("POST /api/admin/users/{id}/traffic-limit", s.handleAdminUserTraffic)
	mux.HandleFunc("GET /api/admin/users/{id}/traffic-limit", s.handleAdminUserTrafficPreview)
	mux.HandleFunc("GET /api/admin/users/{id}/plan-access", s.handleAdminUserPlanAccess)
	mux.HandleFunc("POST /api/admin/users/{id}/plan-access", s.handleAdminUserPlanAccess)
	mux.HandleFunc("GET /api/admin/users/{id}/device-limit", s.handleAdminUserDeviceLimit)
	mux.HandleFunc("POST /api/admin/users/{id}/device-limit", s.handleAdminUserDeviceLimit)
	mux.HandleFunc("GET /api/admin/users/{id}/squads", s.handleAdminUserSquads)
	mux.HandleFunc("POST /api/admin/users/{id}/squads", s.handleAdminUserSquads)
	mux.HandleFunc("POST /api/admin/users/{id}/external-squad", s.handleAdminUserExternalSquad)
	mux.HandleFunc("GET /api/admin/users/{id}/expiry", s.handleAdminUserExpiry)
	mux.HandleFunc("POST /api/admin/users/{id}/expiry", s.handleAdminUserExpiry)
	mux.HandleFunc("POST /api/admin/users/{id}/extend", s.handleAdminUserExtend)
	mux.HandleFunc("POST /api/admin/users/{id}/traffic-reset", s.handleAdminUserTrafficReset)
	mux.HandleFunc("GET /api/admin/users/{id}/devices", s.handleAdminUserDevices)
	mux.HandleFunc("POST /api/admin/users/{id}/devices/reset", s.handleAdminUserDevicesReset)
	mux.HandleFunc("POST /api/admin/users/{id}/message", s.handleAdminUserMessage)
	mux.HandleFunc("POST /api/admin/users/{id}/balance", s.handleAdminUserBalance)
	mux.HandleFunc("POST /api/admin/users/{id}/whitelist", s.handleAdminUserWhitelist)
	mux.HandleFunc("POST /api/admin/users/{id}/p2p", s.handleAdminUserP2P)
	mux.HandleFunc("POST /api/admin/users/{id}/delete", s.handleAdminUserDelete)
	mux.HandleFunc("POST /api/admin/users/{id}/cabinet", s.handleAdminUserCabinetApproval)
	mux.HandleFunc("POST /api/admin/users/{id}/grant/preview", s.handleAdminGrantPreview)
	mux.HandleFunc("GET /api/admin/users/{id}/grant-options", s.handleAdminGrantOptions)
	mux.HandleFunc("POST /api/admin/users/{id}/grant/commit", s.handleAdminGrantCommit)
	mux.HandleFunc("GET /api/admin/promos", s.handleAdminPromos)
	mux.HandleFunc("POST /api/admin/promos", s.handleAdminPromoCreate)
	mux.HandleFunc("POST /api/admin/promos/delete", s.handleAdminPromoDelete)
	mux.HandleFunc("GET /api/admin/menu-buttons", s.handleAdminMenuButtons)
	mux.HandleFunc("POST /api/admin/menu-buttons", s.handleAdminMenuButtonsSave)
	mux.HandleFunc("POST /api/admin/promos/disabled", s.handleAdminPromoDisabled)
	mux.HandleFunc("GET /api/admin/promos/uses", s.handleAdminPromoUses)
	mux.HandleFunc("GET /api/admin/plans", s.handleAdminPlans)
	mux.HandleFunc("POST /api/admin/plans", s.handleAdminPlanCreate)
	mux.HandleFunc("POST /api/admin/plans/{code}/delete", s.handleAdminPlanDelete)
	mux.HandleFunc("GET /api/admin/plans/{code}/delete-preview", s.handleAdminPlanDeletePreview)
	mux.HandleFunc("GET /api/admin/payments", s.handleAdminPayments)
	mux.HandleFunc("GET /api/admin/payment-log", s.handleAdminPaymentLog)
	mux.HandleFunc("POST /api/admin/payment-log/export", s.handleAdminPaymentLogExport)
	mux.HandleFunc("GET /api/admin/payment-log/errors", s.handleAdminPaymentErrorSummary)
	mux.HandleFunc("POST /api/admin/payment-log/errors/export", s.handleAdminPaymentErrorReport)
	mux.HandleFunc("GET /api/admin/analytics", s.handleAdminAnalytics)
	mux.HandleFunc("GET /api/admin/analytics/period", s.handleAdminAnalyticsPeriod)
	mux.HandleFunc("GET /api/admin/dashboard", s.handleAdminDashboard)
	mux.HandleFunc("GET /api/admin/pending-counts", s.handleAdminPendingCounts)
	mux.HandleFunc("GET /api/admin/client-preview", s.handleAdminClientPreview)
	mux.HandleFunc("GET /api/admin/client-preview/image", s.handleAdminClientPreviewImage)
	mux.HandleFunc("GET /api/admin/system-status", s.handleAdminSystemStatus)
	mux.HandleFunc("GET /api/admin/database", s.handleAdminDatabaseStatus)
	mux.HandleFunc("POST /api/admin/database", s.handleAdminDatabaseSwitch)
	mux.HandleFunc("POST /api/admin/reconfigure", s.handleAdminReconfigure)
	mux.HandleFunc("GET /api/admin/panel-log", s.handleAdminPanelLog)
	mux.HandleFunc("GET /api/admin/updates", s.handleAdminUpdates)
	mux.HandleFunc("POST /api/admin/updates", s.handleAdminUpdatesSave)
	mux.HandleFunc("GET /api/admin/updates/check", s.handleAdminUpdateCheck)
	mux.HandleFunc("POST /api/admin/updates/start", s.handleAdminUpdateStart)
	mux.HandleFunc("GET /api/admin/miniapp", s.handleAdminMiniApp)
	mux.HandleFunc("POST /api/admin/miniapp", s.handleAdminMiniAppSave)
	mux.HandleFunc("GET /api/admin/user-cabinet", s.handleAdminUserCabinet)
	mux.HandleFunc("POST /api/admin/user-cabinet", s.handleAdminUserCabinetSave)
	mux.HandleFunc("POST /api/admin/user-cabinet/revoke", s.handleAdminUserCabinetRevoke)
	mux.HandleFunc("GET /api/admin/backup", s.handleAdminBackup)
	mux.HandleFunc("POST /api/admin/backup", s.handleAdminBackupEdit)
	mux.HandleFunc("POST /api/admin/backup/download", s.handleAdminBackupDownload)
	mux.HandleFunc("POST /api/admin/backup/send", s.handleAdminBackupSend)
	mux.HandleFunc("POST /api/admin/backup/destination", s.handleAdminBackupDestination)
	mux.HandleFunc("POST /api/admin/backup/restore/preview", s.handleAdminRestorePreview)
	mux.HandleFunc("POST /api/admin/backup/restore/apply", s.handleAdminRestoreApply)
	mux.HandleFunc("POST /api/admin/backup/restore/autopay", s.handleAdminRestoreAutoPay)
	mux.HandleFunc("GET /api/admin/moynalog", s.handleAdminMoyNalog)
	mux.HandleFunc("POST /api/admin/moynalog", s.handleAdminMoyNalogSave)
	mux.HandleFunc("GET /api/admin/web-ui", s.handleAdminWebUI)
	mux.HandleFunc("POST /api/admin/web-ui", s.handleAdminWebUISave)
	mux.HandleFunc("POST /api/admin/web-ui/logo/{variant}", s.handleAdminWebUILogo)
	mux.HandleFunc("GET /api/admin/torrent", s.handleAdminTorrent)
	mux.HandleFunc("POST /api/admin/torrent", s.handleAdminTorrentSave)
	mux.HandleFunc("GET /api/admin/torrent/reports", s.handleAdminTorrentReports)
	mux.HandleFunc("GET /api/admin/torrent/counts", s.handleAdminTorrentCounts)
	mux.HandleFunc("POST /api/admin/torrent/actions/{action}", s.handleAdminTorrentAction)
	mux.HandleFunc("POST /api/admin/torrent/text", s.handleAdminTorrentText)
	mux.HandleFunc("POST /api/admin/torrent/test", s.handleAdminTorrentTest)
	mux.HandleFunc("GET /api/admin/mail", s.handleAdminMail)
	mux.HandleFunc("POST /api/admin/mail", s.handleAdminMailSave)
	mux.HandleFunc("POST /api/admin/mail/test", s.handleAdminMailTest)
	mux.HandleFunc("GET /api/admin/texts", s.handleAdminTexts)
	mux.HandleFunc("POST /api/admin/texts", s.handleAdminTextChange)
	mux.HandleFunc("GET /api/admin/p2p/settings", s.handleAdminP2PSettings)
	mux.HandleFunc("POST /api/admin/p2p/settings", s.handleAdminP2PSettingsSave)
	mux.HandleFunc("GET /api/admin/webhook", s.handleAdminWebhook)
	mux.HandleFunc("GET /api/admin/webhook/guide", s.handleAdminWebhookGuide)
	mux.HandleFunc("POST /api/admin/webhook", s.handleAdminWebhookSave)
	mux.HandleFunc("POST /api/admin/webhook/apply", s.handleAdminWebhookApply)
	mux.HandleFunc("GET /api/admin/panel", s.handleAdminPanel)
	mux.HandleFunc("GET /api/admin/panel/check", s.handleAdminPanelCheck)
	mux.HandleFunc("POST /api/admin/panel", s.handleAdminPanelSave)
	mux.HandleFunc("POST /api/admin/panel/subdomain", s.handleAdminPanelSubdomain)
	mux.HandleFunc("GET /api/admin/tribute/links", s.handleAdminTributeLinks)
	mux.HandleFunc("POST /api/admin/tribute/links", s.handleAdminTributeChange)
	mux.HandleFunc("GET /api/admin/tribute/subscriptions", s.handleAdminTributeSubscriptions)
	mux.HandleFunc("GET /api/admin/stars", s.handleAdminStars)
	mux.HandleFunc("POST /api/admin/stars", s.handleAdminStarsSave)
	mux.HandleFunc("GET /api/admin/stars/refunds", s.handleAdminStarsRefundOffers)
	mux.HandleFunc("POST /api/admin/stars/refunds", s.handleAdminStarsRefund)
	mux.HandleFunc("POST /api/admin/rsimport/preview", s.handleAdminRSPreview)
	mux.HandleFunc("POST /api/admin/rsimport/apply", s.handleAdminRSApply)
	mux.HandleFunc("GET /api/admin/audit", s.handleAdminAudit)
	mux.HandleFunc("GET /api/admin/welcome", s.handleAdminWelcome)
	mux.HandleFunc("POST /api/admin/welcome", s.handleAdminWelcomeSave)
	mux.HandleFunc("POST /api/admin/welcome/image", s.handleAdminWelcomeImage)
	mux.HandleFunc("GET /api/admin/banners", s.handleAdminBanners)
	mux.HandleFunc("GET /api/admin/emojis", s.handleAdminEmojis)
	mux.HandleFunc("POST /api/admin/emojis", s.handleAdminEmojis)
	mux.HandleFunc("GET /api/admin/banners/{key}/image", s.handleAdminBannerImage)
	mux.HandleFunc("POST /api/admin/banners/{key}/image", s.handleAdminBannerUpload)
	mux.HandleFunc("POST /api/admin/banners/{key}/reset", s.handleAdminBannerReset)
	mux.HandleFunc("POST /api/admin/panel-log/clear", s.handleAdminPanelLogClear)
	mux.HandleFunc("POST /api/admin/plans/{code}/move", s.handleAdminPlanMove)
	mux.HandleFunc("GET /api/admin/plans/{code}/access", s.handleAdminPlanAccess)
	mux.HandleFunc("POST /api/admin/plans/{code}/access", s.handleAdminPlanAccessSave)
	mux.HandleFunc("POST /api/admin/plans/{code}/access/link", s.handleAdminPlanLinkRegen)
	mux.HandleFunc("POST /api/admin/plans/{code}/squads", s.handleAdminPlanSquadsSave)
	mux.HandleFunc("POST /api/admin/plans/{code}/addsub", s.handleAdminPlanAddSubSave)
	mux.HandleFunc("POST /api/admin/plans/{code}/traffic", s.handleAdminTrafficEdit)
	mux.HandleFunc("GET /api/admin/plans/{code}/export", s.handleAdminPlanExport)
	mux.HandleFunc("POST /api/admin/plans/import/preview", s.handleAdminPlanImportPreview)
	mux.HandleFunc("POST /api/admin/plans/import/commit", s.handleAdminPlanImportCommit)
	mux.HandleFunc("GET /api/admin/addsub", s.handleAdminAddSub)
	mux.HandleFunc("POST /api/admin/addsub", s.handleAdminAddSubSave)
	mux.HandleFunc("GET /api/admin/addsub/sync", s.handleAdminAddSubSync)
	mux.HandleFunc("POST /api/admin/addsub/sync", s.handleAdminAddSubSyncStart)
	mux.HandleFunc("GET /api/admin/wallet", s.handleAdminWallet)
	mux.HandleFunc("POST /api/admin/wallet", s.handleAdminWalletSave)
	mux.HandleFunc("GET /api/admin/payments/{id}", s.handleAdminPayment)
	mux.HandleFunc("POST /api/admin/payments/{id}/resend-subscription", s.handleAdminResendSubscription)
	mux.HandleFunc("POST /api/admin/payments/{id}/resend-receipt", s.handleAdminResendReceipt)
	mux.HandleFunc("GET /api/admin/pay-access", s.handleAdminPayAccess)
	mux.HandleFunc("POST /api/admin/pay-access", s.handleAdminPayAccessSave)
	mux.HandleFunc("GET /api/admin/legal", s.handleAdminLegal)
	mux.HandleFunc("POST /api/admin/legal", s.handleAdminLegalSave)
	mux.HandleFunc("POST /api/admin/legal/reset-consent", s.handleAdminLegalReset)
	mux.HandleFunc("GET /api/admin/trial", s.handleAdminTrial)
	mux.HandleFunc("POST /api/admin/trial", s.handleAdminTrialSave)
	mux.HandleFunc("POST /api/admin/trial/quick", s.handleAdminTrialQuick)
	mux.HandleFunc("GET /api/admin/trial/squads", s.handleAdminTrialSquads)
	mux.HandleFunc("POST /api/admin/trial/squads", s.handleAdminTrialSquadsSave)
	mux.HandleFunc("GET /api/admin/geocheck", s.handleAdminGeoCheck)
	mux.HandleFunc("GET /api/admin/geocheck/preview", s.handleAdminGeoPreview)
	mux.HandleFunc("GET /api/admin/geocheck/texts", s.handleAdminGeoTexts)
	mux.HandleFunc("GET /api/admin/geocheck/reputation", s.handleAdminGeoReputation)
	mux.HandleFunc("GET /api/admin/geocheck/nodes/{node}", s.handleAdminGeoReport)
	mux.HandleFunc("POST /api/admin/geocheck", s.handleAdminGeoCheckSave)
	mux.HandleFunc("POST "+adminGeoFindPath, s.handleAdminGeoFind)
	mux.HandleFunc("POST /api/admin/geocheck/run", s.handleAdminGeoCheckRun)
	mux.HandleFunc("GET /api/admin/grace", s.handleAdminGrace)
	mux.HandleFunc("POST /api/admin/grace", s.handleAdminGraceSave)
	mux.HandleFunc("GET /api/admin/p2p", s.handleAdminP2PList)
	mux.HandleFunc("GET /api/admin/p2p/{id}/receipt", s.handleAdminP2PReceipt)
	mux.HandleFunc("POST /api/admin/p2p/{id}/approve", s.handleAdminP2PApprove)
	mux.HandleFunc("POST /api/admin/p2p/{id}/reject", s.handleAdminP2PReject)
	mux.HandleFunc("POST /api/admin/p2p/{id}/amount", s.handleAdminP2PAmount)
	mux.HandleFunc("POST /api/admin/plans/{code}/enabled", s.handleAdminPlanEnabled)
	mux.HandleFunc("POST /api/admin/plans/{code}/text", s.handleAdminPlanText)
	mux.HandleFunc("POST /api/admin/plans/{code}/pricing", s.handleAdminPlanPricing)
	mux.HandleFunc("POST /api/admin/plans/base/quick", s.handleAdminBasePlanQuick)
	mux.HandleFunc("GET /api/admin/broadcast", s.handleAdminBroadcastStatus)
	mux.HandleFunc("POST /api/admin/broadcast/preview", s.handleAdminBroadcastPreview)
	mux.HandleFunc("POST /api/admin/broadcast/test", s.handleAdminBroadcastTest)
	mux.HandleFunc("POST /api/admin/broadcast/start", s.handleAdminBroadcastStart)
	mux.HandleFunc("POST /api/admin/broadcast/stop", s.handleAdminBroadcastStop)
	mux.HandleFunc("GET /api/admin/referral", s.handleAdminReferral)
	mux.HandleFunc("POST /api/admin/referral", s.handleAdminReferralSave)
	mux.HandleFunc("GET /api/admin/referral/top", s.handleAdminReferralTop)
	mux.HandleFunc("GET /api/admin/reminders", s.handleAdminReminders)
	mux.HandleFunc("POST /api/admin/reminders", s.handleAdminRemindersSave)
	mux.HandleFunc("GET /api/admin/devices", s.handleAdminDevices)
	mux.HandleFunc("POST /api/admin/devices", s.handleAdminDevicesSave)
	mux.HandleFunc("GET /api/admin/contacts", s.handleAdminContacts)
	mux.HandleFunc("POST /api/admin/contacts", s.handleAdminContactsSave)
	mux.HandleFunc("GET /api/admin/gateways/{kind}", s.handleAdminGateway)
	mux.HandleFunc("POST /api/admin/gateways/{kind}", s.handleAdminGatewaySave)
	mux.HandleFunc("POST /api/admin/gateways/heleket/probe", s.handleAdminHeleketProbe)
	mux.HandleFunc("GET /api/admin/yoomoney", s.handleAdminYooMoney)
	mux.HandleFunc("POST /api/admin/yoomoney", s.handleAdminYooMoneySave)
	mux.HandleFunc("POST /api/admin/yoomoney/auth-url", s.handleAdminYooMoneyAuthURL)
	mux.HandleFunc("POST /api/admin/yoomoney/verify", s.handleAdminYooMoneyVerify)
	mux.HandleFunc("GET /api/admin/access-mode", s.handleAdminAccessMode)
	mux.HandleFunc("POST /api/admin/access-mode", s.handleAdminAccessModeSave)
	mux.HandleFunc("POST /api/admin/access-mode/ref", s.handleAdminRefAccessSave)
	mux.HandleFunc("GET /api/admin/whitelist", s.handleAdminWhitelist)
	mux.HandleFunc("POST /api/admin/whitelist/add", s.handleAdminWhitelistAdd)
	mux.HandleFunc("POST /api/admin/whitelist/clear", s.handleAdminWhitelistClear)
	mux.HandleFunc("POST /api/admin/whitelist/{id}/remove", s.handleAdminWhitelistRemove)
	mux.HandleFunc("GET /api/admin/blocklist", s.handleAdminBlocklist)
	mux.HandleFunc("POST /api/admin/blocklist/import", s.handleAdminBlocklistImport)
	mux.HandleFunc("POST /api/admin/blocklist/clear", s.handleAdminBlocklistClear)
	mux.HandleFunc("GET /api/admin/invites", s.handleAdminInvites)
	mux.HandleFunc("POST /api/admin/invites", s.handleAdminInviteCreate)
	mux.HandleFunc("POST /api/admin/invites/{code}/revoke", s.handleAdminInviteRevoke)
	mux.HandleFunc("POST /api/admin/invites/{code}/delete", s.handleAdminInviteDelete)
	mux.HandleFunc("GET /api/admin/invites/{code}/uses", s.handleAdminInviteUses)
	mux.HandleFunc("POST /api/admin/users/export", s.handleAdminUsersExport)
	mux.HandleFunc("GET /api/admin/users/{id}/activity", s.handleAdminUserActivity)
	mux.HandleFunc("GET /api/admin/users/{id}/referrals", s.handleAdminUserReferrals)
	mux.HandleFunc("GET /api/admin/p2p/history", s.handleAdminP2PHistory)
	mux.HandleFunc("POST /api/admin/logout", s.handleAdminLogout)
	mux.HandleFunc("POST /api/cabinet/auth/telegram", s.handleCabinetTelegramAuth)
	mux.HandleFunc("POST /api/cabinet/auth/register", s.handleCabinetRegister)
	mux.HandleFunc("POST /api/cabinet/auth/login", s.handleCabinetLogin)
	mux.HandleFunc("GET /api/cabinet/account", s.handleCabinetAccount)
	mux.HandleFunc("POST /api/cabinet/email/verify/send", s.handleCabinetVerifySend)
	mux.HandleFunc("POST /api/cabinet/email/verify", s.handleCabinetVerify)
	mux.HandleFunc("POST /api/cabinet/password/change", s.handleCabinetPasswordChange)
	mux.HandleFunc("POST /api/cabinet/password/forgot", s.handleCabinetForgot)
	mux.HandleFunc("POST /api/cabinet/password/reset", s.handleCabinetReset)
	mux.HandleFunc("POST /api/cabinet/tg/bind", s.handleCabinetBind)
	mux.HandleFunc("POST /api/cabinet/p2p/screenshot", s.handleCabinetP2PScreenshot)
	mux.HandleFunc("POST /api/miniapp/p2p/cancel", s.handleMiniP2PCancel)
	mux.HandleFunc("GET /", s.handleCabinetStatic)
	return mux
}

func applyTimeouts(srv *http.Server) {
	srv.ReadHeaderTimeout = 5 * time.Second
	// Чек об оплате принимается размером до 12 МБ, а на мобильном интернете
	// это заметно дольше десяти секунд: с прежним значением загрузка чека
	// обрывалась на чтении тела.
	srv.ReadTimeout = 60 * time.Second
	// Внешняя граница, а не внутренняя: денежные обработчики живут до 25
	// секунд, и прежние 15 срабатывали посреди создания счёта — счёт у
	// провайдера уже создан, а ответ покупателю не уходит, и он жмёт
	// «оплатить» второй раз.
	srv.WriteTimeout = 35 * time.Second
	srv.IdleTimeout = 60 * time.Second
}

// shutdownGrace — сколько ждём завершения текущих запросов при остановке.
// Обработка вебхука платёжки занимает до 15 секунд, прежние 5 рвали её на
// середине; больше брать нельзя — docker убивает контейнер через 10 секунд
// после SIGTERM, и остаток нужен фоновым задачам бота.
const shutdownGrace = 3 * time.Second

// newServer — общая часть обоих конструкторов: лимитеры и признак «разрешено
// без HTTPS» (переменная окружения для установок, чей прокси не выставляет
// X-Forwarded-Proto).
func newServer(log *slog.Logger, h Handlers) *Server {
	s := &Server{
		log:              log,
		handlers:         h,
		authLimiter:      newRateLimiter(authLimitHits, authLimitWindow),
		moneyLimiter:     newRateLimiter(moneyLimitHits, moneyLimitWindow),
		readLimiter:      newRateLimiter(readLimitHits, readLimitWindow),
		adminReadLimiter: newRateLimiter(adminReadLimitHits, readLimitWindow),
		adminLoginFails:  newRateLimiter(adminLoginFailHits, adminLoginFailWindow),
		allowPlainHTTP:   os.Getenv("ALLOW_PLAIN_HTTP") == "1",
		tgKeys:           newTGJWKS(),
		tgUsed:           &tgReplay{},
	}
	s.tgKeys.onErr = func(err error) {
		if s.log != nil {
			s.log.Warn("вход через Telegram: ключи с oauth.telegram.org не загрузились", "err", err)
		}
	}
	return s
}

func New(addr string, h Handlers, log *slog.Logger) *Server {
	if addr == "" {
		addr = ":8080"
	}
	s := newServer(log, h)
	s.srv = &http.Server{Addr: addr, Handler: s.wrap(s.mux())}
	applyTimeouts(s.srv)
	return s
}

func NewAutocert(domain, cacheDir string, h Handlers, log *slog.Logger) *Server {
	s := newServer(log, h)
	s.domain, s.cacheDir = domain, cacheDir
	s.srv = &http.Server{Addr: ":443", Handler: s.wrap(s.mux())}
	applyTimeouts(s.srv)
	return s
}

func (s *Server) Run(ctx context.Context) error {
	s.loadAdminSessions()
	if s.domain != "" {
		return s.runTLS(ctx)
	}
	return s.runPlain(ctx)
}

func (s *Server) runPlain(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("HTTP webhook server starting", "addr", s.srv.Addr)
		if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case <-ctx.Done():
		// Сеансы — до дренажа: docker ждёт остановки недолго.
		s.saveAdminSessions()
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		// Ошибку дренажа больше не выбрасываем не глядя: «не успели» значит
		// «бросили запрос на середине», и это ровно то событие, ради которого
		// пишут логи. Кодом выхода она не становится — это не отказ сервера.
		if err := s.srv.Shutdown(shutCtx); err != nil {
			s.log.Warn("веб-сервер: не все запросы успели завершиться", "err", err)
		}
		return nil
	case err := <-errCh:
		return err
	}
}

func (s *Server) runTLS(ctx context.Context) error {
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(s.domain),
		Cache:      autocert.DirCache(s.cacheDir),
	}
	s.srv.TLSConfig = m.TLSConfig()

	challenge := &http.Server{Addr: ":80", Handler: m.HTTPHandler(nil)}
	applyTimeouts(challenge)

	errCh := make(chan error, 1)
	go func() {
		// Отказ челлендж-сервера раньше не был виден вообще никогда: :80
		// занят — сертификат не выпускается, а рукопожатие падает уже у
		// клиента, без единой строки в логе.
		if err := challenge.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("ACME-челлендж на :80 не запущен — сертификат не выпустится", "err", err)
		}
	}()
	go func() {
		s.log.Info("HTTPS webhook server starting", "domain", s.domain)
		if err := s.srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case <-ctx.Done():
		// Сеансы — до дренажа: docker ждёт остановки недолго.
		s.saveAdminSessions()
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		if err := s.srv.Shutdown(shutCtx); err != nil {
			s.log.Warn("веб-сервер: не все запросы успели завершиться", "err", err)
		}
		_ = challenge.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		return err
	}
}
