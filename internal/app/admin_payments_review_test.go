package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/platega"
	"remnabot/internal/yookassa"
)

// p2pExtendPanel — учётка tg_555 с изменяемым сроком. lose — продление
// применяется, но ответ теряется (соединение рвётся); reject — панель
// отклоняет продление, ничего не меняя.
type p2pExtendPanel struct {
	mu      sync.Mutex
	expire  string
	patches int
	lose    bool
	reject  bool
	srv     *httptest.Server
}

func newP2PExtendPanel(t *testing.T) *p2pExtendPanel {
	t.Helper()
	p := &p2pExtendPanel{expire: "2030-01-01T00:00:00Z"}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p.mu.Lock()
		defer p.mu.Unlock()
		if strings.Contains(r.URL.Path, "/by-telegram-id/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"response": []map[string]any{{
				"uuid": "u1", "tag": "CHILLBOT", "username": "tg_555", "subscriptionUrl": "https://sub/x", "expireAt": p.expire,
			}}})
			return
		}
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/api/users") {
			if p.reject {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"bad"}`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			p.patches++
			if v, ok := body["expireAt"].(string); ok {
				p.expire = v
			}
			if p.lose {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": map[string]any{
				"uuid": "u1", "subscriptionUrl": "https://sub/x", "expireAt": p.expire,
			}})
			return
		}
		_, _ = w.Write([]byte(`{"response":{}}`))
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func submittedP2PPurchase(t *testing.T, fs *fakeStore) *model.P2PRequest {
	t.Helper()
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	r := &model.P2PRequest{TelegramID: 555, Months: 1, Price: "150", Status: model.P2PSubmitted, Card: "CARD-1"}
	if err := fs.CreateP2PRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	return r
}

// Продление в панели прошло, но ответ потерялся: заявка не возвращается в
// очередь, и повторное решение не продлевает подписку второй раз.
func TestP2PApprove_LostPanelAnswerDoesNotRequeue(t *testing.T) {
	p := newP2PExtendPanel(t)
	p.lose = true
	a, fs := snapApp(t, p.srv.URL)
	r := submittedP2PPurchase(t, fs)
	ctx := context.Background()

	err := a.AdminWebP2PApprove(ctx, r.ID, "150")
	if !errors.Is(err, model.ErrP2PDecisionPartial) {
		t.Fatalf("исход должен быть неполным, err=%v", err)
	}
	got, _ := fs.GetP2PRequest(ctx, r.ID)
	if got == nil || got.Status != model.P2PApproved {
		t.Fatalf("заявка вернулась в очередь: %+v", got)
	}
	p.lose = false
	if err := a.AdminWebP2PApprove(ctx, r.ID, "150"); err == nil || errors.Is(err, model.ErrP2PDecisionPartial) {
		t.Fatalf("повторное решение принято: %v", err)
	}
	if p.patches != 1 {
		t.Fatalf("продлений в панели: %d", p.patches)
	}
}

// Панель отказала и учётку не тронула: заявка возвращается в очередь, повтор
// после исправления продлевает один раз.
func TestP2PApprove_DefinitePanelRefusalRequeues(t *testing.T) {
	p := newP2PExtendPanel(t)
	p.reject = true
	a, fs := snapApp(t, p.srv.URL)
	r := submittedP2PPurchase(t, fs)
	ctx := context.Background()

	err := a.AdminWebP2PApprove(ctx, r.ID, "150")
	if err == nil || errors.Is(err, model.ErrP2PDecisionPartial) {
		t.Fatalf("ожидалась ошибка выдачи, err=%v", err)
	}
	got, _ := fs.GetP2PRequest(ctx, r.ID)
	if got == nil || got.Status != model.P2PSubmitted {
		t.Fatalf("заявка не вернулась в очередь: %+v", got)
	}
	p.reject = false
	if err := a.AdminWebP2PApprove(ctx, r.ID, "150"); err != nil {
		t.Fatalf("повтор не прошёл: %v", err)
	}
	if p.patches != 1 {
		t.Fatalf("продлений в панели: %d", p.patches)
	}
}

// Выключенный Heleket закрывает только новые счета: оплата уже открытого
// счёта доходит и вебхуком, и сверкой.
func TestHeleketDisabled_OpenInvoicesStillSettle(t *testing.T) {
	a := hlStub(t, `{"state":0,"result":{"uuid":"u-9","order_id":"hlt-555-50000-abcd","status":"paid","amount":"500.00","currency":"RUB","is_final":true,"additional_data":"tg=555&kp=50000"}}`)
	a.botCfg.Heleket.Enabled = false
	fs := a.store.(*fakeStore)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	pi := &model.PendingInvoice{Method: model.PayMethodHeleket, ExtID: "hl:u-9", TelegramID: 555, Purpose: purposeTopUp, Kopecks: 50000}
	_ = fs.AddPendingInvoice(ctx, pi)

	if a.hlClient() != nil {
		t.Fatal("выключенный способ выставляет новые счета")
	}
	a.reconcileInvoice(ctx, fs, pi)
	if got, _ := fs.GetUser(ctx, 555); got == nil || got.Balance != 50000 {
		t.Fatalf("сверка пропустила открытый счёт: %+v", got)
	}
	if _, err := a.HandleHeleketWebhook(ctx, []byte(`{"type":"payment","uuid":"u-9","status":"paid"}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := fs.GetUser(ctx, 555); got == nil || got.Balance != 50000 {
		t.Fatalf("повторная доставка зачислила второй раз: %+v", got)
	}
}

