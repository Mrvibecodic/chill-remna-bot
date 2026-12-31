package app

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

type step int

const (
	stepNone step = iota
	stepLang
	stepDB
	stepPGDSN
	stepLocation
	stepInstall
	stepURL
	stepToken
	stepCookie
	stepAPIKeyAsk
	stepAPIKey
)

type wizard struct {
	step     step
	cfg      model.BotConfig
	reconfig bool

	// pendingDB — выбор хранилища, ещё НЕ применённый. При переустановке
	// нажатие на пункт раньше немедленно закрывало боевую базу и подставляло
	// новую: «передумал и нажал Назад» оставляло бота работать с пустым
	// хранилищем, а выбор переживал перезапуск. Теперь выбор копится и
	// применяется на финише, когда панель уже проверена.
	pendingDBKind string
	pendingDSN    string

	// note — пояснение к СЛЕДУЮЩЕМУ экрану мастера. Отдельным сообщением его
	// слать нельзя: каждый шаг мастера удаляет предыдущий экран, и пояснение
	// исчезло бы через мгновение после отправки.
	note string
}

func (a *App) startWizard(ctx context.Context, chatID int64) {
	a.mu.Lock()
	a.wiz[chatID] = &wizard{step: stepLang}
	a.mu.Unlock()

	a.sendKB(ctx, chatID, i18n.T(i18n.Fallback, "setup.welcome"), [][]models.InlineKeyboardButton{
		{btn("🇷🇺 Русский", "lang:ru"), btn("🇬🇧 English", "lang:en")},
	})
}

// Callback domain prefixes — the routing keys dispatched in handleCallback.
// Single source of truth so the switch below stays in sync.
const (
	cbLang      = "lang"
	cbReconf    = "rcfg"
	cbDB        = "db"
	cbLoc       = "loc"
	cbInst      = "inst"
	cbAPIProt   = "apiprot"
	cbMenu      = "menu"
	cbUpd       = "upd"
	cbBuy       = "buy"
	cbMethod    = "method"
	cbTop       = "top"
	cbWallet    = "wal"
	cbP2P       = "p2p"
	cbAdm       = "adm"
	cbStar      = "star"
	cbPayAccess = "pacc"
	cbYK        = "yk"
	cbYKCheck   = "ykc"
	cbCBCheck   = "cbc"
	cbCB        = "cb"
	cbRef       = "ref"
	cbBroadcast = "bc"
	cbPromo     = "pr"
	cbMoyNalog  = "mn"
	cbPlatega   = "pl"
	cbHeleket   = "hl"
	cbHLCheck   = "hlc"
	cbPLCheck   = "plc"
	cbYooMoney  = "ym"
	cbYMCheck   = "ymc"
	cbTribute   = "trb"
	cbWebhooks  = "wh"
	cbNotify    = "ntf"
	cbPricing   = "prc"
	cbPayments  = "pay"
	cbEmoji     = "emo"
	cbWelcome   = "wel"
	cbUsers     = "usr"
	cbSection   = "sec"
	cbSubdomain = "subd"
	cbPanelAuth = "pauth"
	cbAPILog    = "alog"
	cbContacts  = "ctc"
	cbTrial     = "trial"
	cbGrace     = "grace"
	cbGeo       = "geo"
	cbGeoAdmin  = "gadm"
	cbSquads    = "sqd"
	cbTerms     = "terms"
	cbLegal     = "leg"
	cbInput     = "inp"
	cbClose     = "x"
	cbAddSub    = "addsub"
	cbDevices   = "dev"
	cbDevAdmin  = "devadm"
	cbRSImport  = "rsimp"
	cbBackup    = "bk"
	cbAutoPay   = "ap"
	cbAccess    = "acc"
	cbTorrent   = "torj"
	cbPlans     = "pln"
	cbPlanSquad = "plq"
	cbPlanBuy   = "plb"
	cbPlanView  = "plo"
	cbPlanBack  = "plbk"
)

