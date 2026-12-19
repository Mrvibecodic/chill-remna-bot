package app

import (
	"context"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
)

// starTx — строка истории звёздных операций: входящая оплата.
func starTx(id string, payer int64, amount int, payload string) models.StarTransaction {
	return models.StarTransaction{
		ID: id, Amount: amount,
		Source: &models.TransactionPartner{User: &models.TransactionPartnerUser{
			TransactionType: "invoice_payment",
			User:            models.User{ID: payer},
			InvoicePayload:  payload,
		}},
	}
}

// Оплата, апдейт о которой не дожил до выдачи, догоняется сверкой.
// Telegram подтверждает получение апдейта сразу, а выдача ходит в панель
// секундами — перезапуск в это окно раньше убивал оплату навсегда.
func TestStarsRecon_CatchesLostPayment(t *testing.T) {
	var patched map[string]any
	srv := snapPanel(t, &patched)
	a, fs := snapApp(t, srv.URL)
	ctx := context.Background()
	const uid int64 = 555
	_ = fs.UpsertUser(ctx, uid)
	a.botCfg.Stars = model.StarsConfig{Enabled: true}
	a.botCfg.Pricing.Stars = map[int]int{1: 100}
	fm := &fakeMsg{starTx: []models.StarTransaction{starTx("chg-1", uid, 100, "stars:1")}}
	a.msg = fm

	a.reconcileStars(ctx)

	if done, _ := fs.PaymentByExtID(ctx, "chg-1"); !done {
		t.Fatal("потерянная оплата не догнана сверкой")
	}
	if patched == nil {
		t.Fatal("подписка не выдана")
	}

	// Повторный проход не выдаёт второй раз.
	before := len(fs.pays)
	a.reconcileStars(ctx)
	if len(fs.pays) != before {
		t.Fatalf("повторный проход выдал ещё раз: было %d, стало %d", before, len(fs.pays))
	}
}

// Возврат, о котором апдейт не дошёл, подхватывается тем же проходом.
func TestStarsRecon_MarksRefund(t *testing.T) {
	var patched map[string]any
	srv := snapPanel(t, &patched)
	a, fs := snapApp(t, srv.URL)
	ctx := context.Background()
	const uid int64 = 555
	a.botCfg.Stars = model.StarsConfig{Enabled: true}
	_ = fs.AddPayment(ctx, &model.Payment{
		TelegramID: uid, Method: model.PayMethodStars, Months: 1,
		Amount: "100 ⭐", Status: model.PaymentPaid, ExtID: "chg-2",
	})
	a.msg = &fakeMsg{starTx: []models.StarTransaction{{
		ID: "chg-2", Amount: -100,
		Receiver: &models.TransactionPartner{User: &models.TransactionPartnerUser{User: models.User{ID: uid}}},
	}}}

	if paid, _ := fs.HasPaidPayment(ctx, uid); !paid {
		t.Fatal("платёж не записан")
	}
	a.reconcileStars(ctx)
	if paid, _ := fs.HasPaidPayment(ctx, uid); paid {
		t.Fatal("возврат не помечен: платёж всё ещё считается оплаченным")
	}
}

// Админ может вернуть звёзды по застрявшей оплате.
func TestStarsRefund_ByAdmin(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	const uid int64 = 555
	_ = fs.AddPayment(ctx, &model.Payment{
		TelegramID: uid, Method: model.PayMethodStars, Months: 1,
		Amount: "100 ⭐", Status: model.PaymentPaid, ExtID: "chg-3",
	})

	a.handleCallback(ctx, cb(planAdmin, "star:refund:555:chg-3"))

	if len(fm.refunds) != 1 || fm.refunds[0] != "555:chg-3" {
		t.Fatalf("возврат не запрошен у Telegram: %v", fm.refunds)
	}
	if paid, _ := fs.HasPaidPayment(ctx, uid); paid {
		t.Fatal("после возврата платёж всё ещё оплачен")
	}
}

