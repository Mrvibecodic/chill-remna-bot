package model

// AdminAnalyticsTotals — итоги периода. Выручка — в рублях и без оплат с
// баланса: эти деньги уже посчитаны пополнением.
type AdminAnalyticsTotals struct {
	Payments int     `json:"payments"`
	Payers   int     `json:"payers"`
	Revenue  float64 `json:"revenue_rub"`
	// NewClients — купившие впервые, Repeat — остальные покупки (продления,
	// смена тарифа, пакеты), Registered — новые пользователи бота.
	NewClients int `json:"new_clients"`
	Repeat     int `json:"repeat"`
	Registered int `json:"registered"`
}

// AddPurchase учитывает платёж среди покупок; пополнение баланса — не покупка.
func (t *AdminAnalyticsTotals) AddPurchase(purchase, first bool) {
	switch {
	case first:
		t.NewClients++
	case purchase:
		t.Repeat++
	}
}

type AdminAnalyticsDay struct {
	Date     string  `json:"date"`
	Revenue  float64 `json:"revenue_rub"`
	Payments int     `json:"payments"`
}

// AdminAnalyticsPlan — продажи тарифа, вместе с покупками с баланса. Пустое
// имя — тариф в платеже не записан.
type AdminAnalyticsPlan struct {
	Name   string  `json:"name"`
	Sales  int     `json:"sales"`
	Amount float64 `json:"amount_rub"`
}

// AdminWebAnalyticsPeriod — отчёт за период и итоги такого же периода до него.
type AdminWebAnalyticsPeriod struct {
	AdminAnalyticsTotals
	From         string               `json:"from"`
	To           string               `json:"to"`
	Previous     AdminAnalyticsTotals `json:"previous"`
	Days         []AdminAnalyticsDay  `json:"days"`
	Plans        []AdminAnalyticsPlan `json:"plans"`
	InvalidDates int                  `json:"invalid_dates"`
	AdminAnalyticsExtra
}