func (a *App) handleCallback(ctx context.Context, cq *models.CallbackQuery) {
	// «Убрать» отвечает на нажатие сам: удалить старое сообщение Telegram
	// может не дать, и это нужно показать всплывающей надписью.
	removing := cq.Data == cbClose+":close"
	if !removing {
		a.msg.AnswerCallback(ctx, cq.ID)
	}
	chatID := cq.From.ID
	a.setEditTarget(chatID, cqMsgID(cq))
	if m := cq.Message.Message; m != nil && m.HasProtectedContent {
		a.markEditProt(chatID)
	}
	isAdmin := chatID == a.cfg.AdminID
	a.rememberUser(ctx, chatID, cq.From.Username, cq.From.FirstName)
	if a.denyAccess(ctx, chatID, isAdmin) {
		if removing {
			a.msg.AnswerCallback(ctx, cq.ID)
		}
		return
	}
	// «Отмена» вопроса возвращает на экран, с которого спросили: режим у
	// него тот же, что у раздела этого экрана.
	if isAdmin && (adminClosedData(cq.Data) || cq.Data == "inp:cancel" && adminClosedData(a.getUI(chatID).inputBack)) {
		ctx = withAdminClosed(ctx)
	}
	if isAdmin {
		if clientData(cq.Data) || cq.Data == "inp:cancel" && clientData(a.getUI(chatID).inputBack) {
			ctx = withClientFlow(ctx)
		} else {
			ctx = withAdminFlow(ctx)
		}
		ctx = a.previewFlow(ctx, chatID, cq.Data)
	}
	key, val, _ := strings.Cut(cq.Data, ":")
	if isAdmin && !(key == cbPayments && (strings.HasPrefix(val, "noticeok:") || strings.HasPrefix(val, "noticeback:"))) {
		ui := a.getUI(chatID)
		a.mu.Lock()
		ui.paymentNotice = nil
		a.mu.Unlock()
	}
	if isAdmin && !a.inPreview(chatID) {
		var status atomic.Int32
		ctx = context.WithValue(ctx, telegramAuditStatusKey{}, &status)
		defer func() { a.auditTelegramActionResult(ctx, cq.Data, int(status.Load())) }()
	}
	// Любая кнопка вне редактора текстов снимает ожидание нового текста:
	// иначе ответ на вопрос другого раздела ушёл бы в текст бота.
	if isAdmin && key != cbTexts && key != cbClose && a.getUI(chatID).txtKey != "" {
		a.clearTextInput(ctx, chatID)
	}
	// И ожидание файла списка блокировок: посторонний txt, присланный позже,
	// не должен никого заблокировать. Сам экран списка взводит его заново.
	if isAdmin && key != cbClose {
		a.getUI(chatID).awaitBlocklist = false
	}
	// Правка суммы заявки — тоже: брошенный ввод не должен через час
	// превратить случайное число в сумму пополнения.
	if isAdmin && key != "inp" {
		if ui := a.getUI(chatID); ui.p2pAmtReq != 0 {
			if ui.adminInput == "p2p_amt" {
				ui.adminInput = ""
			}
			ui.p2pAmtReq, ui.p2pAmtMsg = 0, 0
		}
	}

	switch key {
	case "botlang":
		// Смена языка уже настроенного бота — отдельный ключ: cbLang живёт
		// только при активном мастере установки.
		if isAdmin {
			a.setBotLang(ctx, chatID, val)
		}
	case cbLang, cbDB, cbLoc, cbInst, cbAPIProt:
		if !isAdmin {
			return
		}
		a.mu.Lock()
		w := a.wiz[chatID]
		a.mu.Unlock()
		if w == nil {
			return
		}
		a.wizardCallback(ctx, chatID, w, key, val)
	case cbReconf:
		if isAdmin {
			a.cancelReconfigure(ctx, chatID)
		}
	case cbMenu:
		a.onMenu(ctx, chatID, val, isAdmin, cq.From.FirstName, cq.From.Username)
	case cbUpd:
		a.onUpdateCheck(ctx, chatID, val, isAdmin)
	case cbBuy:
		a.onBuyPlan(ctx, chatID, val)
	case cbPlanBuy:
		a.onPlanBuy(ctx, chatID, val)
	case cbPlanView:
		a.onPlanView(ctx, chatID, val)
	case cbPlanBack:
		a.onPlanBack(ctx, chatID)
	case cbTraffic:
		a.onTraffic(ctx, chatID, val)
	case cbMethod:
		a.onMethod(ctx, chatID, val)
	case cbTop:
		a.onTopUp(ctx, chatID, val)
	case cbWallet:
		if isAdmin {
			a.onWalletAdmin(ctx, chatID, val)
		}
	case cbWebUI:
		if isAdmin {
			a.onWebUIAdmin(ctx, chatID, val)
		}
	case cbP2P:
		a.onP2PUser(ctx, chatID, val)
	case cbAdm:
		if isAdmin {
			a.onAdmin(ctx, chatID, val, cqMsgID(cq))
		}
	case cbStar:
		if isAdmin {
			a.onStars(ctx, chatID, val)
		}
	case cbPayAccess:
		if isAdmin {
			a.onPayAccess(ctx, chatID, val)
		}
	case cbYK:
		if isAdmin {
			a.onYKAdmin(ctx, chatID, val)
		}
	case cbYKCheck:
		a.onYKCheck(ctx, chatID, val)
	case cbAutoPay:
		a.onAutoPayUser(ctx, chatID, val)
	case cbAccess:
		if isAdmin {
			a.onAccess(ctx, chatID, val)
		}
	case cbCBCheck:
		a.onCBCheck(ctx, chatID, val)
	case cbCB:
		if isAdmin {
			a.onCBAdmin(ctx, chatID, val)
		}
	case cbRef:
		if isAdmin {
			a.onReferralAdmin(ctx, chatID, val)
		}
	case cbBroadcast:
		if isAdmin {
			a.onBroadcast(ctx, chatID, val)
		}
	case cbPromo:
		// Ввод кода из витрины и кошелька — путь покупателя и у админа,
		// который смотрит витрину.
		if isAdmin && !promoUserData(val) {
			a.onPromoAdmin(ctx, chatID, val)
		} else {
			a.onPromoUser(ctx, chatID, val)
		}
	case cbMoyNalog:
		if isAdmin {
			a.onMoyNalogAdmin(ctx, chatID, val)
		}
	case cbPlatega:
		if isAdmin {
			a.onPlategaAdmin(ctx, chatID, val)
		}
	case cbPLCheck:
		a.onPLCheck(ctx, chatID, val)
	case cbYooMoney:
		if isAdmin {
			a.onYooMoneyAdmin(ctx, chatID, val)
		}
	case cbYMCheck:
		a.onYMCheck(ctx, chatID, val)
	case cbHeleket:
		if isAdmin {
			a.onHeleketAdmin(ctx, chatID, val)
		}
	case cbHLCheck:
		a.onHLCheck(ctx, chatID, val)
	case cbTribute:
		if isAdmin {
			a.onTributeAdmin(ctx, chatID, val)
		}
	case cbWebhooks:
		if isAdmin {
			a.onWebhooksAdmin(ctx, chatID, val)
		}
	case cbTorrent:
		if isAdmin {
			a.onTorrentAdmin(ctx, chatID, val)
		}
	case cbNotify:
		if isAdmin {
			a.onNotifyAdmin(ctx, chatID, val)
		}
	case cbPricing:
		if isAdmin {
			a.onPricing(ctx, chatID, val)
		}
	case cbPlans:
		if isAdmin {
			a.onPlansAdmin(ctx, chatID, val)
		}
	case cbPlanSquad:
		if isAdmin {
			a.onPlanSquadToggle(ctx, chatID, val)
		}
	case cbPayments:
		if isAdmin {
			a.onPayments(ctx, chatID, val)
		}
	case cbEmoji:
		if isAdmin {
			a.onEmoji(ctx, chatID, val)
		}
	case cbWelcome:
		if isAdmin {
			a.onWelcome(ctx, chatID, val)
		}
	case cbTexts:
		if isAdmin {
			a.onTexts(ctx, chatID, val)
		}
	case cbUsers:
		if isAdmin {
			a.onUsers(ctx, chatID, val, cqMsgID(cq))
		}
	case cbSection:
		if isAdmin {
			a.onSectionBanner(ctx, chatID, val)
		}
	case cbSubdomain:
		if isAdmin {
			a.onSubdomain(ctx, chatID, val)
		}
	case cbAPILog:
		if isAdmin {
			a.onAPILog(ctx, chatID, val)
		}
	case cbContacts:
		if isAdmin {
			a.onContacts(ctx, chatID, val)
		}
	case cbMenuButtons:
		if isAdmin {
			a.onMenuButtons(ctx, chatID, val)
		}
	case cbTrial:

		if isAdmin {
			a.onTrialAdmin(ctx, chatID, val)
		}
	case cbGrace:
		if isAdmin {
			a.onGraceAdmin(ctx, chatID, val)
		}
	case cbSquads:
		if isAdmin {
			a.onSquads(ctx, chatID, val)
		}
	case cbAddSub:
		if isAdmin {
			a.onAddSubAdmin(ctx, chatID, val)
		}
	case cbDevices:
		a.onDevices(ctx, chatID, val)
	case cbGeo:
		a.onGeo(ctx, chatID, val)
	case cbGeoAdmin:
		if isAdmin {
			a.onGeoAdmin(ctx, chatID, val)
		}
	case cbDevAdmin:
		if isAdmin {
			a.onDevicesAdmin(ctx, chatID, val)
		}
	case cbRSImport:
		if isAdmin {
			a.onRSImport(ctx, chatID, val)
		}
	case cbBackup:
		if isAdmin {
			a.onBackup(ctx, chatID, val)
		}
	case cbPanelAuth:
		if isAdmin {
			a.onPanelAuth(ctx, chatID, val)
		}
	case cbTerms:

		a.onTerms(ctx, chatID, val, cq.From.FirstName, cq.From.Username)
	case cbLegal:
		if isAdmin {
			a.onLegalAdmin(ctx, chatID, val)
		}
	case cbInput:
		if val == "cancel" {
			a.cancelInput(ctx, chatID, isAdmin, cq.From.FirstName, cq.From.Username)
		}
	case cbClose:

		switch val {
		case "home":
			a.enterHome(ctx, chatID, isAdmin, cq.From.FirstName, cq.From.Username)
			a.dropScreen(chatID, []int{cqMsgID(cq)})
		case "close":
			if err := a.msg.DeleteErr(ctx, chatID, cqMsgID(cq)); err != nil {
				a.log.Info("сообщение не удалено", "err", err)
				a.msg.AnswerCallbackText(ctx, cq.ID, i18n.T(a.lang(chatID), "msg.remove_fail"))
				return
			}
			a.msg.AnswerCallback(ctx, cq.ID)
		}
	default:
		if key != "" {
			lang := a.lang(chatID)
			// Отдельным сообщением: правка на месте затёрла бы старое
			// уведомление, под которым нажали устаревшую кнопку.
			a.notify(ctx, chatID, i18n.T(lang, "menu.outdated"))
		}
	}
}

