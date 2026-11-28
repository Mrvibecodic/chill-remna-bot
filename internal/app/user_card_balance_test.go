package app

import (
	"context"
	"math"
	"strings"
	"testing"

	"remnabot/internal/model"
)

// Карточка пользователя в админке показывает баланс, пока кошелёк в ходу, и
// реферальный заработок, если он был. Пустой счёт при закрытом пополнении —
// шум, его не показываем.
func TestUserCard_Balance(t *testing.T) {
	const (
		rich   int64 = 1000000021 // деньги и рефералка
		empty  int64 = 1000000022 // пусто, рефералки нет
		refOnl int64 = 1000000023 // всё потратил, но зарабатывал
	)
	topUpOff := model.WalletConfig{Init: true, TopUp: false}
	topUpOn := model.WalletConfig{Init: true, TopUp: true}
	p2pOn := model.P2PConfig{Enabled: true, OpenForAll: true, Cards: []string{"CARD-1"}}
	noAccess := model.PayAccessConfig{}
	webOnly := model.PayAccessConfig{TelegramOff: []string{model.PayMethodP2P}}

	cases := []struct {
		name   string
		wallet model.WalletConfig
		p2p    model.P2PConfig
		access model.PayAccessConfig
		id     int64
		want   []string
		not    []string
	}{
		{"деньги и рефералка", topUpOff, model.P2PConfig{}, noAccess, rich,
			[]string{"💰 Баланс: <b>1250.50 ₽</b>", "🤝 Заработано по рефералке на баланс: 300 ₽"}, nil},
		{"пусто, пополнение выключено", topUpOff, model.P2PConfig{}, noAccess, empty,
			nil, []string{"Баланс", "рефералке"}},
		// Пополнение включено, но ни одного способа нет — для человека
		// кошелька тоже нет, значит и в карточке строка лишняя.
		{"пусто, пополнение без способов", topUpOn, model.P2PConfig{}, noAccess, empty,
			nil, []string{"Баланс"}},
		{"пусто, пополнение открыто", topUpOn, p2pOn, noAccess, empty,
			[]string{"💰 Баланс: <b>0 ₽</b>"}, []string{"рефералке"}},
		{"пусто, пополнение только на сайте", topUpOn, p2pOn, webOnly, empty,
			[]string{"💰 Баланс: <b>0 ₽</b>"}, nil},
		{"ноль, но рефералка была", topUpOff, model.P2PConfig{}, noAccess, refOnl,
			[]string{"🤝 Заработано по рефералке на баланс: 50 ₽"}, []string{"Баланс"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, fm, fs := newTestApp(t)
			a.store = fs
			a.botCfg = &model.BotConfig{Installed: true, Language: "ru", Wallet: c.wallet, P2P: c.p2p, PayAccess: c.access}
			if len(c.access.TelegramOff) > 0 && (a.topUpOpen(false) || !a.topUpOpen(true)) {
				t.Fatal("пополнение должно быть открыто только на сайте")
			}
			ctx := context.Background()
			for _, id := range []int64{rich, empty, refOnl} {
				_ = fs.UpsertUser(ctx, id)
			}
			fs.users[rich].Balance, fs.users[rich].RefEarned = 125050, 30000
			fs.users[refOnl].RefEarned = 5000

			before := len(fm.texts)
			a.handleCallback(ctx, cb(100, "usr:view:"+itoa(int(c.id))))
			card := strings.Join(fm.texts[before:], "\n")
			if !strings.Contains(card, "👤") {
				t.Fatalf("карточка не открылась:\n%s", card)
			}
			for _, w := range c.want {
				if !strings.Contains(card, w) {
					t.Fatalf("нет строки %q в карточке:\n%s", w, card)
				}
			}
			for _, n := range c.not {
				if strings.Contains(card, n) {
					t.Fatalf("лишнее %q в карточке:\n%s", n, card)
				}
			}
		})
	}
}

// Отрицательная сумма печатается со знаком один раз, а не «-1.-50».
func TestKopecksToRub_Negative(t *testing.T) {
	cases := map[int64]string{
		-15050:        "-150.50",
		-15000:        "-150",
		-50:           "-0.50",
		-1:            "-0.01",
		0:             "0",
		7:             "0.07",
		math.MinInt64: "-92233720368547758.08",
		math.MaxInt64: "92233720368547758.07",
	}
	for k, want := range cases {
		if got := kopecksToRub(k); got != want {
			t.Fatalf("kopecksToRub(%d) = %q, want %q", k, got, want)
		}
	}
}
