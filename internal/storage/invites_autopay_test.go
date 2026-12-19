package storage

import (
	"context"
	"testing"
	"time"

	"remnabot/internal/model"
)

// UseInvite должен быть атомарным «счётчиком с проверками»: не пускать сверх
// лимита, мимо срока и после отзыва.
func TestInvites(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()

		if err := st.CreateInvite(ctx, &model.Invite{Code: "two", MaxUses: 2}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			ok, err := st.UseInvite(ctx, "two", int64(1000000001+i), false)
			if err != nil || !ok {
				t.Fatalf("активация %d: ok=%v err=%v", i+1, ok, err)
			}
		}
		if ok, _ := st.UseInvite(ctx, "two", 1000000009, false); ok {
			t.Fatal("третья активация сверх лимита не должна проходить")
		}
		inv, err := st.GetInvite(ctx, "two")
		if err != nil || inv == nil || inv.Used != 2 {
			t.Fatalf("счётчик активаций: %+v err=%v", inv, err)
		}

		past := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
		_ = st.CreateInvite(ctx, &model.Invite{Code: "old", MaxUses: 0, ExpiresAt: past})
		if ok, _ := st.UseInvite(ctx, "old", 1000000001, false); ok {
			t.Fatal("просроченное приглашение не должно активироваться")
		}

		_ = st.CreateInvite(ctx, &model.Invite{Code: "rev", MaxUses: 0})
		if err := st.RevokeInvite(ctx, "rev"); err != nil {
			t.Fatal(err)
		}
		if ok, _ := st.UseInvite(ctx, "rev", 1000000001, false); ok {
			t.Fatal("отозванное приглашение не должно активироваться")
		}

		list, err := st.ListInvites(ctx)
		if err != nil || len(list) != 3 {
			t.Fatalf("список приглашений: %d err=%v", len(list), err)
		}
		if err := st.DeleteInvite(ctx, "rev"); err != nil {
			t.Fatal(err)
		}
		if inv, _ := st.GetInvite(ctx, "rev"); inv != nil {
			t.Fatal("удалённое приглашение не должно читаться")
		}
		if ok, _ := st.UseInvite(ctx, "нет-такого", 1000000001, false); ok {
			t.Fatal("несуществующий код не должен активироваться")
		}
	})
}

func TestAutoPayStore(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if err := st.UpsertUser(ctx, 21); err != nil {
			t.Fatal(err)
		}
		ap := &model.AutoPay{
			TelegramID: 21, Method: model.PayMethodYooKassa, MethodID: "pm_1",
			Title: "•••• 4242", Months: 3, Amount: "300.00", Currency: "RUB", Enabled: true,
		}
		if err := st.SetAutoPay(ctx, ap); err != nil {
			t.Fatal(err)
		}
		got, err := st.GetAutoPay(ctx, 21)
		if err != nil || got == nil || got.MethodID != "pm_1" || got.Months != 3 || !got.Enabled {
			t.Fatalf("чтение автосписания: %+v err=%v", got, err)
		}

		if err := st.SetAutoPayEnabled(ctx, 21, false); err != nil {
			t.Fatal(err)
		}
		if got, _ := st.GetAutoPay(ctx, 21); got == nil || got.Enabled {
			t.Fatalf("выключение автосписания: %+v", got)
		}

		if err := st.UpdateAutoPayResult(ctx, 21, "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z", 2, "нет денег"); err != nil {
			t.Fatal(err)
		}
		got, _ = st.GetAutoPay(ctx, 21)
		if got.Fails != 2 || got.LastError != "нет денег" || got.NextTryAt == "" {
			t.Fatalf("исход попытки не сохранён: %+v", got)
		}

		if err := st.MarkAutoPayCharged(ctx, 21, "2026-02-01T00:00:00Z", "20260301", "", ""); err != nil {
			t.Fatal(err)
		}
		got, _ = st.GetAutoPay(ctx, 21)
		if got.PaidPeriod != "20260301" || got.Fails != 0 || got.LastError != "" {
			t.Fatalf("отметка об оплаченном периоде не сохранена: %+v", got)
		}

		list, err := st.ListAutoPay(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("список автосписаний: %d err=%v", len(list), err)
		}

		// Удаление пользователя должно уносить и автосписание, иначе бот
		// продолжит списывать деньги за удалённого.
		if err := st.DeleteUser(ctx, 21); err != nil {
			t.Fatal(err)
		}
		if got, _ := st.GetAutoPay(ctx, 21); got != nil {
			t.Fatalf("автосписание удалённого пользователя осталось: %+v", got)
		}
	})
}

