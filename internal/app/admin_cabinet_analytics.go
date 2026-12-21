package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// analyticsMaxDays — самый длинный период отчёта.
const analyticsMaxDays = 3660

// AdminWebAnalyticsPeriod — отчёт за период: выручка по дням, сравнение с
// таким же периодом перед ним, новые клиенты и повторные покупки, тарифы.
// Даты включительно, по Москве.
func (a *App) AdminWebAnalyticsPeriod(ctx context.Context, from, to string) (model.AdminWebAnalyticsPeriod, error) {
	var out model.AdminWebAnalyticsPeriod
	start, err := time.ParseInLocation(time.DateOnly, from, displayTZ)
	if err != nil || start.Format(time.DateOnly) != from {
		return out, errors.New("invalid start date")
	}
	last, err := time.ParseInLocation(time.DateOnly, to, displayTZ)
	if err != nil || last.Format(time.DateOnly) != to || last.Before(start) {
		return out, errors.New("invalid end date")
	}
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	out.From, out.To = from, to
	index := map[string]int{}
	for day := start; !day.After(last); day = day.AddDate(0, 0, 1) {
		if len(out.Days) == analyticsMaxDays {
			return model.AdminWebAnalyticsPeriod{}, errors.New("period too long")
		}
		index[day.Format(time.DateOnly)] = len(out.Days)
		out.Days = append(out.Days, model.AdminAnalyticsDay{Date: day.Format(time.DateOnly)})
	}
	end, prevStart := last.AddDate(0, 0, 1), start.AddDate(0, 0, -len(out.Days))

	payments, err := st.PaidPayments(ctx)
	if err != nil {
		return out, err
	}
	sales := make([]datedPayment, 0, len(payments))
	for i := range payments {
		at, ok := payStamp(payments[i].CreatedAt)
		if !ok {
			out.InvalidDates++
			continue
		}
		sales = append(sales, datedPayment{&payments[i], at})
	}
	// Первая покупка человека — новый клиент, остальные — повторные: для этого
	// оплаты нужны по порядку и с самого начала.
	slices.SortStableFunc(sales, func(x, y datedPayment) int { return x.at.Compare(y.at) })
	var payers, prevPayers, bought = map[int64]bool{}, map[int64]bool{}, map[int64]bool{}
	plans := map[string]*model.AdminAnalyticsPlan{}
	names := map[string]string{}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	methods := map[string]*model.AdminAnalyticsMethod{}
	other := map[string]*model.AdminAnalyticsCurrency{}
	// lastBuy — последняя покупка человека (оплаты идут по порядку), firsts —
	// новые клиенты периода.
	lastBuy := map[int64]time.Time{}
	var firsts []int64
	for _, p := range sales {
		purchase := payKindOf(p.Payment) != payKindTopUp
		first := purchase && !bought[p.TelegramID]
		if purchase {
			bought[p.TelegramID] = true
			lastBuy[p.TelegramID] = p.at
		}
		amount, rub := parseAmountRubOnly(p.Amount)
		foreign, currency, isForeign := amountCurrency(p.Amount)
		isForeign = isForeign && !rub
		if !rub {
			amount = 0
		}
		// Оплата с баланса — не новые деньги: они пришли пополнением.
		revenue := amount
		if p.Method == model.PayMethodBalance {
			revenue = 0
		}
		if !p.at.Before(prevStart) && p.at.Before(start) {
			out.Previous.Payments++
			out.Previous.Revenue += revenue
			prevPayers[p.TelegramID] = true
			out.Previous.AddPurchase(purchase, first)
		}
		if p.at.Before(start) || !p.at.Before(end) {
			continue
		}
		out.Payments++
		out.Revenue += revenue
		payers[p.TelegramID] = true
		out.AddPurchase(purchase, first)
		if first {
			firsts = append(firsts, p.TelegramID)
		}
		m := methods[p.Method]
		if m == nil {
			m = &model.AdminAnalyticsMethod{Method: p.Method}
			methods[p.Method] = m
		}
		m.Payments++
		m.Amount += revenue
		if isForeign {
			c := other[currency]
			if c == nil {
				c = &model.AdminAnalyticsCurrency{Currency: currency}
				other[currency] = c
			}
			c.Payments++
			c.Amount += foreign
		}
		day := &out.Days[index[p.at.Format(time.DateOnly)]]
		day.Payments++
		day.Revenue += revenue
		if purchase {
			name := a.payPlanName(ctx, lang, p.Snapshot, names)
			plan := plans[name]
			if plan == nil {
				plan = &model.AdminAnalyticsPlan{Name: name}
				plans[name] = plan
			}
			plan.Sales++
			plan.Amount += amount
		}
	}
	out.Payers, out.Previous.Payers = len(payers), len(prevPayers)
	out.Plans = make([]model.AdminAnalyticsPlan, 0, len(plans))
	for _, plan := range plans {
		out.Plans = append(out.Plans, *plan)
	}
	slices.SortFunc(out.Plans, func(x, y model.AdminAnalyticsPlan) int {
		return cmp.Or(cmp.Compare(y.Amount, x.Amount), cmp.Compare(y.Sales, x.Sales), cmp.Compare(x.Name, y.Name))
	})
	out.Methods = make([]model.AdminAnalyticsMethod, 0, len(methods))
	for _, m := range methods {
		out.Methods = append(out.Methods, *m)
	}
	slices.SortFunc(out.Methods, func(x, y model.AdminAnalyticsMethod) int {
		return cmp.Or(cmp.Compare(y.Amount, x.Amount), cmp.Compare(y.Payments, x.Payments), cmp.Compare(x.Method, y.Method))
	})
	out.Other = make([]model.AdminAnalyticsCurrency, 0, len(other))
	for _, c := range other {
		out.Other = append(out.Other, *c)
	}
	slices.SortFunc(out.Other, func(x, y model.AdminAnalyticsCurrency) int { return cmp.Compare(x.Currency, y.Currency) })
	if r, ok := storeAs[interface {
		PaymentsByStatus(context.Context, string) ([]model.Payment, error)
	}](st); ok {
		refunded, err := r.PaymentsByStatus(ctx, model.PaymentRefunded)
		if err != nil {
			return out, err
		}
		for i := range refunded {
			if at, ok := payStamp(refunded[i].CreatedAt); ok && !at.Before(start) && at.Before(end) {
				out.Refunds++
				if v, rub := parseAmountRubOnly(refunded[i].Amount); rub {
					out.RefundsRub += v
				}
			}
		}
	}
	invited := map[int64]bool{}
	if r, ok := storeAs[interface {
		InvitedUserIDs(context.Context) (map[int64]bool, error)
	}](st); ok {
		if invited, err = r.InvitedUserIDs(ctx); err != nil {
			return out, err
		}
	}
	graces, err := st.ListGraces(ctx)
	if err != nil {
		return out, err
	}
	inGrace := map[int64]bool{}
	for i := range graces {
		if graces[i].Active() {
			inGrace[graces[i].TelegramID] = true
		}
	}
	newClient := map[int64]bool{}
	for _, id := range firsts {
		newClient[id] = true
	}
	now := time.Now()
	err = eachUser(ctx, st, "", func(u *model.User) {
		at, ok := parseStamp(u.CreatedAt)
		switch {
		case !ok || at.Before(prevStart) || !at.Before(end):
		case at.Before(start):
			out.Previous.Registered++
		default:
			out.Registered++
		}
		if newClient[u.TelegramID] {
			switch {
			case u.ReferredBy != 0:
				out.SourceRef++
			case invited[u.TelegramID]:
				out.SourceInvite++
			default:
				out.SourceSelf++
			}
		}
		// Срок кончился в периоде и до сих пор не продлён.
		if exp, ok := parseStamp(u.SubExpireAt); ok && !exp.Before(start) && exp.Before(end) && exp.Before(now) &&
			u.NotifyKind != "trial" && !u.Blocked && !inGrace[u.TelegramID] {
			out.Churned++
		}
		if trial, ok := parseStamp(u.TrialUsedAt); ok && !trial.Before(start) && trial.Before(end) {
			out.Trials++
			if last, ok := lastBuy[u.TelegramID]; ok && last.After(trial) {
				out.TrialsPaid++
			}
		}
	})
	return out, err
}