func cqMsgID(cq *models.CallbackQuery) int {
	if cq.Message.Message != nil {
		return cq.Message.Message.ID
	}
	return 0
}

func (a *App) wizardCallback(ctx context.Context, chatID int64, w *wizard, key, val string) {
	switch key {
	case "lang":
		w.cfg.Language = val
		a.gotoDB(ctx, chatID, w)
	case "db":
		a.onDBChosen(ctx, chatID, w, val)
	case "loc":
		a.onLocationChosen(ctx, chatID, w, val)
	case "inst":
		w.cfg.Panel.InstallType = val
		a.gotoURL(ctx, chatID, w)
	case "apiprot":
		if val == "yes" {
			w.step = stepAPIKey
			a.sendKB(ctx, chatID, i18n.T(w.cfg.Language, "step.apikey.ask"), a.wizCancelRows(w))
		} else {
			a.verify(ctx, chatID, w)
		}
	}
}

func (a *App) handleWizardText(ctx context.Context, chatID int64, text string) {
	a.mu.Lock()
	w := a.wiz[chatID]
	a.mu.Unlock()
	if w == nil {
		return
	}
	switch w.step {
	case stepPGDSN:
		if err := a.useStore(ctx, w, model.DBPostgres, text); err != nil {
			a.send(ctx, chatID, a.clientErr(ctx, chatID, "выбор хранилища", err))
			return
		}
		a.gotoLocation(ctx, chatID, w)
	case stepURL:
		w.cfg.Panel.BaseURL = text
		a.gotoToken(ctx, chatID, w)
	case stepToken:
		w.cfg.Panel.APIToken = text
		a.afterToken(ctx, chatID, w)
	case stepCookie:
		w.cfg.Panel.Cookie = text
		a.verify(ctx, chatID, w)
	case stepAPIKey:
		w.cfg.Panel.APIKey = text
		a.verify(ctx, chatID, w)
	default:
		// Шаги с кнопками (выбор языка, базы, размещения) текста не ждут.
		// Раньше сообщение просто удалялось и человек не получал НИЧЕГО: ни
		// ошибки, ни подсказки — при этом весь остальной ввод в админке
		// продолжал молча уходить сюда же.
		a.sendKB(ctx, chatID, i18n.T(w.cfg.Language, "wiz.buttons_only"), a.wizCancelRows(w))
	}
}

