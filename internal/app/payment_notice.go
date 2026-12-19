package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type paymentNoticeDraft struct {
	id      int64
	userID  int64
	kind    string
	all     bool
	page    int
	token   string
	expires time.Time
}

func paymentNoticeRows(lang string, payment *model.Payment, page int, all bool) [][]models.InlineKeyboardButton {
	scope := "u"
	if all {
		scope = "a"
	}
	suffix := ":" + strconv.FormatInt(payment.ID, 10) + ":" + strconv.Itoa(page) + ":" + scope
	var rows [][]models.InlineKeyboardButton
	if canResendReceipt(payment) {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "upay.notice_receipt"), "pay:notice:r"+suffix)})
	}
	if canResendSubscription(payment) {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "upay.notice_sub"), "pay:notice:s"+suffix)})
	}
	return rows
}

func (a *App) preparePaymentNotice(ctx context.Context, chatID int64, arg string) {
	lang := a.lang(chatID)
	fields := strings.Split(arg, ":")
	st := a.storeRef()
	if len(fields) != 4 || st == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_stale"))
		return
	}
	id, idErr := strconv.ParseInt(fields[1], 10, 64)
	page, pageErr := strconv.Atoi(fields[2])
	if idErr != nil || id <= 0 || pageErr != nil || page < 0 || page > 100000 || (fields[3] != "a" && fields[3] != "u") {
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_stale"))
		return
	}
	p, err := st.GetPayment(ctx, id)
	kind := fields[0]
	if err != nil || !(kind == "r" && canResendReceipt(p) || kind == "s" && canResendSubscription(p)) {
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_stale"))
		return
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_fail"))
		return
	}
	draft := &paymentNoticeDraft{id: id, userID: p.TelegramID, kind: kind, all: fields[3] == "a", page: page,
		token: hex.EncodeToString(random[:]), expires: time.Now().Add(5 * time.Minute)}
	ui := a.getUI(chatID)
	a.mu.Lock()
	ui.paymentNotice = draft
	a.mu.Unlock()
	suffix := strconv.FormatInt(id, 10) + ":" + draft.token
	prompt := i18n.T(lang, "upay.notice_confirm_receipt", id, p.TelegramID)
	if kind == "s" {
		prompt = i18n.T(lang, "upay.notice_confirm_sub", p.TelegramID)
	}
	a.sendPaymentNoticeScreen(ctx, chatID, draft.all, prompt, [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "upay.notice_send"), "pay:noticeok:"+suffix)},
		{btn(i18n.T(lang, "btn.back"), "pay:noticeback:"+suffix)},
	})
}

func (a *App) finishPaymentNotice(ctx context.Context, chatID int64, arg string, send bool) {
	ui := a.getUI(chatID)
	lang := a.lang(chatID)
	id, token, _ := strings.Cut(arg, ":")
	a.mu.Lock()
	draft := ui.paymentNotice
	valid := draft != nil && strconv.FormatInt(draft.id, 10) == id && draft.token == token && time.Now().Before(draft.expires)
	if valid {
		ui.paymentNotice = nil
	}
	a.mu.Unlock()
	if !valid {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_stale"))
		return
	}
	if !send {
		a.showUserPayment(ctx, chatID, draft.id, draft.page, draft.all)
		return
	}
	payment, err := a.paymentForNotice(ctx, draft.id)
	if err != nil || payment.TelegramID != draft.userID {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, chatID, i18n.T(lang, "upay.notice_stale"))
		return
	}
	if draft.kind == "s" {
		err = a.resendPaymentSubscription(ctx, payment)
	} else {
		err = a.resendPaymentReceipt(ctx, payment)
	}
	setTelegramAuditError(ctx, err)
	note := i18n.T(lang, "upay.notice_sent")
	if err != nil {
		note = i18n.T(lang, "upay.notice_fail")
	}
	back := "usr:pay:"
	if draft.all {
		back = "pay:card:"
	}
	a.sendPaymentNoticeScreen(ctx, chatID, draft.all, note, [][]models.InlineKeyboardButton{navBack(lang, back+id+":"+strconv.Itoa(draft.page))})
}

func (a *App) sendPaymentNoticeScreen(ctx context.Context, chatID int64, all bool, text string, rows [][]models.InlineKeyboardButton) {
	if all {
		a.sendPayKB(withAdminClosed(ctx), chatID, text, rows)
		return
	}
	a.sendUsrKB(ctx, chatID, text, rows)
}
