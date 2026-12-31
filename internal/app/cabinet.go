package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"remnabot/internal/mailer"
	"remnabot/internal/model"
)

// This file backs the web cabinet (a browser site, not inside Telegram). It
// reuses the whole Mini App API; only sign-in differs. Telegram sign-in maps to
// the real Telegram id; email+password accounts get a synthetic NEGATIVE id so
// they slot into the bot's telegram-id-keyed system without colliding with real
// (positive) Telegram ids. The trial in the cabinet is offered only to Telegram
// sign-ins; email accounts never get it.

func (a *App) cabinetCfg() model.CabinetConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.CabinetConfig{}
	}
	return a.botCfg.Cabinet
}

// CabinetEnabled reports the web-cabinet feature flag (read live).
func (a *App) CabinetEnabled() bool { return a.cabinetCfg().Enabled }

// CabinetPath is the URL path the cabinet is served at (e.g. "/cabinet/").
func (a *App) CabinetPath() string {
	p := a.cabinetCfg().Path
	if p == "" {
		return "/cabinet/"
	}
	return p
}

// CabinetTitle/CabinetDescription/CabinetFavicon/CabinetAntiFP expose the
// cabinet's branding + privacy settings to the HTML server.
func (a *App) CabinetTitle() string       { return a.cabinetCfg().Title }
func (a *App) CabinetDescription() string { return a.cabinetCfg().Desc }
func (a *App) CabinetFavicon() string     { return a.cabinetCfg().Favicon }
func (a *App) CabinetAntiFP() bool        { return a.cabinetCfg().AntiFP }

// CabinetTGLoginNew — каким способом кабинет предлагает вход через Telegram.
func (a *App) CabinetTGLoginNew() bool { return a.cabinetCfg().TGLoginNew }

// CabinetBotUsername returns the bot @username (for the Telegram Login Widget).
func (a *App) CabinetBotUsername() string { return a.botUsername(context.Background()) }

// CabinetEnsureUser makes sure a Telegram-signed cabinet user exists locally.
// MiniBlocked reports whether the user is blocked (gates mini-app + cabinet).
func (a *App) MiniBlocked(ctx context.Context, tgID int64) bool {
	if a.store == nil {
		return false
	}
	u, _ := a.store.GetUser(ctx, tgID)
	return u != nil && u.Blocked || a.blocklisted(ctx, tgID)
}

func (a *App) CabinetEnsureUser(ctx context.Context, tgID int64) {
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, tgID)
	}
}

var (
	cabNotifyMu sync.Mutex
	cabNotified = map[int64]bool{}
)

// cabinetNeedsApproval reports whether this sign-in type needs admin approval.
func (a *App) cabinetNeedsApproval(isEmail bool) bool {
	switch a.cabinetCfg().Approval {
	case model.CabinetApprovalAll:
		return true
	case model.CabinetApprovalTG:
		return !isEmail
	case model.CabinetApprovalEmail:
		return isEmail
	}
	return false
}

// errCabinetDenied is returned on sign-in when the admin explicitly rejected
// the account's access request (persisted in users.web_denied). Unlike the
// pending state, a denied account does NOT re-notify the admin.
var errCabinetDenied = errors.New("доступ отклонён администратором")

// errCabinetAccess возвращается, когда бот закрыт (вайтлист / по приглашениям),
// а у этого аккаунта доступа нет.
var errCabinetAccess = errors.New("доступ к боту ограничен — обратитесь к администратору")

// errCabinetBlocked — человек из списка блокировок.
var errCabinetBlocked = errors.New("доступ заблокирован")

// CabinetGate enforces the "approve new web users" policy. It returns an error
// (and notifies the admin once) when the account still needs approval, or a
// permanent "denied" error when the admin already rejected the request.
func (a *App) CabinetGate(ctx context.Context, tgID int64, isEmail bool) error {
	if !isEmail && a.MiniAccessDenied(ctx, tgID) {
		// Telegram-аккаунт: закрытый бот не пускает через веб тех, кого он не
		// пускает в чат.
		return errCabinetAccess
	}
	// Из списка блокировок: заявка на одобрение админу не нужна.
	if a.blocklisted(ctx, tgID) {
		return errCabinetBlocked
	}
	return a.CabinetApproval(ctx, tgID, isEmail)
}