// Закрытие публичного бота сохраняет доступ уже зарегистрированным.
func TestWhitelistAllUsers(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{31, 32, 33} {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.SetWhitelisted(ctx, 31, true); err != nil {
			t.Fatal(err)
		}
		n, err := st.WhitelistAllUsers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Fatalf("ожидалось 2 обновлённых пользователя, получено %d", n)
		}
		cnt, err := st.CountWhitelisted(ctx)
		if err != nil || cnt != 3 {
			t.Fatalf("CountWhitelisted = %d, err=%v", cnt, err)
		}
		for _, id := range []int64{31, 32, 33} {
			u, _ := st.GetUser(ctx, id)
			if u == nil || !u.Whitelisted {
				t.Fatalf("пользователь %d должен иметь доступ: %+v", id, u)
			}
		}
	})
}

// Повторное включение автопродления снимает паузу до следующей попытки.
func TestAutoPayEnableClearsRetryPause(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		_ = st.UpsertUser(ctx, 41)
		_ = st.SetAutoPay(ctx, &model.AutoPay{TelegramID: 41, Method: model.PayMethodYooKassa, MethodID: "pm", Months: 1, Enabled: false})
		if err := st.UpdateAutoPayResult(ctx, 41, "", "2099-01-01T00:00:00Z", 2, "нет денег"); err != nil {
			t.Fatal(err)
		}
		if err := st.SetAutoPayEnabled(ctx, 41, true); err != nil {
			t.Fatal(err)
		}
		ap, _ := st.GetAutoPay(ctx, 41)
		if ap.NextTryAt != "" || ap.Fails != 0 || ap.LastError != "" {
			t.Fatalf("включение должно сбрасывать паузу и счётчик: %+v", ap)
		}
	})
}

// Массовое снятие доступа и постраничный список тех, у кого доступ есть.
// Экран «белый список» раньше читал только предзаполненную таблицу, и на
// закрытом боте с выданным доступом выглядел пустым.
func TestClearWhitelistAllAndList(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{41, 42, 43} {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
			if err := st.SetWhitelisted(ctx, id, true); err != nil {
				t.Fatal(err)
			}
		}
		users, total, err := st.ListWhitelistedUsers(ctx, 2, 0)
		if err != nil || total != 3 || len(users) != 2 {
			t.Fatalf("список = %d из %d, err=%v", len(users), total, err)
		}
		for _, u := range users {
			if !u.Whitelisted {
				t.Fatalf("в списке доступа оказался пользователь без доступа: %+v", u)
			}
		}
		if _, _, err := st.ListWhitelistedUsers(ctx, 2, 2); err != nil {
			t.Fatalf("вторая страница: %v", err)
		}

		n, err := st.ClearWhitelistAll(ctx)
		if err != nil || n != 3 {
			t.Fatalf("снято = %d, err=%v", n, err)
		}
		if cnt, err := st.CountWhitelisted(ctx); err != nil || cnt != 0 {
			t.Fatalf("CountWhitelisted после сброса = %d, err=%v", cnt, err)
		}
		if _, total, err := st.ListWhitelistedUsers(ctx, 10, 0); err != nil || total != 0 {
			t.Fatalf("список после сброса = %d, err=%v", total, err)
		}
	})
}

// Предзаполненный вайтлист и приглашения обязаны переезжать вместе с базой:
// без них бэкап молча терял и выданный заранее доступ, и невыданные коды.
func TestSnapshotCarriesWhitelistAndInvites(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if err := st.AddWhitelistID(ctx, 4242); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateInvite(ctx, &model.Invite{Code: "snapcode", MaxUses: 3}); err != nil {
			t.Fatal(err)
		}
		snap, err := st.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.WhitelistIDs) != 1 || snap.WhitelistIDs[0] != 4242 {
			t.Fatalf("предзаполненный вайтлист не попал в снимок: %v", snap.WhitelistIDs)
		}
		if len(snap.Invites) != 1 || snap.Invites[0].Code != "snapcode" {
			t.Fatalf("приглашения не попали в снимок: %+v", snap.Invites)
		}
	})
}