// wizardFields — что именно спрашивает мастер. Всё остальное в конфиге ему не
// принадлежит, и переносить это снимком нельзя.
func (a *App) configWithWizard(w *wizard) *model.BotConfig {
	a.mu.Lock()
	var base model.BotConfig
	if a.botCfg != nil {
		if c, err := a.botCfg.Clone(); err == nil && c != nil {
			base = *c
		} else {
			// Копия не сделалась — берём то, что мастер собрал сам. Хуже, чем
			// наложение, но лучше, чем отказ на финише установки.
			base = w.cfg
			a.log.Warn("копия конфига не сделана, мастер пишет свой снимок", "err", err)
		}
	}
	a.mu.Unlock()
	base.Language = w.cfg.Language
	base.DBKind = w.cfg.DBKind
	base.Panel = w.cfg.Panel
	base.Installed = w.cfg.Installed
	return &base
}

// wizCancelRows — кнопка «отменить настройку», если мастер запущен на уже
// работающем боте. При первичной установке отменять нечего: бот не настроен.
func (a *App) wizCancelRows(w *wizard) [][]models.InlineKeyboardButton {
	if !w.reconfig {
		return nil
	}
	return [][]models.InlineKeyboardButton{{btn(i18n.T(w.cfg.Language, "rcfg.btn_cancel"), "rcfg:cancel")}}
}

