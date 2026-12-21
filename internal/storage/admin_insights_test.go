package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestAdminInsightReads(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		b := st.(interface {
			ListPaymentsWhere(context.Context, int64, string, string, int, int) ([]model.Payment, int, error)
			ListAdminAuditWhere(context.Context, model.AdminAuditFilter, int, int) ([]model.AdminAuditEntry, int, error)
			ListReferrals(context.Context, int64, int, int) ([]model.ReferralRow, int, error)
			PromoRedemptionsOf(context.Context, int64, int) ([]model.AdminUserPromo, error)
			InviteUseOf(context.Context, int64) (*model.InviteUse, error)
			InvitedUserIDs(context.Context) (map[int64]bool, error)
			PaymentsByStatus(context.Context, string) ([]model.Payment, error)
			AddGraceOutcome(context.Context, model.GraceOutcome) error
			GraceOutcomes(context.Context) ([]model.GraceOutcome, error)
		})
		for id := int64(1); id <= 4; id++ {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		for _, p := range []model.Payment{
			{TelegramID: 2, Method: model.PayMethodYooKassa, Months: 1, Amount: "100", Status: model.PaymentPaid},
			{TelegramID: 2, Method: model.PayMethodStars, Months: 1, Amount: "50 ⭐", Status: model.PaymentRefunded},
			{TelegramID: 3, Method: model.PayMethodGrant, Months: 1, Status: model.PaymentPaid},
		} {
			if err := st.AddPayment(ctx, &p); err != nil {
				t.Fatal(err)
			}
		}
		if items, total, err := b.ListPaymentsWhere(ctx, 0, model.PaymentPaid, "", 10, 0); err != nil || total != 2 || len(items) != 2 {
			t.Fatalf("paid: %d %d %v", len(items), total, err)
		}
		if items, total, err := b.ListPaymentsWhere(ctx, 2, "", model.PayMethodStars, 10, 0); err != nil || total != 1 || items[0].Status != model.PaymentRefunded {
			t.Fatalf("user+method: %+v %d %v", items, total, err)
		}
		if items, err := b.PaymentsByStatus(ctx, model.PaymentRefunded); err != nil || len(items) != 1 {
			t.Fatalf("refunded: %+v %v", items, err)
		}

		// Журнал: действие над пользователем 2, действие с тем же номером, но
		// не над пользователем, и действие другого админа в Telegram.
		for _, e := range []struct {
			actor          int64
			source, action string
			target         string
		}{{10, "web", "POST /api/admin/users/{id}/extend", "2"}, {10, "web", "POST /api/admin/payments/{id}/resend-receipt", "2"}, {11, "telegram", "usr:blockbot", "2"}} {
			if err := st.AddAdminAudit(ctx, e.actor, e.source, e.action, e.target, 200); err != nil {
				t.Fatal(err)
			}
		}
		audit := func(f model.AdminAuditFilter) int {
			_, total, err := b.ListAdminAuditWhere(ctx, f, 20, 0)
			if err != nil {
				t.Fatal(err)
			}
			return total
		}
		if n := audit(model.AdminAuditFilter{UserID: 2}); n != 2 {
			t.Fatalf("by user: %d", n)
		}
		if n := audit(model.AdminAuditFilter{Source: "telegram"}); n != 1 {
			t.Fatalf("by source: %d", n)
		}
		if n := audit(model.AdminAuditFilter{ActorID: 10, From: "2000-01-01T00:00:00Z", To: "2999-12-31T00:00:00Z"}); n != 2 {
			t.Fatalf("by actor and dates: %d", n)
		}
		if n := audit(model.AdminAuditFilter{To: "2000-01-01T00:00:00Z"}); n != 0 {
			t.Fatalf("before: %d", n)
		}
		if n := audit(model.AdminAuditFilter{From: "2999-01-01T00:00:00Z"}); n != 0 {
			t.Fatalf("after: %d", n)
		}

		for _, id := range []int64{2, 3} {
			if err := st.SetReferredBy(ctx, id, 1); err != nil {
				t.Fatal(err)
			}
		}
		refs, total, err := b.ListReferrals(ctx, 1, 10, 0)
		if err != nil || total != 2 || len(refs) != 2 {
			t.Fatalf("referrals: %+v %d %v", refs, total, err)
		}
		paid := map[int64]bool{}
		for _, r := range refs {
			paid[r.TelegramID] = r.Paid
		}
		// Выдача админом — не оплата.
		if !paid[2] || paid[3] {
			t.Fatalf("paid: %v", paid)
		}

		if err := st.CreatePromo(ctx, &model.PromoCode{Code: "SALE", Kind: "days", Value: 3}); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.RedeemPromo(ctx, "SALE", 4, model.PromoSourceBot); err != nil || !ok {
			t.Fatalf("redeem: %v %v", ok, err)
		}
		if promos, err := b.PromoRedemptionsOf(ctx, 4, 10); err != nil || len(promos) != 1 || promos[0].Code != "SALE" || promos[0].Source != model.PromoSourceBot {
			t.Fatalf("promos: %+v %v", promos, err)
		}

		if err := st.CreateInvite(ctx, &model.Invite{Code: "777", MaxUses: 0, Note: "Саша"}); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.RedeemInvite(ctx, "777", 4); err != nil || !ok {
			t.Fatalf("invite: %v %v", ok, err)
		}
		if use, err := b.InviteUseOf(ctx, 4); err != nil || use == nil || use.Code != "777" {
			t.Fatalf("invite use: %+v %v", use, err)
		}
		if use, err := b.InviteUseOf(ctx, 3); err != nil || use != nil {
			t.Fatalf("no invite: %+v %v", use, err)
		}
		if ids, err := b.InvitedUserIDs(ctx); err != nil || !ids[4] || len(ids) != 1 {
			t.Fatalf("invited: %v %v", ids, err)
		}
		if list, err := st.ListInvites(ctx); err != nil || len(list) != 1 || list[0].Note != "Саша" {
			t.Fatalf("note: %+v %v", list, err)
		}

		g := model.GraceOutcome{TelegramID: 2, StartedAt: "2026-12-01T00:00:00Z", EndedAt: "2026-12-05T00:00:00Z", Outcome: model.GraceExpired}
		for range 2 {
			if err := b.AddGraceOutcome(ctx, g); err != nil {
				t.Fatal(err)
			}
		}
		if list, err := b.GraceOutcomes(ctx); err != nil || len(list) != 1 || list[0] != g {
			t.Fatalf("grace log: %+v %v", list, err)
		}
	})
}