// Поиск по пользователям: ник, имя, часть ID и почта веб-аккаунта. Регистр не
// важен, а джокеры из запроса не должны расширять выборку.
func TestSearchUsers(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, u := range []struct {
			id    int64
			nick  string
			first string
		}{
			{5101, "PetrovIvan", "Иван"},
			{5102, "sidorov", "Пётр"},
			{5103, "", "Мария"},
		} {
			if err := st.UpsertUser(ctx, u.id); err != nil {
				t.Fatal(err)
			}
			if err := st.SetUserInfo(ctx, u.id, u.nick, u.first); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.UpsertUser(ctx, -777); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateWebUser(ctx, &model.WebUser{TgID: -777, Email: "client@example.com", PassHash: "hash"}); err != nil {
			t.Fatal(err)
		}

		check := func(q string, want ...int64) {
			t.Helper()
			users, total, err := st.SearchUsers(ctx, q, 50, 0)
			if err != nil {
				t.Fatalf("%q: %v", q, err)
			}
			if total != len(want) || len(users) != len(want) {
				t.Fatalf("%q: найдено %d (total %d), ожидалось %d", q, len(users), total, len(want))
			}
			got := map[int64]bool{}
			for _, u := range users {
				got[u.TelegramID] = true
			}
			for _, id := range want {
				if !got[id] {
					t.Fatalf("%q: не найден %d, получено %+v", q, id, users)
				}
			}
		}

		check("petrov", 5101)          // ник, другой регистр
		check("PETROV", 5101)          // регистр запроса
		check("Пётр", 5102)            // имя, кириллица
		check("510", 5101, 5102, 5103) // часть Telegram ID
		check("client@", -777)         // почта веб-аккаунта
		check("никого")                // ничего не найдено

		// Джокеры LIKE из запроса не должны находить лишнего.
		check("%")
		check("510_")
	})
}

// Экран кошелька строится на этих числах: сумма и количество должны считаться
// по настоящей колонке баланса, а не по выборке уведомлений.
func TestBalanceHeld(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{6101, 6102, 6103} {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.AddBalance(ctx, 6101, 50000); err != nil {
			t.Fatal(err)
		}
		if err := st.AddBalance(ctx, 6102, 25000); err != nil {
			t.Fatal(err)
		}
		sum, n, err := st.BalanceHeld(ctx)
		if err != nil || sum != 75000 || n != 2 {
			t.Fatalf("BalanceHeld = %d у %d, err=%v", sum, n, err)
		}
	})
}

// «Снять доступ у всех» должно опустошать и предзаполненный список.
func TestClearWhitelistIDs(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{6201, 6202} {
			if err := st.AddWhitelistID(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		n, err := st.ClearWhitelistIDs(ctx)
		if err != nil || n != 2 {
			t.Fatalf("удалено = %d, err=%v", n, err)
		}
		ids, err := st.ListWhitelistIDs(ctx)
		if err != nil || len(ids) != 0 {
			t.Fatalf("список после очистки = %v, err=%v", ids, err)
		}
	})
}

// Кто пришёл по приглашению: закрытый режим держит лимит и пишет человека
// один раз даже при повторе, открытый — пишет новичков мимо лимита и срока,
// но не по отозванной ссылке и не дважды. Записи едут в снимке и
// удаляются вместе с приглашением.
func TestInviteUses(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		_ = st.CreateInvite(ctx, &model.Invite{Code: "lim", MaxUses: 2})
		if ok, err := st.UseInvite(ctx, "lim", 1000000001, false); err != nil || !ok {
			t.Fatalf("активация: ok=%v err=%v", ok, err)
		}
		if ok, _ := st.UseInvite(ctx, "lim", 1000000001, false); !ok {
			t.Fatal("повторная активация тем же человеком должна тратить активацию, как раньше")
		}
		if ok, _ := st.UseInvite(ctx, "lim", 1000000003, false); ok {
			t.Fatal("сверх лимита активация прошла")
		}
		list, total, err := st.InviteUses(ctx, "lim", 10, 0)
		if err != nil || total != 1 || len(list) != 1 || list[0].TelegramID != 1000000001 {
			t.Fatalf("пришедшие по lim: %+v total=%d err=%v", list, total, err)
		}
		if inv, _ := st.GetInvite(ctx, "lim"); inv.Used != 2 {
			t.Fatalf("счётчик lim: %d", inv.Used)
		}

		past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
		_ = st.CreateInvite(ctx, &model.Invite{Code: "open", MaxUses: 1, ExpiresAt: past})
		for _, id := range []int64{1000000004, 1000000005, 1000000006} {
			if ok, err := st.UseInvite(ctx, "open", id, true); err != nil || !ok {
				t.Fatalf("открытый режим, %d: ok=%v err=%v", id, ok, err)
			}
		}
		if ok, _ := st.UseInvite(ctx, "open", 1000000004, true); ok {
			t.Fatal("в открытом режиме один человек записан дважды")
		}
		if inv, _ := st.GetInvite(ctx, "open"); inv.Used != 3 {
			t.Fatalf("счётчик open: %d", inv.Used)
		}
		page, total, err := st.InviteUses(ctx, "open", 2, 2)
		if err != nil || total != 3 || len(page) != 1 {
			t.Fatalf("вторая страница: %+v total=%d err=%v", page, total, err)
		}
		if _, n, _ := st.InviteUses(ctx, "open", 0, 0); n != 3 {
			t.Fatalf("число без выборки: %d", n)
		}

		_ = st.CreateInvite(ctx, &model.Invite{Code: "revo", MaxUses: 0})
		_ = st.RevokeInvite(ctx, "revo")
		if ok, _ := st.UseInvite(ctx, "revo", 1000000007, true); ok {
			t.Fatal("отозванное приглашение записало человека")
		}
		if ok, _ := st.UseInvite(ctx, "нет-такого", 1000000007, true); ok {
			t.Fatal("несуществующее приглашение записало человека")
		}
		for _, c := range []string{"revo", "нет-такого"} {
			if _, n, _ := st.InviteUses(ctx, c, 0, 0); n != 0 {
				t.Fatalf("%s: осталась запись после отказа", c)
			}
		}

		snap, err := st.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.InviteUses) != 4 {
			t.Fatalf("в снимок попало пришедших: %d, ждали 4", len(snap.InviteUses))
		}

		if err := st.DeleteInvite(ctx, "open"); err != nil {
			t.Fatal(err)
		}
		if _, n, _ := st.InviteUses(ctx, "open", 0, 0); n != 0 {
			t.Fatalf("после удаления приглашения осталось записей: %d", n)
		}
		if _, n, _ := st.InviteUses(ctx, "lim", 0, 0); n != 1 {
			t.Fatalf("удаление задело чужое приглашение: %d", n)
		}
	})
}