func (a *App) gotoDB(ctx context.Context, chatID int64, w *wizard) {
	w.step = stepDB
	lang := w.cfg.Language
	rows := [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "step.db.choose_sqlite"), "db:sqlite"),
		btn(i18n.T(lang, "step.db.choose_postgres"), "db:postgres"),
	}}
	if w.reconfig {
		// Reconfigure is opened from the System menu, so render this screen on
		// the same System banner (edits in place) with a Back button that
		// returns there instead of leaving a stray bannerless message.
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "rcfg:cancel")})
		caption := i18n.T(lang, "step.db.title") + "\n\n" + i18n.T(lang, "step.db.body")
		a.sendSysKB(ctx, chatID, caption, rows)
		return
	}
	a.send(ctx, chatID, i18n.T(lang, "step.db.title"))
	a.sendKB(ctx, chatID, i18n.T(lang, "step.db.body"), rows)
}

func (a *App) onDBChosen(ctx context.Context, chatID int64, w *wizard, kind string) {
	w.cfg.DBKind = kind
	if kind == model.DBSQLite {
		if err := a.useStore(ctx, w, model.DBSQLite, a.dsnForEnv(model.DBSQLite)); err != nil {
			a.send(ctx, chatID, a.clientErr(ctx, chatID, "выбор хранилища", err))
			return
		}
		a.gotoLocation(ctx, chatID, w)
		return
	}

	lang := w.cfg.Language
	if a.ctl != nil && a.ctl.Available() {
		a.send(ctx, chatID, i18n.T(lang, "step.db.pg_starting"))
		dsn, err := a.ctl.EnablePostgres(ctx)
		if err == nil {
			err = a.useStore(ctx, w, model.DBPostgres, dsn)
		}
		if err != nil {
			a.send(ctx, chatID, i18n.T(lang, "step.db.pg_failed", err.Error()))
			w.cfg.DBKind = model.DBSQLite
			if a.store == nil {
				if e := a.openStore(model.DBSQLite, a.dsnForEnv(model.DBSQLite)); e != nil {
					a.send(ctx, chatID, "❌ "+e.Error())
					return
				}
			}
			a.gotoLocation(ctx, chatID, w)
			return
		}
		a.send(ctx, chatID, i18n.T(lang, "step.db.pg_ok"))
		a.gotoLocation(ctx, chatID, w)
		return
	}

	if a.cfg.DatabaseURL != "" {
		if err := a.useStore(ctx, w, model.DBPostgres, a.cfg.DatabaseURL); err != nil {
			a.send(ctx, chatID, a.clientErr(ctx, chatID, "выбор хранилища", err))
			return
		}
		a.gotoLocation(ctx, chatID, w)
		return
	}
	w.step = stepPGDSN
	a.send(ctx, chatID, i18n.T(lang, "step.pgdsn.ask"))
}