func TestHeleketDisabled_WebhookSettles(t *testing.T) {
	a := hlStub(t, `{"state":0,"result":{"uuid":"u-8","order_id":"hlt-555-50000-abcd","status":"paid","amount":"500.00","currency":"RUB","is_final":true,"additional_data":"tg=555&kp=50000"}}`)
	a.botCfg.Heleket.Enabled = false
	fs := a.store.(*fakeStore)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	_ = fs.AddPendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodHeleket, ExtID: "hl:u-8", TelegramID: 555, Purpose: purposeTopUp, Kopecks: 50000})
	if _, err := a.HandleHeleketWebhook(ctx, []byte(`{"type":"payment","uuid":"u-8","status":"paid"}`)); err != nil {
		t.Fatal(err)
	}
	if got, _ := fs.GetUser(ctx, 555); got == nil || got.Balance != 50000 {
		t.Fatalf("вебхук выключенного способа не зачислил: %+v", got)
	}
}

func TestCryptoBotDisabled_ReconcileSettles(t *testing.T) {
	cryptoBotStub(t, "paid")
	a, _ := snapApp(t, "http://127.0.0.1:1")
	a.botCfg.CryptoBot = model.CryptoBotConfig{Enabled: false, Token: "token"}
	fs := a.store.(*fakeStore)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	pi := &model.PendingInvoice{Method: model.PayMethodCryptoBot, ExtID: "cb:42", TelegramID: 555, Purpose: purposeTopUp, Kopecks: 50000}
	_ = fs.AddPendingInvoice(ctx, pi)
	a.reconcileInvoice(ctx, fs, pi)
	if got, _ := fs.GetUser(ctx, 555); got == nil || got.Balance != 50000 {
		t.Fatalf("сверка выключенного CryptoBot пропустила счёт: %+v", got)
	}
}

// Строка счёта не записалась — ссылку на оплату не отдаём: такую оплату не
// нашла бы сверка, а пополнение зачислить было бы не на что опереться.
func TestTopUpInvoiceWithoutPendingRowIsNotIssued(t *testing.T) {
	cryptoBotStub(t, "active")
	a, _, fs := p2pTopUpApp(t, true)
	a.botCfg.CryptoBot = model.CryptoBotConfig{Enabled: true, Token: "token"}
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	if !a.topUpMethodOn("cb", false) {
		t.Fatal("способ пополнения не включён — проверка ниже ничего бы не доказала")
	}
	fs.pendingErr = errors.New("db down")
	if url, _, err := a.topUpCreate(ctx, 555, 50000, "cb", false); err == nil || url != "" {
		t.Fatalf("ссылка выдана без строки счёта: url=%q err=%v", url, err)
	}
	fs.pendingErr = nil
	if url, _, err := a.topUpCreate(ctx, 555, 50000, "cb", false); err != nil || url == "" {
		t.Fatalf("контроль: url=%q err=%v", url, err)
	}
}

func TestPurchaseInvoiceWithoutPendingRowIsNotIssued(t *testing.T) {
	cryptoBotStub(t, "active")
	a, fs := snapApp(t, "http://127.0.0.1:1")
	a.botCfg.CryptoBot = model.CryptoBotConfig{Enabled: true, Token: "token"}
	fs.pendingErr = errors.New("db down")
	if url, _, err := a.cbCreateInvoiceSnap(context.Background(), 555, 1, "150", false, nil); err == nil || url != "" {
		t.Fatalf("ссылка выдана без строки счёта: url=%q err=%v", url, err)
	}
}

// Невыданный пакет со звёздами: отказ записан в платежи, но вернуть звёзды из
// веба можно — так же, как кнопкой в Telegram.
func TestStarsRefundOfManualPackAllowedInWeb(t *testing.T) {
	a, fs := snapApp(t, "http://127.0.0.1:1")
	fm := a.msg.(*fakeMsg)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	if err := fs.AddPayment(ctx, &model.Payment{
		TelegramID: 555, Method: model.PayMethodStars, Amount: "65 ⭐", Status: model.PaymentRejected,
		ExtID: "ch-1", Comment: packManualComment,
	}); err != nil {
		t.Fatal(err)
	}
	a.starsOfferRefund(ctx, 555, "ch-1", 65)
	offers, err := a.AdminWebStarsRefundOffers(ctx)
	if err != nil || len(offers) != 1 || offers[0].ChargeID != "ch-1" {
		t.Fatalf("предложение не показано: %+v %v", offers, err)
	}
	if err := a.AdminWebRefundStars(ctx, 555, "ch-1", 65); err != nil {
		t.Fatalf("возврат отклонён: %v", err)
	}
	if len(fm.refunds) != 1 {
		t.Fatalf("возвратов в Telegram: %v", fm.refunds)
	}
	if err := a.AdminWebRefundStars(ctx, 555, "ch-1", 65); err == nil {
		t.Fatal("повторный возврат принят")
	}
}

