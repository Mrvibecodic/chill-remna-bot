package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestReferralTop(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for id := int64(1); id <= 9; id++ {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		// 1 пригласил 3, 4, 5; 2 пригласил 6, 7; у 8 приглашённых нет, но есть заработок.
		for invitee, ref := range map[int64]int64{3: 1, 4: 1, 5: 1, 6: 2, 7: 2} {
			if err := st.SetReferredBy(ctx, invitee, ref); err != nil {
				t.Fatal(err)
			}
		}
		pay := func(id int64, method string) {
			if err := st.AddPayment(ctx, &model.Payment{TelegramID: id, Method: method, Months: 1, Amount: "100", Status: model.PaymentPaid}); err != nil {
				t.Fatal(err)
			}
		}
		pay(3, model.PayMethodYooKassa)
		pay(3, model.PayMethodYooKassa) // второй платёж того же человека не считается
		pay(4, model.PayMethodGrant)    // выдача админом — не оплата
		pay(5, model.PayMethodTrial)
		pay(6, model.PayMethodBalance)
		pay(7, model.PayMethodStars)
		if err := st.AddPayment(ctx, &model.Payment{TelegramID: 7, Method: model.PayMethodStars, Months: 1, Status: model.PaymentRejected}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddRefEarned(ctx, 1, 1000); err != nil {
			t.Fatal(err)
		}
		if err := st.AddRefEarned(ctx, 8, 5000); err != nil {
			t.Fatal(err)
		}
		ids := func(order string) []int64 {
			rows, err := st.ReferralTop(ctx, order, 10)
			if err != nil {
				t.Fatal(err)
			}
			var out []int64
			for _, r := range rows {
				out = append(out, r.TelegramID)
			}
			return out
		}
		eq := func(order string, want ...int64) {
			got := ids(order)
			if len(got) != len(want) {
				t.Fatalf("%s: %v, want %v", order, got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("%s: %v, want %v", order, got, want)
				}
			}
		}
		eq(model.ReferralTopInvited, 1, 2, 8)
		eq(model.ReferralTopPaid, 2, 1, 8)
		eq(model.ReferralTopEarned, 8, 1, 2)
		rows, _ := st.ReferralTop(ctx, model.ReferralTopInvited, 1)
		if len(rows) != 1 || rows[0] != (model.ReferralTopRow{TelegramID: 1, Invited: 3, Paid: 1, Earned: 1000}) {
			t.Fatalf("строка: %+v", rows)
		}
	})
}