func TestAdminWebStarsRefundOnlyRecordedOffers(t *testing.T) {
	ctx := context.Background()
	a, messenger, st := planAdminApp(t)
	const uid int64 = 555
	const charge = "charge-under-review"
	a.starsOfferRefund(ctx, uid, charge, 25)
	offers, err := a.AdminWebStarsRefundOffers(ctx)
	if err != nil || len(offers) != 1 || offers[0].Amount != 25 || offers[0].Uncertain {
		t.Fatalf("offers: %+v %v", offers, err)
	}
	if err := a.AdminWebRefundStars(ctx, uid+1, charge, 25); err == nil {
		t.Fatal("payer mismatch was accepted")
	}
	if err := a.AdminWebRefundStars(ctx, uid, charge, 24); err == nil {
		t.Fatal("amount mismatch was accepted")
	}
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err == nil || len(messenger.refunds) != 1 {
		t.Fatalf("refund repeated: %v", messenger.refunds)
	}
	a.starsOfferRefund(ctx, uid, "settled-charge", 25)
	if err := st.AddPayment(ctx, &model.Payment{
		TelegramID: uid, Method: model.PayMethodStars, Amount: "25 Stars", Status: model.PaymentPaid, ExtID: "settled-charge",
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebRefundStars(ctx, uid, "settled-charge", 25); err == nil || len(messenger.refunds) != 1 {
		t.Fatal("settled charge was refunded from the exception queue")
	}
}

func TestAdminWebStarsRefundUnknownResultBlocksRetryAndIssuance(t *testing.T) {
	ctx := context.Background()
	a, messenger, _ := planAdminApp(t)
	const uid int64 = 555
	const charge = "ambiguous-refund"
	a.starsOfferRefund(ctx, uid, charge, 25)
	messenger.refundErr = context.DeadlineExceeded
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err == nil {
		t.Fatal("unknown refund reported success")
	}
	unlock, duplicate := a.lockDeal(ctx, uid, model.PayMethodStars, charge)
	defer unlock()
	if !duplicate {
		t.Fatal("delayed payment could issue a subscription while the refund is uncertain")
	}
	offers, err := a.AdminWebStarsRefundOffers(ctx)
	if err != nil || len(offers) != 1 || !offers[0].Uncertain {
		t.Fatalf("offers: %+v %v", offers, err)
	}
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err == nil || len(messenger.refunds) != 1 {
		t.Fatalf("refund repeated: %v", messenger.refunds)
	}
}

func TestStarsRecon_ClosesRefundWithoutPaymentRecord(t *testing.T) {
	ctx := context.Background()
	a, messenger, st := planAdminApp(t)
	a.botCfg.Stars = model.StarsConfig{Enabled: true}
	const uid int64 = 555
	const charge = "refund-confirmed-in-history"
	a.starsOfferRefund(ctx, uid, charge, 25)
	messenger.refundErr = context.DeadlineExceeded
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err == nil {
		t.Fatal("the simulated timeout should fail the request")
	}
	messenger.starTx = []models.StarTransaction{{
		ID: charge, Amount: -25,
		Receiver: &models.TransactionPartner{User: &models.TransactionPartnerUser{User: models.User{ID: uid}}},
	}}
	for range 2 {
		a.reconcileStars(ctx)
	}
	stage, err := st.StarsRefundStage(ctx, charge)
	if err != nil || stage != model.StarsRefundCompleted {
		t.Fatalf("charge status after reconciliation: %s, %v", stage, err)
	}
	offers, err := a.AdminWebStarsRefundOffers(ctx)
	if err != nil || len(offers) != 0 {
		t.Fatalf("completed refund still listed: %+v, %v", offers, err)
	}
	logs, err := st.PayLogs(ctx, charge, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	completed := 0
	for _, entry := range logs {
		if entry.Stage == model.StarsRefundCompleted {
			completed++
		}
	}
	if completed != 1 {
		t.Fatalf("refund was recorded %d times", completed)
	}
	if unlock, duplicate := a.lockDeal(ctx, uid, model.PayMethodStars, charge); !duplicate {
		unlock()
		t.Fatal("a refunded purchase could issue access after reconciliation")
	}
}

func TestAdminWebStarsRefundCanRetryAfterTelegramRateLimit(t *testing.T) {
	ctx := context.Background()
	a, messenger, _ := planAdminApp(t)
	const uid int64 = 555
	const charge = "rate-limited-refund"
	a.starsOfferRefund(ctx, uid, charge, 25)
	messenger.refundErr = &bot.TooManyRequestsError{RetryAfter: 30}
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err == nil {
		t.Fatal("rate-limited request reported success")
	}
	offers, err := a.AdminWebStarsRefundOffers(ctx)
	if err != nil || len(offers) != 1 || offers[0].Uncertain {
		t.Fatalf("rate-limited refund cannot be retried: %+v, %v", offers, err)
	}
	messenger.refundErr = nil
	if err := a.AdminWebRefundStars(ctx, uid, charge, 25); err != nil || len(messenger.refunds) != 2 {
		t.Fatalf("second attempt after rate limit: %v, requests: %v", err, messenger.refunds)
	}
}

// Ссылку-счёт можно переслать, но чужой плательщик проходит те же гейты.
func TestStarsPayload_CarriesAddressee(t *testing.T) {
	months, forID := starsPayload("stars:3:777")
	if months != 3 || forID != 777 {
		t.Fatalf("разбор нового формата: %d, %d", months, forID)
	}
	// Старый формат из переписки продолжает работать.
	months, forID = starsPayload("stars:1")
	if months != 1 || forID != 0 {
		t.Fatalf("разбор старого формата: %d, %d", months, forID)
	}
	if m, _ := starsPayload("мусор"); m != 0 {
		t.Fatal("чужой payload не должен разбираться")
	}
}