// Выданная оплата по-прежнему закрывает возврат из веба.
func TestStarsRefundOfPaidChargeBlockedInWeb(t *testing.T) {
	a, fs := snapApp(t, "http://127.0.0.1:1")
	ctx := context.Background()
	_ = fs.AddPayment(ctx, &model.Payment{TelegramID: 555, Method: model.PayMethodStars, Amount: "65 ⭐", Status: model.PaymentPaid, ExtID: "ch-2"})
	a.starsOfferRefund(ctx, 555, "ch-2", 65)
	if err := a.AdminWebRefundStars(ctx, 555, "ch-2", 65); err == nil {
		t.Fatal("возврат выданной оплаты принят")
	}
}

// Подтверждённый chargeback Platega снимает платёж из выручки.
func TestPlategaChargebackMarksPaymentRefunded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "tx-cb", "status": "CHARGEBACKED", "payload": "telegram_id=555&months=1",
			"paymentDetails": map[string]any{"amount": 150, "currency": "RUB"},
		})
	}))
	t.Cleanup(srv.Close)
	old := platega.BaseURL
	platega.BaseURL = srv.URL
	t.Cleanup(func() { platega.BaseURL = old })
	a, fs := snapApp(t, "http://127.0.0.1:1")
	a.botCfg.Platega = model.PlategaConfig{Enabled: true, MerchantID: "m-1", Secret: "s-1"}
	ctx := context.Background()
	_ = fs.AddPayment(ctx, &model.Payment{TelegramID: 555, Method: model.PayMethodPlatega, Months: 1, Amount: "150 ₽", Status: model.PaymentPaid, ExtID: "tx-cb"})

	if ok, err := a.HandlePlategaWebhook(ctx, "m-1", "s-1", []byte(`{"id":"tx-cb"}`)); err != nil || !ok {
		t.Fatalf("вебхук: ok=%v err=%v", ok, err)
	}
	for _, p := range fs.pays {
		if p.ExtID == "tx-cb" && p.Status != model.PaymentRefunded {
			t.Fatalf("платёж остался %q", p.Status)
		}
	}
}

func ykRefundStub(t *testing.T, refunded string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"pay-r","status":"succeeded","paid":true,"amount":{"value":"150.00","currency":"RUB"},"refunded_amount":{"value":"` + refunded + `","currency":"RUB"}}`))
	}))
	t.Cleanup(srv.Close)
	old := yookassa.BaseURL
	yookassa.BaseURL = srv.URL
	t.Cleanup(func() { yookassa.BaseURL = old })
}

// Частичный возврат ЮKassa не снимает платёж целиком; полный — снимает.
func TestYooKassaPartialRefundKeepsPaymentPaid(t *testing.T) {
	for _, tc := range []struct {
		refunded, want string
	}{{"50.00", model.PaymentPaid}, {"150.00", model.PaymentRefunded}} {
		ykRefundStub(t, tc.refunded)
		a, fs := snapApp(t, "http://127.0.0.1:1")
		a.botCfg.YooKassa = model.YooKassaConfig{Enabled: true, ShopID: "shop", SecretKey: "sec"}
		ctx := context.Background()
		_ = fs.AddPayment(ctx, &model.Payment{TelegramID: 555, Method: model.PayMethodYooKassa, Months: 1, Amount: "150 ₽", Status: model.PaymentPaid, ExtID: "pay-r"})
		body := []byte(`{"event":"refund.succeeded","object":{"id":"rf-1","payment_id":"pay-r"}}`)
		if ok, err := a.HandleYooKassaWebhook(ctx, body); err != nil || !ok {
			t.Fatalf("вебхук: ok=%v err=%v", ok, err)
		}
		for _, p := range fs.pays {
			if p.ExtID == "pay-r" && p.Status != tc.want {
				t.Fatalf("возврат %s: статус %q, ожидался %q", tc.refunded, p.Status, tc.want)
			}
		}
	}
}

// Заявка на доступ к переводам не записалась — повторная попытка человека
// ставит её снова, а не упирается в ограничитель на сутки.
func TestP2PAccessRequestRetriedAfterStoreError(t *testing.T) {
	a, fm, fs := p2pTopUpApp(t, false)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 555)
	count := func() int {
		fm.mu.Lock()
		defer fm.mu.Unlock()
		n := 0
		for _, s := range fm.texts {
			if strings.Contains(s, "доступ к оплате переводом") {
				n++
			}
		}
		return n
	}
	fs.accessReqErr = errors.New("db down")
	a.notifyAdminUserRequest(ctx, 555)
	first := count()
	fs.accessReqErr = nil
	a.notifyAdminUserRequest(ctx, 555)
	second := count()
	a.notifyAdminUserRequest(ctx, 555)
	if first == 0 || second <= first || count() != second {
		t.Fatalf("уведомления: %d, %d, %d", first, second, count())
	}
}
