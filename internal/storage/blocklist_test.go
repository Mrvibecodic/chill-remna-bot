package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

// Список блокировок: новые добавляются, действующие клиенты остаются
// нетронутыми, вход по списку блокирует, разблокировка убирает из списка.
func TestBlocklist(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if err := st.UpsertUser(ctx, 10); err != nil {
			t.Fatal(err)
		}
		if err := st.SetBlocked(ctx, 11, true); err != nil {
			t.Fatal(err)
		}
		entries := []model.BlocklistEntry{{TelegramID: 10, Reason: "Скам"}, {TelegramID: 11, Reason: "Шаринг"}, {TelegramID: 12, Reason: "Абуз"}, {TelegramID: 12}}
		for id := int64(1000); id < 1000+2*blocklistBatch; id++ {
			entries = append(entries, model.BlocklistEntry{TelegramID: id})
		}
		res, err := st.ImportBlocklist(ctx, entries)
		if err != nil {
			t.Fatal(err)
		}
		if res.Added != 1+2*blocklistBatch || res.Known != 1 || len(res.Registered) != 1 || res.Registered[0] != 10 {
			t.Fatalf("итог загрузки: %+v", res)
		}
		if n, err := st.CountBlocklist(ctx); err != nil || n != 2+2*blocklistBatch {
			t.Fatalf("в списке %d, %v", n, err)
		}
		if reason, listed, err := st.BlocklistReason(ctx, 12); err != nil || !listed || reason != "Абуз" {
			t.Fatalf("причина %q, %v, %v", reason, listed, err)
		}
		if _, listed, _ := st.BlocklistReason(ctx, 10); listed {
			t.Fatal("действующий клиент попал в список")
		}

		// Повтор без причины прежнюю не стирает, с новой — обновляет.
		res, err = st.ImportBlocklist(ctx, []model.BlocklistEntry{{TelegramID: 12}, {TelegramID: 1000, Reason: "Скам"}})
		if err != nil || res.Added != 0 || res.Known != 2 {
			t.Fatalf("повторная загрузка: %+v, %v", res, err)
		}
		if reason, _, _ := st.BlocklistReason(ctx, 12); reason != "Абуз" {
			t.Fatalf("причина стёрлась: %q", reason)
		}
		if reason, _, _ := st.BlocklistReason(ctx, 1000); reason != "Скам" {
			t.Fatalf("причина не обновилась: %q", reason)
		}

		for _, id := range []int64{12, 77} {
			if err := st.ApplyBlocklist(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if u, _ := st.GetUser(ctx, 12); u == nil || !u.Blocked || u.CreatedAt == "" {
			t.Fatalf("человек из списка не заблокирован: %+v", u)
		}
		if u, _ := st.GetUser(ctx, 77); u != nil {
			t.Fatalf("заблокирован тот, кого нет в списке: %+v", u)
		}

		if err := st.SetBlocked(ctx, 12, false); err != nil {
			t.Fatal(err)
		}
		if err := st.ApplyBlocklist(ctx, 12); err != nil {
			t.Fatal(err)
		}
		if u, _ := st.GetUser(ctx, 12); u.Blocked {
			t.Fatal("разблокированный снова заблокирован списком")
		}
		if res, _ := st.ImportBlocklist(ctx, []model.BlocklistEntry{{TelegramID: 12}}); len(res.Registered) != 1 {
			t.Fatalf("повторная загрузка блокирует разблокированного: %+v", res)
		}

		if n, err := st.ClearBlocklist(ctx); err != nil || n != 1+2*blocklistBatch {
			t.Fatalf("очистка: %d, %v", n, err)
		}
		if u, _ := st.GetUser(ctx, 11); !u.Blocked {
			t.Fatal("очистка списка сняла блокировку")
		}
	})
}
