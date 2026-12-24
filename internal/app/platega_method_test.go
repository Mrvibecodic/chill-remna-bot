package app

import (
	"context"
	"strings"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/platega"
)

// Кнопка в боте проходит все методы по кругу, экран называет текущий.
func TestPlategaMethodCycle(t *testing.T) {
	a, fm, _, _ := plTopUpStub(t, true)
	ctx := context.Background()
	for _, want := range []struct {
		method int
		label  string
	}{
		{platega.MethodCards, "Карты РФ"},
		{platega.MethodChoice, "выбор на странице Platega"},
		{platega.MethodSBP, "СБП (QR)"},
	} {
		a.onPlategaAdmin(ctx, 100, "method")
		if got := a.plConfig().Method; got != want.method {
			t.Fatalf("метод %d, ожидался %d", got, want.method)
		}
		if !strings.Contains(fm.joined(), "Метод: "+want.label) {
			t.Fatalf("на экране нет «%s»:\n%s", want.label, fm.joined())
		}
	}
	for saved, want := range map[int]int{0: platega.MethodSBP, 99: platega.MethodSBP, platega.MethodCardsLegacy: platega.MethodCards} {
		if got := plMethodOf(saved); got != want {
			t.Fatalf("сохранено %d: %d, ожидалось %d", saved, got, want)
		}
	}
}

// Веб-админка принимает выбор на странице Platega, посторонний код — нет.
func TestPlategaMethodWeb(t *testing.T) {
	a, _, _, _ := plTopUpStub(t, true)
	ctx := context.Background()
	m := platega.MethodChoice
	if err := a.AdminWebSetGateway(ctx, model.PayMethodPlatega, model.AdminGatewayUpdate{Method: &m}); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.AdminWebGateway(model.PayMethodPlatega); got.Method != platega.MethodChoice || a.plMethod() != platega.MethodChoice {
		t.Fatalf("метод не сохранён: %+v", got)
	}
	m = 5
	if err := a.AdminWebSetGateway(ctx, model.PayMethodPlatega, model.AdminGatewayUpdate{Method: &m}); err == nil {
		t.Fatal("посторонний код метода принят")
	}
}

// Покупка с выбором на странице Platega: оплата картой на сумму с комиссией
// всё равно выдаёт подписку, в журнале метод назван словом.
func TestPlategaChoicePurchase(t *testing.T) {
	_, _, _, created := plTopUpStub(t, true) // только ради заглушки API Platega
	var patched map[string]any
	srv := snapPanel(t, &patched)
	a, fs := snapApp(t, srv.URL)
	a.msg = &fakeMsg{}
	a.botCfg.Platega = model.PlategaConfig{Enabled: true, MerchantID: "m-1", Secret: "s-1", Method: platega.MethodChoice}
	ctx := context.Background()
	const u int64 = 555
	_ = fs.UpsertUser(ctx, u)

	link, txID, err := a.plCreateTransactionSnap(ctx, u, 1, 108, "VPN", "https://example.com/r", nil)
	if err != nil || link != "https://pay.example.test/choice" || (*created)["payload"] != "telegram_id=555&months=1" {
		t.Fatalf("счёт: link=%q err=%v тело=%v", link, err, *created)
	}
	if ok, err := a.HandlePlategaWebhook(ctx, "m-1", "s-1", []byte(`{"id":"`+txID+`","status":"CONFIRMED","paymentMethod":11}`)); err != nil || !ok {
		t.Fatalf("вебхук: ok=%v err=%v", ok, err)
	}
	if ok, _ := fs.HasPaidPayment(ctx, u); !ok || patched == nil {
		t.Fatalf("подписка не выдана: оплачено=%v панель=%v", ok, patched)
	}
	logs, _ := fs.PayLogs(ctx, txID, 0, 0)
	if len(logs) == 0 || !strings.Contains(logs[0].Detail, "method=choice") {
		t.Fatalf("журнал: %+v", logs)
	}
}
