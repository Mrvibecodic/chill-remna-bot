package app

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

// promoEditStore переписывает условия кода прямо перед первым закреплением —
// как админ, сохранивший правку между чтением кода и его закреплением.
type promoEditStore struct {
	*fakeStore
	edit *model.PromoCode
}

func (s *promoEditStore) RedeemPromo(ctx context.Context, code string, id int64, source string) (bool, error) {
	if s.edit != nil {
		_ = s.fakeStore.CreatePromo(ctx, s.edit)
		s.edit = nil
	}
	return s.fakeStore.RedeemPromo(ctx, code, id, source)
}

// Активация начисляет условия, действующие на момент закрепления, а не
// прочитанные до правки кода.
func TestPromoRedeemUsesTermsAtReservation(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	const uid int64 = 555
	_ = fs.UpsertUser(ctx, uid)
	_ = fs.CreatePromo(ctx, &model.PromoCode{Code: "SALE", Kind: model.PromoKindBalance, Value: 500})
	a.store = &promoEditStore{fakeStore: fs, edit: &model.PromoCode{Code: "SALE", Kind: model.PromoKindBalance, Value: 50}}

	if _, ok := a.redeemPromo(ctx, uid, "sale", model.PromoSourceBot); !ok {
		t.Fatal("активация не прошла")
	}
	if u, _ := fs.GetUser(ctx, uid); u == nil || u.Balance != 50*100 {
		t.Fatalf("начислено по старым условиям: %+v", u)
	}
	if p, _ := fs.GetPromo(ctx, "SALE"); p == nil || p.Used != 1 {
		t.Fatalf("счётчик активаций: %+v", p)
	}

	// Код исчерпали правкой лимита — активация не проходит и не начисляет.
	const other int64 = 556
	_ = fs.UpsertUser(ctx, other)
	a.store = &promoEditStore{fakeStore: fs, edit: &model.PromoCode{Code: "SALE", Kind: model.PromoKindBalance, Value: 50, MaxUses: 1, Used: 1}}
	if _, ok := a.redeemPromo(ctx, other, "SALE", model.PromoSourceBot); ok {
		t.Fatal("активация прошла сверх нового лимита")
	}
	if u, _ := fs.GetUser(ctx, other); u != nil && u.Balance != 0 {
		t.Fatalf("начислено сверх лимита: %d", u.Balance)
	}
}