// CabinetApproval — только модерация кабинета, без проверки режима доступа
// бота. Для вызывающих, которые MiniAccessDenied уже спросили сами (страж
// запросов кабинета): иначе одна проверка шла бы дважды на каждый запрос.
func (a *App) CabinetApproval(ctx context.Context, tgID int64, isEmail bool) error {
	err := a.cabinetAdmission(ctx, tgID, isEmail)
	if !errors.Is(err, errCabinetPending) {
		return err
	}
	cabNotifyMu.Lock()
	first := !cabNotified[tgID]
	cabNotified[tgID] = true
	cabNotifyMu.Unlock()
	if first {
		// Заявка не записалась — отметку снимаем: следующий вход должен
		// поставить её в очередь, а не молча пропасть.
		if err := a.recordAccessRequest(ctx, model.AdminAccessRequestCabinet, tgID); err != nil {
			cabNotifyMu.Lock()
			delete(cabNotified, tgID)
			cabNotifyMu.Unlock()
		}
		a.notifyAdminWebRequest(ctx, tgID, isEmail)
	}
	return err
}

// errCabinetPending — вход ждёт одобрения администратора.
var errCabinetPending = errors.New("аккаунт ожидает одобрения администратором")

// cabinetAdmission — решение модерации кабинета без побочных действий: nil —
// пускает, errCabinetDenied — отказ, errCabinetPending — ждёт одобрения.
func (a *App) cabinetAdmission(ctx context.Context, tgID int64, isEmail bool) error {
	needApproval := a.cabinetNeedsApproval(isEmail)
	// E-mail-аккаунт не описывается вайтлистом Telegram-ID, поэтому в
	// закрытом боте (приглашения/вайтлист) для него обязательна модерация
	// кабинета: ранее одобренные (WebApproved) проходят как раньше,
	// остальные попадают в обычную очередь на одобрение к админу.
	if isEmail && a.accessMode() != model.AccessPublic {
		needApproval = true
	}
	if !needApproval {
		return nil
	}
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, tgID); u != nil {
			// Отказ проверяется ПЕРВЫМ: если пара флагов уже разъехалась в
			// живой базе, безопаснее не пустить, чем пустить.
			if u.WebDenied {
				return errCabinetDenied
			}
			if u.WebApproved {
				return nil
			}
		}
	}
	return errCabinetPending
}

var errCabinetOff = errors.New("веб-кабинет выключен")

// errCabinetAuth is the single, uniform error returned for every email
// sign-in/registration failure so the endpoints never reveal whether an
// account exists (anti-enumeration / anti-«пробив»).
var errCabinetAuth = errors.New("неверный email или пароль")

// dummyBcryptHash is a valid bcrypt hash (cost 10 = bcrypt.DefaultCost). When a
// login/register targets a non-existent email we still run a bcrypt comparison
// against it, so the response time does not leak whether the email is known.
const dummyBcryptHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

// CabinetEmailRegister creates an email+password account and returns its
// synthetic identity. На адрес уходит письмо с подтверждением: до него
// аккаунту закрыты платные действия (см. CabinetMoneyBlocked).
func (a *App) CabinetEmailRegister(ctx context.Context, email, password, start string) (int64, error) {
	if !a.CabinetEnabled() {
		return 0, errCabinetOff
	}
	email = model.NormalizeEmail(email)
	// Проверка строже прежней «есть собака и пять символов»: адрес, на который
	// нельзя отправить письмо, регистрировать незачем — человек застрянет на
	// «подтвердите почту» навсегда.
	if !mailer.ValidAddress(email) {
		return 0, errors.New("неверный email")
	}
	if a.store == nil {
		return 0, errCabinetOff
	}
	if u, _ := a.store.GetWebUserByEmail(ctx, email); u != nil {
		// Email already exists: instead of revealing that, treat the attempt as
		// a login — a correct password signs them in, a wrong one returns the
		// same generic error a normal login would.
		if bcrypt.CompareHashAndPassword([]byte(u.PassHash), []byte(password)) != nil {
			return 0, errCabinetAuth
		}
		if err := a.CabinetGate(ctx, u.TgID, true); err != nil {
			return 0, err
		}
		return u.TgID, nil
	}
	// Длина проверяется ПОСЛЕ ветки «такой адрес уже есть»: там это вход, а не
	// заведение аккаунта, и упереться в требование к паролю на входе тот, у
	// кого пароль уже есть, не должен.
	if !longEnoughPassword(password) {
		return 0, errShortPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	tgID := -time.Now().UnixNano() // synthetic negative identity
	if err := a.store.CreateWebUser(ctx, &model.WebUser{TgID: tgID, Email: email, PassHash: string(hash)}); err != nil {
		return 0, errCabinetAuth
	}
	// Пришёл по ссылке на кабинет — к пригласившему, как /start в чате. До
	// заведения строки пользователя: привязка действует только для новичка.
	// Адрес заводится бесплатно: бонусы такому приглашённому — только после
	// его оплаты (grantReferralBonus).
	a.bindReferrer(ctx, tgID, start, true)
	_ = a.store.UpsertUser(ctx, tgID)
	// Письмо уходит в фоне и на своём контексте: разговор с почтовым сервером
	// занимает секунды, а ждать их регистрация не должна — тем более что
	// упавшая отправка не повод не заводить аккаунт. Не дошло — в кабинете есть
	// «отправить ещё раз», и вот она отвечает уже честной ошибкой.
	if a.MailReady() {
		bg := a.bgContext()
		a.mailWG.Add(1)
		go func() {
			defer a.mailWG.Done()
			if err := a.sendVerifyMail(bg, tgID, email); err != nil {
				a.log.Warn("кабинет: письмо с подтверждением не отправлено", "err", err)
			}
		}()
	}
	if err := a.CabinetGate(ctx, tgID, true); err != nil {
		return 0, err
	}
	return tgID, nil
}

// CabinetEmailLogin verifies email+password and returns the account identity.
func (a *App) CabinetEmailLogin(ctx context.Context, email, password string) (int64, error) {
	if !a.CabinetEnabled() {
		return 0, errCabinetOff
	}
	if a.store == nil {
		return 0, errCabinetOff
	}
	u, _ := a.store.GetWebUserByEmail(ctx, model.NormalizeEmail(email))
	if u == nil {
		// Spend the same work as a real comparison so timing does not reveal
		// that the email is unknown.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyBcryptHash), []byte(password))
		return 0, errCabinetAuth
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PassHash), []byte(password)) != nil {
		return 0, errCabinetAuth
	}
	if err := a.CabinetGate(ctx, u.TgID, true); err != nil {
		return 0, err
	}
	return u.TgID, nil
}