// useStore выбирает хранилище. При первичной установке применяет сразу —
// дальше мастеру некуда писать. При переустановке только проверяет, что база
// открывается и мигрируется, и запоминает выбор до финиша.
func (a *App) useStore(ctx context.Context, w *wizard, kind, dsn string) error {
	a.mu.Lock()
	live := a.store != nil
	a.mu.Unlock()
	if !w.reconfig || !live {
		return a.openStore(kind, dsn)
	}
	st, err := a.openOne(kind, dsn)
	if err != nil {
		return err
	}
	if err := st.Migrate(ctx); err != nil {
		_ = st.Close()
		return err
	}
	_ = st.Close()
	w.pendingDBKind, w.pendingDSN = kind, dsn
	return nil
}

// applyPendingDB применяет отложенный выбор хранилища. Через switchStore, а не
// openStore: смена базы обязана переносить данные — иначе переустановка
// «Postgres → SQLite» подсовывала боту пустую базу, и люди, платежи и тарифы
// для него исчезали.
func (a *App) applyPendingDB(ctx context.Context, w *wizard) error {
	if w.pendingDBKind == "" {
		return nil
	}
	cur := a.storeRef()
	if cur != nil && cur.Kind() == w.pendingDBKind && a.storeDSN() == w.pendingDSN {
		return nil
	}
	return a.switchStore(ctx, w.pendingDBKind, w.pendingDSN)
}

// storeDSN — с каким DSN бот работает сейчас (из bootstrap-файла).
func (a *App) storeDSN() string {
	bs, err := storage.LoadBootstrap(a.cfg.DataDir)
	if err != nil || bs == nil {
		return ""
	}
	return bs.DSN
}

func (a *App) gotoLocation(ctx context.Context, chatID int64, w *wizard) {
	w.step = stepLocation
	lang := w.cfg.Language
	// Кнопка отмены — на КАЖДОМ экране переустановки. Раньше она была только
	// на первом: уйдя дальше, погасить мастер было нечем, и он до перезапуска
	// съедал весь ввод в админке.
	rows := [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "step.location.choose_local"), "loc:local"),
		btn(i18n.T(lang, "step.location.choose_remote"), "loc:remote"),
	}}
	a.sendKB(ctx, chatID, i18n.T(lang, "step.location.title"), append(rows, a.wizCancelRows(w)...))
}

func (a *App) onLocationChosen(ctx context.Context, chatID int64, w *wizard, val string) {
	w.cfg.Panel.Mode = val
	if val == model.ModeLocal {
		w.cfg.Panel.BaseURL = remnawave.LocalBaseURL
		if a.ctl != nil && a.ctl.Available() {
			if err := a.ctl.ConnectPanelNetwork(ctx); err != nil {
				a.log.Warn("подключение к сети панели", "err", err)
			}
		}
		a.gotoToken(ctx, chatID, w)
		return
	}
	w.step = stepInstall
	lang := w.cfg.Language
	rows := [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "step.install.choose_docs"), "inst:docs"),
		btn(i18n.T(lang, "step.install.choose_egames"), "inst:egames"),
	}}
	a.sendKB(ctx, chatID, i18n.T(lang, "step.install.title"), append(rows, a.wizCancelRows(w)...))
}

func (a *App) gotoURL(ctx context.Context, chatID int64, w *wizard) {
	w.step = stepURL
	a.sendKB(ctx, chatID, i18n.T(w.cfg.Language, "step.url.ask"), a.wizCancelRows(w))
}

func (a *App) gotoToken(ctx context.Context, chatID int64, w *wizard) {
	w.step = stepToken
	a.sendKB(ctx, chatID, i18n.T(w.cfg.Language, "step.token.ask"), a.wizCancelRows(w))
}

// withNote приклеивает отложенное пояснение к тексту экрана и гасит его, чтобы
// оно не повторялось на следующих шагах.
func (w *wizard) withNote(text string) string {
	if w.note == "" {
		return text
	}
	out := w.note + "\n\n" + text
	w.note = ""
	return out
}

