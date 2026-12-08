package app

import (
	"context"
	"errors"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebAnalyticsPeriod(ctx context.Context, from, to string) (model.AdminWebAnalyticsPeriod, error) {
	var out model.AdminWebAnalyticsPeriod
	start, err := time.ParseInLocation("2006-01-02", from, displayTZ)
	if err != nil || start.Format("2006-01-02") != from {
		return out, errors.New("invalid start date")
	}
	end, err := time.ParseInLocation("2006-01-02", to, displayTZ)
	if err != nil || end.Format("2006-01-02") != to || end.Before(start) {
		return out, errors.New("invalid end date")
	}
	end = end.AddDate(0, 0, 1)
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	payments, err := st.PaidPayments(ctx)
	if err != nil {
		return out, err
	}
	out.From, out.To = from, to
	payers := map[int64]bool{}
	for _, p := range payments {
		at, err := time.Parse(time.RFC3339, p.CreatedAt)
		if err != nil {
			out.InvalidDates++
			continue
		}
		if at.Before(start) || !at.Before(end) {
			continue
		}
		out.Payments++
		payers[p.TelegramID] = true
		amount, rub := parseAmountRubOnly(p.Amount)
		if rub && p.Method != model.PayMethodBalance {
			out.Revenue += amount
		}
	}
	out.Payers = len(payers)
	return out, nil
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
