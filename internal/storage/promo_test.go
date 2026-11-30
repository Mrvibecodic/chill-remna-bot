package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestPromoRedeemLimits(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	if err := st.CreatePromo(ctx, &model.PromoCode{Code: "ONE", Kind: model.PromoKindBalance, Value: 50, MaxUses: 1}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RedeemPromo(ctx, "ONE", 1, ""); err != nil || !ok {
		t.Fatalf("первая активация: ok=%v err=%v", ok, err)
	}
	if ok, err := st.RedeemPromo(ctx, "ONE", 1, ""); err != nil || ok {
		t.Fatalf("повтор тем же юзером: ok=%v err=%v", ok, err)
	}
	if ok, err := st.RedeemPromo(ctx, "ONE", 2, ""); err != nil || ok {
		t.Fatalf("сверх лимита: ok=%v err=%v", ok, err)
	}
	if done, _ := st.PromoRedeemedBy(ctx, "ONE", 2); done {
		t.Fatal("отклонённая активация не должна закрепляться")
	}
	if p, _ := st.GetPromo(ctx, "ONE"); p == nil || p.Used != 1 {
		t.Fatalf("used=%v", p)
	}

	if err := st.ReleasePromo(ctx, "ONE", 1); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.GetPromo(ctx, "ONE"); p == nil || p.Used != 0 {
		t.Fatalf("после отката used=%v", p)
	}
	if done, _ := st.PromoRedeemedBy(ctx, "ONE", 1); done {
		t.Fatal("после отката закрепление должно сниматься")
	}
	if ok, err := st.RedeemPromo(ctx, "ONE", 1, ""); err != nil || !ok {
		t.Fatalf("после отката код снова доступен: ok=%v err=%v", ok, err)
	}
}

func TestPromoUnlimitedUses(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	if err := st.CreatePromo(ctx, &model.PromoCode{Code: "FREE", Kind: model.PromoKindDays, Value: 7}); err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 3; id++ {
		if ok, err := st.RedeemPromo(ctx, "FREE", id, ""); err != nil || !ok {
			t.Fatalf("без лимита активация %d: ok=%v err=%v", id, ok, err)
		}
	}
	if p, _ := st.GetPromo(ctx, "FREE"); p == nil || p.Used != 3 {
		t.Fatalf("used=%v", p)
	}
}

// Отключённый код не закрепляется ни за кем; включённый обратно — работает.
// Повторное создание кода с тем же именем включает его.
func TestPromoDisabled(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	if err := st.CreatePromo(ctx, &model.PromoCode{Code: "OFF", Kind: model.PromoKindBalance, Value: 10}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPromoDisabled(ctx, "OFF", true); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.GetPromo(ctx, "OFF"); p == nil || !p.Disabled {
		t.Fatalf("GetPromo: %+v", p)
	}
	if list, _ := st.ListPromos(ctx); len(list) != 1 || !list[0].Disabled {
		t.Fatalf("ListPromos: %+v", list)
	}
	if ok, err := st.RedeemPromo(ctx, "OFF", 1, model.PromoSourceBot); err != nil || ok {
		t.Fatalf("отключённый код закрепился: ok=%v err=%v", ok, err)
	}
	if done, _ := st.PromoRedeemedBy(ctx, "OFF", 1); done {
		t.Fatal("отказ оставил запись об активации")
	}
	if err := st.SetPromoDisabled(ctx, "OFF", false); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RedeemPromo(ctx, "OFF", 1, model.PromoSourceBot); err != nil || !ok {
		t.Fatalf("включённый код: ok=%v err=%v", ok, err)
	}

	_ = st.SetPromoDisabled(ctx, "OFF", true)
	if err := st.CreatePromo(ctx, &model.PromoCode{Code: "OFF", Kind: model.PromoKindBalance, Value: 20}); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.GetPromo(ctx, "OFF"); p == nil || p.Disabled || p.Used != 1 {
		t.Fatalf("пересоздание: %+v", p)
	}
}

// История активаций: кто, когда и где, новые первыми, постранично; место
// переживает переезд базы.
func TestPromoRedemptionsList(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	_ = st.CreatePromo(ctx, &model.PromoCode{Code: "LIST", Kind: model.PromoKindBalance, Value: 10})
	srcs := []string{model.PromoSourceBot, model.PromoSourceMiniApp, model.PromoSourceWeb}
	for i, src := range srcs {
		if ok, err := st.RedeemPromo(ctx, "LIST", int64(i+1), src); err != nil || !ok {
			t.Fatalf("активация %d: ok=%v err=%v", i, ok, err)
		}
	}
	if _, total, err := st.PromoRedemptions(ctx, "LIST", 0, 0); err != nil || total != 3 {
		t.Fatalf("число: %d %v", total, err)
	}
	list, total, err := st.PromoRedemptions(ctx, "LIST", 2, 0)
	if err != nil || total != 3 || len(list) != 2 {
		t.Fatalf("страница 1: %+v total=%d err=%v", list, total, err)
	}
	rest, _, _ := st.PromoRedemptions(ctx, "LIST", 2, 2)
	all := append(list, rest...)
	got := map[int64]string{}
	for _, r := range all {
		if r.CreatedAt == "" {
			t.Fatalf("нет времени: %+v", r)
		}
		got[r.TelegramID] = r.Source
	}
	for i, src := range srcs {
		if got[int64(i+1)] != src {
			t.Fatalf("место %d: %q, ждали %q", i+1, got[int64(i+1)], src)
		}
	}
	if other, n, _ := st.PromoRedemptions(ctx, "NONE", 10, 0); n != 0 || len(other) != 0 {
		t.Fatalf("чужой код: %+v", other)
	}

	_ = st.SetPromoDisabled(ctx, "LIST", true)
	snap, err := st.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dst := openSQLiteTest(t)
	if err := dst.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if p, _ := dst.GetPromo(ctx, "LIST"); p == nil || !p.Disabled {
		t.Fatalf("после переезда код включился: %+v", p)
	}
	moved, _, _ := dst.PromoRedemptions(ctx, "LIST", 10, 0)
	for _, r := range moved {
		if r.Source != got[r.TelegramID] {
			t.Fatalf("после переезда место потеряно: %+v", r)
		}
	}
	if len(moved) != 3 {
		t.Fatalf("после переезда активаций %d", len(moved))
	}
}
