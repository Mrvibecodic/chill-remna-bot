package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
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
	for _, p := range sales {
		purchase := payKindOf(p.Payment) != payKindTopUp
		first := purchase && !bought[p.TelegramID]
		if purchase {
			bought[p.TelegramID] = true
		}
		amount, rub := parseAmountRubOnly(p.Amount)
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
	err = eachUser(ctx, st, "", func(u *model.User) {
		at, ok := parseStamp(u.CreatedAt)
		switch {
		case !ok || at.Before(prevStart) || !at.Before(end):
		case at.Before(start):
			out.Previous.Registered++
		default:
			out.Registered++
		}
	})
	return out, err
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
