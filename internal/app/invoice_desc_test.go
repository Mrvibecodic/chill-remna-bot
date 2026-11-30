package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"remnabot/internal/cryptobot"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/platega"
	"remnabot/internal/yookassa"
)

// descGateways — заглушки ЮKassa, Platega и CryptoBot, запоминающие
// описание последнего счёта по каждому способу.
type descGateways struct {
	mu   sync.Mutex
	last map[string]string
}

func (g *descGateways) get(method string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.last[method]
}

func (g *descGateways) reset() {
	g.mu.Lock()
	g.last = map[string]string{}
	g.mu.Unlock()
}

func newDescGateways(t *testing.T) *descGateways {
	t.Helper()
	g := &descGateways{last: map[string]string{}}
	capture := func(method, reply string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if d, ok := body["description"].(string); ok {
				g.mu.Lock()
				g.last[method] = d
				g.mu.Unlock()
			}
			_, _ = w.Write([]byte(reply))
		}))
	}
	yk := capture(model.PayMethodYooKassa, `{"id":"yk-desc","status":"pending","confirmation":{"type":"redirect","confirmation_url":"https://pay.example.com/yk"}}`)
	pl := capture(model.PayMethodPlatega, `{"transactionId":"11111111-1111-1111-1111-111111111111","status":"PENDING","redirect":"https://pay.example.com/pl"}`)
	cb := capture(model.PayMethodCryptoBot, `{"ok":true,"result":{"invoice_id":42,"status":"active","mini_app_invoice_url":"https://t.me/inv"}}`)
	oy, op, oc := yookassa.BaseURL, platega.BaseURL, cryptobot.BaseURL
	yookassa.BaseURL, platega.BaseURL, cryptobot.BaseURL = yk.URL, pl.URL, cb.URL
	t.Cleanup(func() {
		yookassa.BaseURL, platega.BaseURL, cryptobot.BaseURL = oy, op, oc
		yk.Close()
		pl.Close()
		cb.Close()
	})
	return g
}

func enableDescGateways(a *App) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.botCfg.YooKassa = model.YooKassaConfig{Enabled: true, ShopID: "shop", SecretKey: "sec", ReturnURL: "https://t.me"}
	a.botCfg.Platega = model.PlategaConfig{Enabled: true, MerchantID: "m", Secret: "s", ReturnURL: "https://t.me"}
	a.botCfg.CryptoBot.Enabled = true
	a.botCfg.CryptoBot.Token = "t"
}

var descMethods = []string{model.PayMethodYooKassa, model.PayMethodPlatega, model.PayMethodCryptoBot}

// Описание счёта за тариф одно во всех интерфейсах: название тарифа как есть
// (это обычный текст, «<» и «&» в нём — часть имени) и срок.
func TestPlanInvoiceDesc_SameEverywhere(t *testing.T) {
	ctx := context.Background()
	a, fs := planApp(t)
	g := newDescGateways(t)
	enableDescGateways(a)
	p := vipPlan(t, fs, model.PlanAvailAll)
	p.Name = "Тариф <VIP> & Co"
	_ = fs.SavePlan(ctx, p)
	const uid int64 = 1000000001
	_ = fs.UpsertUser(ctx, uid)

	// Мини-апп и кабинет.
	for _, m := range descMethods {
		g.reset()
		if _, _, err := a.miniPayURL(ctx, uid, &sale{Plan: p, D: &p.Durations[0], Months: 1}, m, false); err != nil {
			t.Fatalf("%s: счёт не выставлен: %v", m, err)
		}
		if got, want := g.get(m), "«Тариф <VIP> & Co» на 1 мес."; got != want {
			t.Fatalf("мини-апп %s: описание %q, ждали %q", m, got, want)
		}
	}

	// Чат — через настоящие кнопки.
	for _, m := range []struct{ method, val string }{
		{model.PayMethodYooKassa, "yk"}, {model.PayMethodPlatega, "pl"}, {model.PayMethodCryptoBot, "cb"},
	} {
		g.reset()
		a.handleCallback(ctx, cb(uid, "buy:1"))
		a.handleCallback(ctx, cb(uid, "method:"+m.val))
		if got, want := g.get(m.method), "«Базовый» на 1 мес."; got != want {
			t.Fatalf("чат %s: описание %q, ждали %q", m.method, got, want)
		}
	}
}