// RedeemInvite: активация и выдача доступа — одна транзакция. Сбой выдачи
// оставляет приглашение нетронутым, повтор проходит.
func TestRedeemInviteAtomic(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		var b *base
		switch s := st.(type) {
		case *sqliteStore:
			b = &s.base
		case *pgStore:
			b = &s.base
		default:
			t.Fatalf("хранилище %T", st)
		}
		if err := st.CreateInvite(ctx, &model.Invite{Code: "one", MaxUses: 1}); err != nil {
			t.Fatal(err)
		}
		const id int64 = 1000000001
		failGrant := []string{
			"CREATE TRIGGER no_grant BEFORE UPDATE OF whitelisted ON users BEGIN SELECT RAISE(ABORT, 'нет записи'); END",
		}
		dropGrant := []string{"DROP TRIGGER no_grant"}
		if b.kind == model.DBPostgres {
			failGrant = []string{
				"CREATE FUNCTION no_grant() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'нет записи'; END $$ LANGUAGE plpgsql",
				"CREATE TRIGGER no_grant BEFORE UPDATE OF whitelisted ON users FOR EACH ROW EXECUTE FUNCTION no_grant()",
			}
			dropGrant = []string{"DROP TRIGGER IF EXISTS no_grant ON users", "DROP FUNCTION IF EXISTS no_grant()"}
		}
		drop := func() {
			for _, q := range dropGrant {
				_, _ = b.db.ExecContext(ctx, q)
			}
		}
		t.Cleanup(drop)
		for _, q := range failGrant {
			if _, err := b.db.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if ok, err := st.RedeemInvite(ctx, "one", id); err == nil || ok {
			t.Fatalf("сбой выдачи доступа не дошёл: ok=%v err=%v", ok, err)
		}
		inv, _ := st.GetInvite(ctx, "one")
		if inv == nil || inv.Used != 0 {
			t.Fatalf("активация списана без выданного доступа: %+v", inv)
		}
		if u, _ := st.GetUser(ctx, id); u != nil {
			t.Fatalf("строка пользователя осталась после отката: %+v", u)
		}
		drop()
		if ok, err := st.RedeemInvite(ctx, "one", id); err != nil || !ok {
			t.Fatalf("повтор: ok=%v err=%v", ok, err)
		}
		if u, _ := st.GetUser(ctx, id); u == nil || !u.Whitelisted {
			t.Fatalf("после активации нет доступа: %+v", u)
		}
		if inv, _ := st.GetInvite(ctx, "one"); inv == nil || inv.Used != 1 {
			t.Fatalf("активация: %+v", inv)
		}
		if ok, _ := st.RedeemInvite(ctx, "one", 1000000002); ok {
			t.Fatal("одноразовое приглашение сработало дважды")
		}
	})
}

// ImportUser заводит строку сразу с суммами и блокировкой; на существующей
// ничего не меняет.
func TestImportUser(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const id int64 = 1000000021
		ok, err := st.ImportUser(ctx, id, true, 5000, 700)
		if err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		u, err := st.GetUser(ctx, id)
		if err != nil || u == nil || !u.Blocked || u.Balance != 5000 || u.RefEarned != 700 {
			t.Fatalf("user=%+v err=%v", u, err)
		}
		if ok, err := st.ImportUser(ctx, id, false, 9000, 9000); err != nil || ok {
			t.Fatalf("повтор: ok=%v err=%v", ok, err)
		}
		u, _ = st.GetUser(ctx, id)
		if !u.Blocked || u.Balance != 5000 || u.RefEarned != 700 {
			t.Fatalf("повтор изменил строку: %+v", u)
		}
	})
}
