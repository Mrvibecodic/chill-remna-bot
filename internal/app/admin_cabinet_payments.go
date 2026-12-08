package app

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func canResendReceipt(p *model.Payment) bool {
	if p == nil || p.Status != model.PaymentPaid || !hasChat(p.TelegramID) {
		return false
	}
	kind := payKindOf(p)
	return kind != payKindTrial && kind != payKindGrant
}

func (a *App) paymentForNotice(ctx context.Context, paymentID int64) (*model.Payment, error) {
	if paymentID <= 0 || a.msg == nil {
		return nil, errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	p, err := st.GetPayment(ctx, paymentID)
	if err != nil || p == nil {
		return nil, errors.New("notification unavailable")
	}
	return p, nil
}

func (a *App) AdminWebResendReceipt(ctx context.Context, paymentID int64) error {
	p, err := a.paymentForNotice(ctx, paymentID)
	if err != nil {
		return err
	}
	return a.resendPaymentReceipt(ctx, p)
}

// The recorded provider amount identifies the payment. It need not equal
// the amount credited to the user's balance.
func (a *App) resendPaymentReceipt(ctx context.Context, p *model.Payment) error {
	if !canResendReceipt(p) {
		return errors.New("notification unavailable")
	}
	amount, date := strings.TrimSpace(p.Amount), strings.TrimSpace(p.CreatedAt)
	if amount == "" {
		amount = "—"
	}
	if date == "" {
		date = "—"
	}
	lang := a.lang(p.TelegramID)
	date = receiptField(date, 80)
	amount = receiptField(amount, 200)
	var notice string
	switch {
	case p.Comment == packRefundComment:
		notice = i18n.T(lang, "payment.repeat_pack_refund", date, amount)
	case payIsPack(p) && p.Snapshot.PackGB > 0:
		notice = i18n.T(lang, "payment.repeat_pack", date, amount, p.Snapshot.PackGB)
	case payKindOf(p) == payKindTopUp:
		notice = i18n.T(lang, "payment.repeat_topup", date, amount)
	default:
		notice = i18n.T(lang, "payment.repeat_receipt", date, amount)
	}
	return a.deliverPaymentNotice(ctx, p.TelegramID, notice)
}

func receiptField(value string, limit int) string {
	return html.EscapeString(clipRunes(value, limit, "…"))
}

func (a *App) deliverPaymentNotice(ctx context.Context, userID int64, msg string) error {
	if a.notifyKB(ctx, userID, msg, nil) == 0 {
		return errors.New("delivery failed")
	}
	return nil
}

func canResendSubscription(p *model.Payment) bool {
	return p != nil && p.Status == model.PaymentPaid && hasChat(p.TelegramID) && payKindOf(p) != payKindTopUp && !payIsPack(p)
}

// AdminWebResendSubscription sends the current subscription details only; it
// never repeats payment settlement or modifies the subscription.
func (a *App) AdminWebResendSubscription(ctx context.Context, paymentID int64) error {
	p, err := a.paymentForNotice(ctx, paymentID)
	if err != nil {
		return err
	}
	return a.resendPaymentSubscription(ctx, p)
}

func (a *App) resendPaymentSubscription(ctx context.Context, p *model.Payment) error {
	if !canResendSubscription(p) {
		return errors.New("notification unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	snapshot, exists, err := panel.SubscriptionSnapshot(ctx, p.TelegramID)
	if err != nil || !exists || snapshot.Status != "ACTIVE" || snapshot.URL == "" {
		return errors.New("subscription unavailable")
	}
	if !remnawave.IsEternal(snapshot.ExpireAt) {
		expires, ok := parseStamp(snapshot.ExpireAt)
		if !ok || !expires.After(time.Now()) {
			return errors.New("subscription expired")
		}
	}
	if a.sendSubActive(ctx, p.TelegramID, a.rewriteSub(snapshot.URL), snapshot.ExpireAt) == 0 {
		return errors.New("delivery failed")
	}
	return nil
}

func (a *App) AdminWebPaymentsByExternalID(ctx context.Context, page int, externalID string) ([]model.AdminWebPayment, int, error) {
	externalID = strings.TrimSpace(externalID)
	if page < 0 || page > 100000 || externalID == "" || len(externalID) > 256 {
		return nil, 0, errors.New("invalid query")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	search, ok := st.(interface {
		ListPaymentsByExternalID(context.Context, string, int, int) ([]model.Payment, int, error)
	})
	if !ok {
		return nil, 0, errors.New("search unavailable")
	}
	payments, total, err := search.ListPaymentsByExternalID(ctx, externalID, 20, page*20)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AdminWebPayment, 0, len(payments))
	for _, p := range payments {
		out = append(out, model.AdminWebPayment{ID: strconv.FormatInt(p.ID, 10), UserID: strconv.FormatInt(p.TelegramID, 10), Method: p.Method, Amount: p.Amount, Status: p.Status, CreatedAt: p.CreatedAt})
	}
	return out, total, nil
}

func (a *App) AdminWebPayments(ctx context.Context, page int, userID int64) ([]model.AdminWebPayment, int, error) {
	if page < 0 || page > 100000 {
		return nil, 0, errors.New("invalid page")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	var payments []model.Payment
	var total int
	var err error
	if userID != 0 {
		payments, total, err = st.ListUserPayments(ctx, userID, 20, page*20)
	} else {
		payments, total, err = st.ListPayments(ctx, 20, page*20)
	}
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AdminWebPayment, 0, len(payments))
	for _, p := range payments {
		out = append(out, model.AdminWebPayment{ID: strconv.FormatInt(p.ID, 10), UserID: strconv.FormatInt(p.TelegramID, 10), Method: p.Method, Amount: p.Amount, Status: p.Status, CreatedAt: p.CreatedAt})
	}
	return out, total, nil
}

func (a *App) AdminWebUserPayments(ctx context.Context, uid int64, page int) (model.AdminWebUserPayments, error) {
	var out model.AdminWebUserPayments
	if uid == 0 || page < 0 || page > 100000 {
		return out, errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return out, err
	}
	if u == nil {
		return out, errors.New("user not found")
	}
	all, total, err := st.ListUserPayments(ctx, uid, userPaysTotalsLimit, 0)
	if err != nil {
		return out, err
	}
	items, _, err := st.ListUserPayments(ctx, uid, userPaysPageSize, page*userPaysPageSize)
	if err != nil {
		return out, err
	}
	out.Paid, out.Refunded, out.HasBalance = userPayTotals(all)
	out.Total = total
	out.Page = page
	out.TotalsTruncated = total > userPaysTotalsLimit
	out.Items = make([]model.AdminWebPayment, 0, len(items))
	for _, p := range items {
		out.Items = append(out.Items, model.AdminWebPayment{ID: strconv.FormatInt(p.ID, 10), UserID: strconv.FormatInt(p.TelegramID, 10), Method: p.Method, Amount: p.Amount, Status: p.Status, CreatedAt: p.CreatedAt})
	}
	return out, nil
}

func (a *App) AdminWebPayment(ctx context.Context, id int64) (*model.AdminWebPaymentDetail, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	p, err := st.GetPayment(ctx, id)
	if err != nil || p == nil {
		return nil, err
	}
	kinds := [...]string{"subscription", "topup", "trial", "grant", "balance"}
	lang := i18n.ContextLanguage(ctx, "ru")
	kind := payKindOf(p)
	term := ""
	var terms []string
	if kind != payKindTopUp && kind != payKindTrial {
		term = payTermLabel(lang, p)
		terms = a.snapTermsLines(ctx, lang, p.Snapshot)
		if p.Snapshot != nil && p.Snapshot.SwitchDays != 0 {
			terms = append(terms, i18n.T(lang, "upay.switch", p.Snapshot.SwitchDays))
		}
		for i := range terms {
			terms[i] = stripHTMLTags(terms[i])
		}
	}
	kindLabel := kinds[kind]
	if p.Comment == packRefundComment {
		kindLabel = "pack_refund"
	} else if payIsPack(p) && kind != payKindGrant {
		kindLabel = "pack"
	}
	return &model.AdminWebPaymentDetail{
		AdminWebPayment: model.AdminWebPayment{ID: strconv.FormatInt(p.ID, 10), UserID: strconv.FormatInt(p.TelegramID, 10), Method: p.Method, Amount: p.Amount, Status: p.Status, CreatedAt: p.CreatedAt},
		Kind:            kindLabel, Term: stripHTMLTags(term), Terms: terms, PlanName: a.payPlanName(ctx, lang, p.Snapshot, map[string]string{}),
		Comment: p.Comment, ExternalID: p.ExtID, Snapshot: p.Snapshot,
		CanResendSubscription: canResendSubscription(p), CanResendReceipt: canResendReceipt(p),
	}, nil
}