// Автосписание ЮKassa продлевает тариф с тем же описанием, что и покупка.
func TestPlanInvoiceDesc_AutoPay(t *testing.T) {
	ctx := context.Background()
	a, fs := autoPayApp(t)
	g := newDescGateways(t)
	p := vipPlan(t, fs, model.PlanAvailAll)
	const uid int64 = 1000000002
	_ = fs.UpsertUser(ctx, uid)
	ap := &model.AutoPay{
		TelegramID: uid, Method: model.PayMethodYooKassa, MethodID: "pm", Months: 1,
		Enabled: true, Snapshot: &model.PlanSnapshot{Code: p.Code, Months: 1},
	}
	_ = fs.SetAutoPay(ctx, ap)
	now := time.Now().UTC()
	a.chargeAutoPay(ctx, ap, now, now.Add(time.Hour))
	if got, want := g.get(model.PayMethodYooKassa), "«VIP» на 1 мес."; got != want {
		t.Fatalf("автосписание: описание %q, ждали %q", got, want)
	}
}

// Свой текст способа (yk.invoice_desc) главнее общего описания — установки,
// где его уже настроили, видят то же, что задали; остальные способы — общее.
func TestPlanInvoiceDesc_OwnMethodTextWins(t *testing.T) {
	ctx := context.Background()
	a, fs := planApp(t)
	g := newDescGateways(t)
	enableDescGateways(a)
	p := vipPlan(t, fs, model.PlanAvailAll)
	const uid int64 = 1000000003
	_ = fs.UpsertUser(ctx, uid)

	if rej := i18n.SetOverrides(map[string]map[string]string{"ru": {"yk.invoice_desc": "Оплата сервиса на {months} мес."}}); rej != nil {
		t.Fatalf("свой текст не принят: %v", rej)
	}
	t.Cleanup(i18n.ResetOverrides)

	for _, m := range descMethods {
		if _, _, err := a.miniPayURL(ctx, uid, &sale{Plan: p, D: &p.Durations[0], Months: 1}, m, false); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if got := g.get(model.PayMethodYooKassa); got != "Оплата сервиса на 1 мес." {
		t.Fatalf("ЮKassa: свой текст не применён: %q", got)
	}
	for _, m := range []string{model.PayMethodPlatega, model.PayMethodCryptoBot} {
		if got := g.get(m); got != "«VIP» на 1 мес." {
			t.Fatalf("%s: ждали общее описание, пришло %q", m, got)
		}
	}
	g.reset()
	a.handleCallback(ctx, cb(uid, "buy:1"))
	a.handleCallback(ctx, cb(uid, "method:yk"))
	if got := g.get(model.PayMethodYooKassa); got != "Оплата сервиса на 1 мес." {
		t.Fatalf("чат ЮKassa: свой текст не применён: %q", got)
	}
}

// Свой длинный pay.desc_plan с длинным именем тарифа не выходит за 128
// символов (предел ЮKassa).
func TestPlanInvoiceDesc_Limit(t *testing.T) {
	ctx := context.Background()
	a, fs := planApp(t)
	g := newDescGateways(t)
	enableDescGateways(a)
	p := vipPlan(t, fs, model.PlanAvailAll)
	p.Name = strings.Repeat("я", planNameMaxLen)
	_ = fs.SavePlan(ctx, p)
	const uid int64 = 1000000004
	_ = fs.UpsertUser(ctx, uid)

	tpl := "Оплата услуг сервиса по тарифу {plan} сроком на {months} мес. " + strings.Repeat("ж", 50)
	if rej := i18n.SetOverrides(map[string]map[string]string{"ru": {"pay.desc_plan": tpl}}); rej != nil {
		t.Fatalf("свой текст не принят: %v", rej)
	}
	t.Cleanup(i18n.ResetOverrides)

	if _, _, err := a.miniPayURL(ctx, uid, &sale{Plan: p, D: &p.Durations[0], Months: 1}, model.PayMethodYooKassa, false); err != nil {
		t.Fatal(err)
	}
	got := g.get(model.PayMethodYooKassa)
	if n := utf8.RuneCountInString(got); n != 128 || !strings.HasPrefix(got, "Оплата услуг сервиса по тарифу я") {
		t.Fatalf("описание %d символов: %q", n, got)
	}
}