// CabinetP2PScreenshot accepts a payment screenshot uploaded from the web
// cabinet, marks the request submitted and forwards the image to the admin for
// the usual manual approval.
func (a *App) CabinetP2PScreenshot(ctx context.Context, tgID, reqID int64, filename string, data []byte) error {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	if a.store == nil {
		return errors.New("хранилище недоступно")
	}
	req, err := a.store.GetP2PRequest(ctx, reqID)
	if err != nil || req == nil || req.TelegramID != tgID {
		return errors.New("заявка не найдена")
	}
	if req.Status != model.P2PAwaiting && req.Status != model.P2PSubmitted {
		return errors.New("заявка уже обработана")
	}
	// Повтор после оборванного ответа не должен слать админу второй чек:
	// заливка с телефона легко упирается в таймаут уже ПОСЛЕ того, как чек
	// ушёл, и человек честно жмёт «отправить» ещё раз.
	if req.Status == model.P2PSubmitted && req.Screenshot != "" {
		a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), tgID, "screenshot_repeat", "повтор загрузки чека — админу не пересылаем")
		return nil
	}
	if len(data) == 0 {
		return errors.New("пустой файл")
	}
	kind := receiptKind(filename, data)
	if kind == receiptOther {
		return errors.New("нужен скриншот (JPG, PNG) или PDF-чек")
	}
	// Saving the encrypted copy is best-effort: forwarding to the administrator
	// remains available even when the local receipt store is unavailable.
	savedReceipt := false
	if err := a.saveP2PReceipt(req.ID, data); err != nil {
		if a.log != nil {
			a.log.Warn("чек не сохранён для админ-кабинета", "request_id", req.ID, "err", err)
		}
	} else {
		savedReceipt = true
	}
	req.Screenshot = "web"
	req.Status = model.P2PSubmitted
	if err := a.store.UpdateP2PRequest(ctx, req); err != nil {
		if savedReceipt {
			a.removeP2PReceipt(req.ID)
		}
		return err
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), tgID, "screenshot_submitted", "из мини-аппа или кабинета, ожидает проверки")
	lang := a.lang(a.cfg.AdminID)
	caption := a.p2pCardText(ctx, req, lang)
	rows := p2pCardRows(lang, req)
	// PDF картинкой не отправишь — уводим админу файлом.
	if kind == receiptPDF {
		a.sendAdminDocUpload(ctx, filename, data, caption, rows)
	} else {
		a.sendAdminPhotoUpload(ctx, filename, data, caption, rows)
	}
	return nil
}

type receiptType int

const (
	receiptOther receiptType = iota
	receiptImage
	receiptPDF
)

// receiptKind определяет, чем прислан чек: картинкой или PDF. Смотрим и на
// содержимое, и на расширение — браузеры и мобильные клиенты присылают
// осмысленное имя не всегда.
func receiptKind(filename string, data []byte) receiptType {
	name := strings.ToLower(filename)
	if bytes.HasPrefix(data, []byte("%PDF-")) || strings.HasSuffix(name, ".pdf") {
		return receiptPDF
	}
	if strings.HasPrefix(http.DetectContentType(data), "image/") || hasImageExt(name) {
		return receiptImage
	}
	return receiptOther
}