func (a *App) afterToken(ctx context.Context, chatID int64, w *wizard) {
	lang := w.cfg.Language
	// Ключ Caddy задан переменной — говорим об этом на любом пути мастера, в том
	// числе там, где вопроса про ключ нет вовсе (eGames, локальная панель):
	// иначе человек не узнает, подхватил бот переменную или нет. Текст едет
	// вместе со следующим экраном, а не отдельным сообщением.
	if a.caddyKeyFromEnv() {
		w.note = i18n.T(lang, "step.apikey.from_env")
	}
	if w.cfg.Panel.Mode == model.ModeRemote {
		switch w.cfg.Panel.InstallType {
		case model.InstallEGames:
			w.step = stepCookie
			a.sendKB(ctx, chatID, w.withNote(i18n.T(lang, "step.cookie.ask")), a.wizCancelRows(w))
			return
		case model.InstallDocs:
			// Ключ уже пришёл из окружения — спрашивать нечего.
			if a.caddyKeyFromEnv() {
				a.verify(ctx, chatID, w)
				return
			}
			w.step = stepAPIKeyAsk
			a.sendKB(ctx, chatID, i18n.T(lang, "step.apikey.ask_protected"), append([][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "step.apikey.yes"), "apiprot:yes"),
					btn(i18n.T(lang, "step.apikey.no"), "apiprot:no")},
			}, a.wizCancelRows(w)...))
			return
		}
	}
	a.verify(ctx, chatID, w)
}

func (a *App) verify(ctx context.Context, chatID int64, w *wizard) {
	status := telegramAuditFailed
	if w.reconfig {
		defer func() { a.recordBackgroundAdminAudit(ctx, chatID, "telegram", "reconfigure:result", status) }()
	}
	lang := w.cfg.Language
	a.send(ctx, chatID, w.withNote(i18n.T(lang, "step.verify.checking")))

	// Пока ключ Caddy приходит из окружения, в БД ему делать нечего: переменная
	// его всё равно перекрывает, а сохранённый — воскреснет в тот день, когда
	// переменную уберут, и молча завернёт все запросы. Чистим на всех путях
	// мастера, включая переустановку с уже введённым когда-то ключом.
	if a.caddyKeyFromEnv() {
		w.cfg.Panel.APIKey = ""
	}

	client := a.newPanel(w.cfg.Panel)
	if err := client.Health(ctx); err != nil {
		a.send(ctx, chatID, i18n.T(lang, "step.verify.fail", err.Error()))
		return
	}
	count, err := client.SystemStats(ctx)
	if err != nil {
		a.send(ctx, chatID, i18n.T(lang, "step.verify.fail", err.Error()))
		return
	}

	// Хранилище подменяем только теперь: панель проверена, мастер дошёл до
	// конца. Отказ здесь оставляет бота на прежней базе.
	before := a.storeRef()
	if err := a.applyPendingDB(ctx, w); err != nil {
		if errors.Is(err, errDatabaseTargetCopied) {
			status = telegramAuditPartial
		}
		a.send(ctx, chatID, i18n.T(lang, "step.verify.fail", err.Error()))
		return
	}
	current := a.storeRef()
	if current != before {
		status = telegramAuditPartial
	}

	w.cfg.Installed = true
	if current == nil {
		a.send(ctx, chatID, i18n.T(lang, "step.verify.fail", "БД не инициализирована"))
		return
	}
	// Пишем не снимок, а СВЕЖИЙ конфиг с наложенными полями мастера. Раньше
	// сюда уезжала копия, снятая на старте: всё, что админ поправил, пока
	// мастер был открыт (цена, битый баннер, ключи платёжек), молча
	// откатывалось на финише.
	cfg := a.configWithWizard(w)
	cfg.NormalizePricing()
	cfg.NormalizeReminders()
	cfg.NormalizeGrace()
	cfg.NormalizeGeoCheck()
	// Обзор устройств включён по умолчанию, и свежая установка обязана
	// получить его сразу, а не после первого перезапуска.
	cfg.NormalizeDevices()
	if err := current.SaveConfig(ctx, cfg); err != nil {
		a.send(ctx, chatID, i18n.T(lang, "step.verify.fail", err.Error()))
		return
	}

	a.mu.Lock()
	saved := *cfg
	saved.NormalizeUpdateCheck()
	a.botCfg = &saved
	a.applyTexts(&saved)
	a.panel = client
	delete(a.wiz, chatID)
	a.mu.Unlock()

	status = telegramAuditOK
	if _, err := a.syncPlansConfig(ctx); err != nil {
		status = telegramAuditPartial
		a.log.Warn("тариф «Базовый» не синхронизирован", "err", err)
	}

	a.sendKB(ctx, chatID, i18n.T(lang, "step.verify.ok", count), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "step.verify.btn_admin"), "menu:home")},
	})
	a.log.Info("установка завершена", "db", current.Kind(), "mode", saved.Panel.Mode)
}