// amountCurrency — число и подпись валюты из суммы платежа («100 ⭐», «5 EUR»).
func amountCurrency(s string) (float64, string, bool) {
	f := strings.Fields(strings.TrimSpace(s))
	if len(f) < 2 {
		return 0, "", false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(f[0], ",", "."), 64)
	if err != nil {
		return 0, "", false
	}
	return v, strings.Join(f[1:], " "), true
}

// datedPayment — платёж с разобранным временем.
type datedPayment struct {
	*model.Payment
	at time.Time
}

func (a *App) AdminWebAnalytics(ctx context.Context) (model.AdminWebAnalytics, error) {
	out := model.AdminWebAnalytics{Methods: map[string]int{}}
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	pays, err := st.PaidPayments(ctx)
	if err != nil {
		return out, err
	}
	ids, err := st.AllUserIDs(ctx)
	if err != nil {
		return out, err
	}
	out.PopularMonths, out.PopularCount, err = st.MostPopularPlan(ctx)
	if err != nil {
		return out, err
	}
	now := time.Now().UTC()
	day := dayStartFor(now)
	d7 := now.AddDate(0, 0, -7)
	d30 := now.AddDate(0, 0, -30)
	payers := map[int64]bool{}
	for _, p := range pays {
		amt, rub := parseAmountRubOnly(p.Amount)
		if !rub || p.Method == model.PayMethodBalance {
			amt = 0
		}
		out.Total += amt
		out.Methods[p.Method]++
		payers[p.TelegramID] = true
		if t, err := time.Parse(time.RFC3339, p.CreatedAt); err == nil {
			if t.After(day) {
				out.Today += amt
				out.PaymentsToday++
			}
			if t.After(d7) {
				out.Days7 += amt
				out.Payments7++
			}
			if t.After(d30) {
				out.Days30 += amt
				out.Payments30++
			}
		}
	}
	out.Payments = len(pays)
	out.Payers = len(payers)
	out.Users = len(ids)
	if out.Users > 0 {
		out.Conversion = float64(out.Payers) / float64(out.Users) * 100
	}
	return out, nil
}
