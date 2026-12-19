package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"remnabot/internal/crypto"
	"remnabot/internal/model"

	_ "remnabot/internal/storage/drivers"
	"strconv"
	"time"
)

func testCrypter(t *testing.T) *crypto.Crypter {
	t.Helper()
	c, err := crypto.NewFromKeyMaterial([]byte("test-key"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func openSQLiteTest(t *testing.T) Storage {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(model.DBSQLite, path, testCrypter(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func sampleConfig() *model.BotConfig {
	return &model.BotConfig{
		Installed: true, Language: "ru", DBKind: "sqlite",
		Panel: model.PanelConfig{
			Mode: "remote", InstallType: "egames", BaseURL: "https://p",
			APIToken: "secret-token", Cookie: "AbCdEfGh=IjKlMnOp",
		},
	}
}

func TestSQLiteContract(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	if _, ok, err := st.LoadConfig(ctx); err != nil || ok {
		t.Fatalf("на пустой БД: ok=%v err=%v", ok, err)
	}
	want := sampleConfig()
	if err := st.SaveConfig(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.LoadConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("load после save: ok=%v err=%v", ok, err)
	}
	if got.Panel.APIToken != want.Panel.APIToken || got.Language != want.Language || got.Panel.Cookie != want.Panel.Cookie {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
	want.Language = "en"
	if err := st.SaveConfig(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, _, _ = st.LoadConfig(ctx)
	if got.Language != "en" {
		t.Fatalf("upsert не сработал: %q", got.Language)
	}
}

func TestMigrateIdempotent(t *testing.T) {
	st := openSQLiteTest(t)
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Отметка о триале не должна «теряться» на несуществующей строке: молчаливый
// успех UPDATE-а разрешал выдавать триал повторно.
func TestSetTrialUsedMissingUser(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if err := st.SetTrialUsed(ctx, 999, "2026-01-01T00:00:00Z"); err == nil {
			t.Fatal("отметка на несуществующем пользователе прошла без ошибки")
		}
		if err := st.UpsertUser(ctx, 999); err != nil {
			t.Fatal(err)
		}
		if err := st.SetTrialUsed(ctx, 999, "2026-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		u, err := st.GetUser(ctx, 999)
		if err != nil || u == nil || u.TrialUsedAt == "" {
			t.Fatalf("отметка не записалась: %+v err=%v", u, err)
		}
	})
}

func TestTransferSQLiteToSQLite(t *testing.T) {
	ctx := context.Background()
	src := openSQLiteTest(t)
	dst := openSQLiteTest(t)

	cfg := sampleConfig()
	if err := src.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertUser(ctx, 777); err != nil {
		t.Fatal(err)
	}
	if err := src.SetUserInfo(ctx, 777, "vasya", "Вася"); err != nil {
		t.Fatal(err)
	}
	if err := src.SetBlocked(ctx, 777, true); err != nil {
		t.Fatal(err)
	}
	if err := src.SetTermsAccepted(ctx, 777, "2026-05-28T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := src.AddPayment(ctx, &model.Payment{TelegramID: 777, Method: model.PayMethodYooKassa, Months: 3, Amount: "450", Status: model.PaymentPaid, ExtID: "yk_1"}); err != nil {
		t.Fatal(err)
	}
	pr := &model.P2PRequest{TelegramID: 777, Months: 1, Price: "150", Status: model.P2PApproved}
	if err := src.CreateP2PRequest(ctx, pr); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveMediaFileID(ctx, "main_menu", "file_abc"); err != nil {
		t.Fatal(err)
	}

	if err := Transfer(ctx, src, dst); err != nil {
		t.Fatal(err)
	}

	got, ok, err := dst.LoadConfig(ctx)
	if err != nil || !ok || got.Panel.APIToken != cfg.Panel.APIToken {
		t.Fatalf("config не перенёсся: ok=%v err=%v", ok, err)
	}

	u, err := dst.GetUser(ctx, 777)
	if err != nil || u == nil {
		t.Fatalf("user не перенёсся: %v", err)
	}
	if u.Username != "vasya" || u.FirstName != "Вася" || !u.Blocked || u.TermsAcceptedAt == "" {
		t.Fatalf("поля юзера потеряны: %+v", u)
	}

	if ok, _ := dst.HasPaidPayment(ctx, 777); !ok {
		t.Fatal("платёж не перенёсся")
	}
	if dup, _ := dst.PaymentByExtID(ctx, "yk_1"); !dup {
		t.Fatal("ext_id платежа не перенёсся")
	}

	if r, err := dst.GetP2PRequest(ctx, pr.ID); err != nil || r == nil || r.Status != model.P2PApproved {
		t.Fatalf("p2p-заявка не перенёслась: %+v err=%v", r, err)
	}

	if id, ok, _ := dst.LoadMediaFileID(ctx, "main_menu"); !ok || id != "file_abc" {
		t.Fatalf("media_cache не перенёсся: id=%q ok=%v", id, ok)
	}

	if err := Transfer(ctx, src, dst); err != nil {
		t.Fatalf("повторный Transfer упал: %v", err)
	}
}

func TestPostgresContract(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN не задан")
	}
	ctx := context.Background()
	st, err := Open(model.DBPostgres, dsn, testCrypter(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cfg := sampleConfig()
	if err := st.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.LoadConfig(ctx)
	if err != nil || !ok || got.Panel.APIToken != cfg.Panel.APIToken {
		t.Fatalf("PG roundtrip провален: ok=%v err=%v", ok, err)
	}
}

func eachStore(t *testing.T, fn func(t *testing.T, st Storage)) {
	t.Run("sqlite", func(t *testing.T) { fn(t, openSQLiteTest(t)) })
	if dsn := os.Getenv("TEST_POSTGRES_DSN"); dsn != "" {
		t.Run("postgres", func(t *testing.T) {
			st, err := Open(model.DBPostgres, dsn, testCrypter(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			if err := st.Migrate(context.Background()); err != nil {
				t.Fatal(err)
			}

			cleanPGData(t, dsn)
			fn(t, st)
		})
	}
}

func cleanPGData(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Чистим ВСЁ, кроме schema_migrations: общая база переживает прогоны, и
	// любая недочищенная таблица тянет данные прошлого запуска в следующий.
	// Особенно settings: конфиг лежит там зашифрованным, и строка, оставшаяся
	// от прогона с другим ключом, роняет Export с «message authentication
	// failed» в тесте, который конфига вообще не касается.
	// Список — тот же, что у бэкапа: его полноту сторожит отдельный тест.
	for _, tbl := range backupTables {
		if _, err := db.Exec("DELETE FROM " + tbl); err != nil {
			t.Fatalf("очистка %s: %v", tbl, err)
		}
	}
}

func TestUsersAndP2P(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()

		if err := st.UpsertUser(ctx, 777); err != nil {
			t.Fatal(err)
		}
		u, err := st.GetUser(ctx, 777)
		if err != nil || u == nil {
			t.Fatalf("GetUser: %v %v", u, err)
		}
		if u.P2PApproved {
			t.Fatal("новый юзер не должен быть approved")
		}
		if err := st.SetP2PApproved(ctx, 777, true); err != nil {
			t.Fatal(err)
		}
		if u, _ = st.GetUser(ctx, 777); u == nil || !u.P2PApproved {
			t.Fatal("после SetP2PApproved должен быть approved")
		}
		if u2, _ := st.GetUser(ctx, 999999); u2 != nil {
			t.Fatal("несуществующий юзер -> nil")
		}

		r := &model.P2PRequest{TelegramID: 777, Months: 3, Price: "150", Status: model.P2PAwaiting}
		if err := st.CreateP2PRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		if r.ID == 0 {
			t.Fatal("id заявки не присвоен")
		}
		got, err := st.GetP2PRequest(ctx, r.ID)
		if err != nil || got == nil {
			t.Fatalf("GetP2PRequest: %v %v", got, err)
		}
		if got.Months != 3 || got.Status != model.P2PAwaiting {
			t.Fatalf("заявка не совпала: %+v", got)
		}
		got.Status = model.P2PApproved
		got.Screenshot = "fid"
		if err := st.UpdateP2PRequest(ctx, got); err != nil {
			t.Fatal(err)
		}
		if g2, _ := st.GetP2PRequest(ctx, r.ID); g2 == nil || g2.Status != model.P2PApproved || g2.Screenshot != "fid" {
			t.Fatalf("UpdateP2PRequest не применился: %+v", g2)
		}
	})
}

func TestUsersListBlockDelete(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for _, id := range []int64{11, 22, 33} {
			if err := st.UpsertUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		users, total, err := st.ListUsers(ctx, 10, 0)
		if err != nil || total != 3 || len(users) != 3 {
			t.Fatalf("ListUsers: total=%d len=%d err=%v", total, len(users), err)
		}

		page, total, err := st.ListUsers(ctx, 2, 0)
		if err != nil || total != 3 || len(page) != 2 {
			t.Fatalf("ListUsers page: total=%d len=%d err=%v", total, len(page), err)
		}

		if err := st.SetBlocked(ctx, 22, true); err != nil {
			t.Fatal(err)
		}
		u, _ := st.GetUser(ctx, 22)
		if u == nil || !u.Blocked {
			t.Fatalf("после SetBlocked(true) должен быть Blocked: %+v", u)
		}
		if err := st.SetBlocked(ctx, 22, false); err != nil {
			t.Fatal(err)
		}
		if u, _ = st.GetUser(ctx, 22); u == nil || u.Blocked {
			t.Fatalf("после SetBlocked(false) не должен быть Blocked: %+v", u)
		}

		if err := st.SetBlocked(ctx, 44, true); err != nil {
			t.Fatal(err)
		}
		if u, _ = st.GetUser(ctx, 44); u == nil || !u.Blocked {
			t.Fatalf("SetBlocked должен апсертить: %+v", u)
		}

		if err := st.DeleteUser(ctx, 11); err != nil {
			t.Fatal(err)
		}
		if u, _ = st.GetUser(ctx, 11); u != nil {
			t.Fatal("после DeleteUser юзер должен исчезнуть")
		}
	})
}

func TestUserInfoAndPurchase(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()

		if err := st.SetUserInfo(ctx, 1000000001, "vasya", "Вася"); err != nil {
			t.Fatal(err)
		}
		if u, _ := st.GetUser(ctx, 1000000001); u != nil {
			t.Fatal("SetUserInfo не должен создавать запись")
		}

		if err := st.UpsertUser(ctx, 1000000001); err != nil {
			t.Fatal(err)
		}
		if err := st.SetUserInfo(ctx, 1000000001, "vasya", "Вася"); err != nil {
			t.Fatal(err)
		}
		u, _ := st.GetUser(ctx, 1000000001)
		if u == nil || u.Username != "vasya" || u.FirstName != "Вася" {
			t.Fatalf("ник/имя не сохранились: %+v", u)
		}

		if ok, _ := st.HasApprovedPurchase(ctx, 1000000001); ok {
			t.Fatal("без заявок покупок быть не должно")
		}
		r := &model.P2PRequest{TelegramID: 1000000001, Months: 1, Price: "100", Status: model.P2PApproved}
		if err := st.CreateP2PRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		if ok, _ := st.HasApprovedPurchase(ctx, 1000000001); !ok {
			t.Fatal("после approved-заявки покупка должна определяться")
		}

		users, _, err := st.ListUsers(ctx, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, x := range users {
			if x.TelegramID == 1000000001 && x.Username == "vasya" {
				found = true
			}
		}
		if !found {
			t.Fatalf("ник не попал в ListUsers: %+v", users)
		}
	})
}

func TestBalance(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		_ = st.UpsertUser(ctx, 555)
		if err := st.AddBalance(ctx, 555, 50000); err != nil {
			t.Fatal(err)
		}
		if u, _ := st.GetUser(ctx, 555); u == nil || u.Balance != 50000 {
			t.Fatalf("AddBalance: %+v", u)
		}
		ok, err := st.DeductBalance(ctx, 555, 15000)
		if err != nil || !ok {
			t.Fatalf("DeductBalance ok=%v err=%v", ok, err)
		}
		if u, _ := st.GetUser(ctx, 555); u == nil || u.Balance != 35000 {
			t.Fatalf("после списания баланс должен быть 35000: %+v", u)
		}

		if ok, _ := st.DeductBalance(ctx, 555, 99999); ok {
			t.Fatal("DeductBalance не должен списывать при нехватке")
		}
		if u, _ := st.GetUser(ctx, 555); u == nil || u.Balance != 35000 {
			t.Fatalf("баланс не должен меняться при нехватке: %+v", u)
		}
	})
}

func TestPendingInvoices(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()

		old := &model.PendingInvoice{Method: model.PayMethodYooKassa, ExtID: "yk_1", TelegramID: 555, Months: 1, CreatedAt: "2020-01-01T00:00:00Z"}
		fresh := &model.PendingInvoice{Method: model.PayMethodCryptoBot, ExtID: "cb:9", TelegramID: 555, Months: 3, CreatedAt: "2099-01-01T00:00:00Z"}
		if err := st.AddPendingInvoice(ctx, old); err != nil {
			t.Fatal(err)
		}
		if err := st.AddPendingInvoice(ctx, fresh); err != nil {
			t.Fatal(err)
		}

		list, err := st.ListUnresolvedPending(ctx, "2050-01-01T00:00:00Z", 10)
		if err != nil || len(list) != 1 || list[0].ExtID != "yk_1" {
			t.Fatalf("ListUnresolvedPending фильтр по времени неверен: %+v err=%v", list, err)
		}

		if err := st.ResolvePending(ctx, old.ID); err != nil {
			t.Fatal(err)
		}
		list, _ = st.ListUnresolvedPending(ctx, "2050-01-01T00:00:00Z", 10)
		if len(list) != 0 {
			t.Fatalf("после ResolvePending старый инвойс не должен возвращаться: %+v", list)
		}

		list, _ = st.ListUnresolvedPending(ctx, "2099-12-31T00:00:00Z", 1)
		if len(list) != 1 {
			t.Fatalf("limit не соблюдён: %d", len(list))
		}
	})
}

func TestPaymentsLog(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		if ok, _ := st.HasPaidPayment(ctx, 555); ok {
			t.Fatal("без записей оплат быть не должно")
		}
		if err := st.AddPayment(ctx, &model.Payment{TelegramID: 555, Method: model.PayMethodStars, Months: 1, Amount: "100 ⭐", Status: model.PaymentPaid}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddPayment(ctx, &model.Payment{TelegramID: 555, Method: model.PayMethodP2P, Months: 3, Amount: "300 руб", Status: model.PaymentRejected, Comment: "no screenshot"}); err != nil {
			t.Fatal(err)
		}
		if ok, _ := st.HasPaidPayment(ctx, 555); !ok {
			t.Fatal("после paid-оплаты должно определяться")
		}
		items, total, err := st.ListPayments(ctx, 10, 0)
		if err != nil || total != 2 || len(items) != 2 {
			t.Fatalf("ListPayments: total=%d len=%d err=%v", total, len(items), err)
		}

		paid, err := st.PaidPayments(ctx)
		if err != nil || len(paid) != 1 || paid[0].Status != model.PaymentPaid {
			t.Fatalf("PaidPayments: len=%d err=%v", len(paid), err)
		}
	})
}

func TestListPaymentsByExternalID(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		search := st.(interface {
			ListPaymentsByExternalID(context.Context, string, int, int) ([]model.Payment, int, error)
		})
		for _, p := range []model.Payment{
			{TelegramID: 1, Method: model.PayMethodStars, ExtID: "external-1"},
			{TelegramID: 2, Method: model.PayMethodP2P, ExtID: "external-1"},
			{TelegramID: 3, Method: model.PayMethodP2P, ExtID: "external-12"},
		} {
			if err := st.AddPayment(ctx, &p); err != nil {
				t.Fatal(err)
			}
		}
		first, total, err := search.ListPaymentsByExternalID(ctx, "external-1", 1, 0)
		if err != nil || total != 2 || len(first) != 1 {
			t.Fatalf("first page: total=%d items=%v err=%v", total, first, err)
		}
		second, total, err := search.ListPaymentsByExternalID(ctx, "external-1", 1, 1)
		if err != nil || total != 2 || len(second) != 1 || first[0].ID == second[0].ID {
			t.Fatalf("second page: total=%d items=%v err=%v", total, second, err)
		}
		empty, total, err := search.ListPaymentsByExternalID(ctx, "external", 20, 0)
		if err != nil || total != 0 || len(empty) != 0 {
			t.Fatalf("exact match: total=%d items=%v err=%v", total, empty, err)
		}
	})
}

// PayLogsFiltered отбирает НА СТОРОНЕ БД и отдаёт полное число подходящих
// записей — без этого выгрузка на нагруженном боте молча теряла бы всё, что не
// поместилось в лимит.
func TestPayLogsFiltered(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		old := time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339)
		recent := time.Now().UTC().Format(time.RFC3339)

		add := func(stage, created string, n int) {
			for i := 0; i < n; i++ {
				if err := st.AddPayLog(ctx, &model.PayLogEntry{
					ExtID: "e", TelegramID: 1, Method: "heleket", Stage: stage,
					Detail: "d", CreatedAt: created,
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		add("invoice_created", recent, 40) // успешные — не должны попадать
		add("invoice_error", recent, 7)
		add("panel_error", old, 5) // старые — отсекаются окном

		stages := []string{"invoice_error", "panel_error", "verify_error"}

		// Без окна: 12 сбоев, успешные отброшены.
		got, total, err := st.PayLogsFiltered(ctx, stages, "", 100)
		if err != nil {
			t.Fatal(err)
		}
		if total != 12 || len(got) != 12 {
			t.Fatalf("без окна: total=%d len=%d (ожидалось 12/12)", total, len(got))
		}
		for _, e := range got {
			if e.Stage == "invoice_created" {
				t.Fatal("в выборку сбоев попал успешный этап")
			}
		}

		// Окно в 7 суток отсекает старые записи.
		since := time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339)
		got, total, err = st.PayLogsFiltered(ctx, stages, since, 100)
		if err != nil {
			t.Fatal(err)
		}
		if total != 7 || len(got) != 7 {
			t.Fatalf("окно 7 суток: total=%d len=%d (ожидалось 7/7)", total, len(got))
		}

		// Лимит режет срез, но НЕ общее число — иначе усечение не объявить.
		got, total, err = st.PayLogsFiltered(ctx, stages, "", 3)
		if err != nil {
			t.Fatal(err)
		}
		if total != 12 || len(got) != 3 {
			t.Fatalf("лимит: total=%d len=%d (ожидалось 12/3)", total, len(got))
		}

		// Пустой список этапов — все записи.
		_, total, err = st.PayLogsFiltered(ctx, nil, "", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if total != 52 {
			t.Fatalf("без фильтра по этапам: total=%d (ожидалось 52)", total)
		}
	})
}

func TestStarsRefundOffersAndGuardsSurvivePayLogPurge(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		add := func(charge, stage, detail string) {
			t.Helper()
			if err := st.AddPayLog(ctx, &model.PayLogEntry{
				ExtID: charge, TelegramID: 555, Method: model.PayMethodStars,
				Stage: stage, Detail: detail, CreatedAt: "2024-01-01T00:00:00Z",
			}); err != nil {
				t.Fatal(err)
			}
		}
		add("stuck", model.StarsRefundOffered, "20")
		add("stuck", model.StarsRefundOffered, "25")
		add("stuck", model.StarsRefundStarted, "")
		add("rate-limited", model.StarsRefundOffered, "35")
		add("rate-limited", model.StarsRefundStarted, "")
		add("rate-limited", model.StarsRefundRateLimited, "")
		add("paid", model.StarsRefundOffered, "45")
		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 555, Method: model.PayMethodStars, Amount: "45 ⭐", Status: model.PaymentPaid, ExtID: "paid",
		}); err != nil {
			t.Fatal(err)
		}
		add("manual-pack", model.StarsRefundOffered, "65")
		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 555, Method: model.PayMethodStars, Amount: "65 ⭐", Status: model.PaymentRejected,
			ExtID: "manual-pack", Comment: model.PaymentCommentPackManual,
		}); err != nil {
			t.Fatal(err)
		}
		for charge, want := range map[string]bool{"manual-pack": false, "paid": true, "stuck": false} {
			if got, err := st.StarsRefundBlockedByPayment(ctx, charge); err != nil || got != want {
				t.Fatalf("%s: blocked=%v err=%v", charge, got, err)
			}
		}
		for i := range 101 {
			charge := "returned-" + strconv.Itoa(i)
			add(charge, model.StarsRefundOffered, "55")
			add(charge, model.StarsRefundStarted, "")
			add(charge, model.StarsRefundCompleted, "")
		}
		checkOffers := func() {
			t.Helper()
			offers, err := st.PendingStarsRefundOffers(ctx)
			if err != nil || len(offers) != 3 || offers[0].ExtID != "manual-pack" || offers[1].ExtID != "rate-limited" || offers[2].ExtID != "stuck" || offers[2].Detail != "25" {
				t.Fatalf("unresolved offers: %+v, %v", offers, err)
			}
		}
		checkOffers()
		if err := st.PurgePayLogs(ctx, "2025-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		checkOffers()
		for charge, want := range map[string]string{
			"stuck": model.StarsRefundStarted, "returned-0": model.StarsRefundCompleted, "rate-limited": "",
		} {
			got, err := st.StarsRefundStage(ctx, charge)
			if err != nil || got != want {
				t.Errorf("%s refund guard = %q, want %q, error %v", charge, got, want, err)
			}
		}
		if offer, err := st.StarsRefundOffer(ctx, "returned-0"); err != nil || offer != nil {
			t.Fatalf("resolved offer survived purge: %+v, %v", offer, err)
		}
	})
}

// Триал и пополнение баланса пишутся в payments с months = 0. Ни в
// «популярный тариф», ни в признак «пользователь платил» они попадать не
// должны — иначе ноль выигрывает группировку, а витрина, которая показывает
// плашку только для ненулевого срока, не показывает её никогда.
func TestPaidPaymentIgnoresTrialAndTopUp(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const u int64 = 909

		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: u, Method: "trial", Months: 0, Amount: "—", Status: model.PaymentPaid,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: u, Method: model.PayMethodYooKassa, Months: 0, Amount: "500 ₽",
			Status: model.PaymentPaid, Comment: "topup", ExtID: "yk_top_909",
		}); err != nil {
			t.Fatal(err)
		}
		if ok, _ := st.HasPaidPayment(ctx, u); ok {
			t.Fatal("триал и пополнение не делают пользователя платящим")
		}
		if months, total, _ := st.MostPopularPlan(ctx); months != 0 || total != 0 {
			t.Fatalf("до покупок статистика должна быть пустой: months=%d total=%d", months, total)
		}

		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: u, Method: model.PayMethodStars, Months: 3, Amount: "300 ⭐",
			Status: model.PaymentPaid, ExtID: "st_909",
		}); err != nil {
			t.Fatal(err)
		}
		if ok, _ := st.HasPaidPayment(ctx, u); !ok {
			t.Fatal("после покупки подписки пользователь платящий")
		}
		if months, total, _ := st.MostPopularPlan(ctx); months != 3 || total != 1 {
			t.Fatalf("популярный тариф: months=%d total=%d (ожидалось 3/1)", months, total)
		}
	})
}

// Выдача администратором — сделка, но не деньги: последняя покупка (по ней
// сверяются лимиты) её видит, а выручка, «платил», популярный срок и «оплата
// пришла» — нет. Записи о триале в выручку тоже не идут.
func TestGrantPaymentIsDealNotMoney(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const u int64 = 1000000021
		since := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
		for _, p := range []*model.Payment{
			{TelegramID: u, Method: model.PayMethodTrial, Months: 0, Amount: "—", Status: model.PaymentPaid},
			{TelegramID: u, Method: model.PayMethodGrant, Months: 3, Amount: "—", Status: model.PaymentPaid, ExtID: "grant:1000000021:aa",
				Snapshot: &model.PlanSnapshot{Code: "vip", Months: 3, Days: 10, SwitchDays: -4}},
		} {
			if err := st.AddPayment(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		if ok, _ := st.HasPaidPayment(ctx, u); ok {
			t.Fatal("выдача сделала человека платящим")
		}
		if ok, _ := st.HasPaidPaymentSince(ctx, u, since); ok {
			t.Fatal("выдача или триал засчитаны как пришедшая оплата")
		}
		if list, _ := st.PaidPayments(ctx); len(list) != 0 {
			t.Fatalf("выдача или триал в выручке: %+v", list)
		}
		if m, total, _ := st.MostPopularPlan(ctx); m != 0 || total != 0 {
			t.Fatalf("выдача в популярном сроке: %d/%d", m, total)
		}
		last, err := st.LastPaidSubPayment(ctx, u)
		if err != nil || last == nil || last.Method != model.PayMethodGrant {
			t.Fatalf("последняя сделка — не выдача: %+v %v", last, err)
		}
		if last.Snapshot == nil || last.Snapshot.Days != 10 || last.Snapshot.SwitchDays != -4 {
			t.Fatalf("снимок выдачи не сохранился: %+v", last.Snapshot)
		}
	})
}

// Платежи одного человека: только его, новые сверху, постранично; платёж
// по номеру — со снимком.
func TestListUserPaymentsAndGetPayment(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const u, other int64 = 1000000022, 1000000023
		base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
		for i := 0; i < 5; i++ {
			if err := st.AddPayment(ctx, &model.Payment{
				TelegramID: u, Method: model.PayMethodYooKassa, Months: 1, Amount: strconv.Itoa(i) + " ₽", Status: model.PaymentPaid,
				ExtID: "yk_u_" + strconv.Itoa(i), CreatedAt: base.AddDate(0, 0, i).Format(time.RFC3339),
				Snapshot: &model.PlanSnapshot{Code: "vip", Months: 1},
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.AddPayment(ctx, &model.Payment{TelegramID: other, Method: model.PayMethodStars, Months: 1,
			Amount: "100 ⭐", Status: model.PaymentPaid, ExtID: "st_o"}); err != nil {
			t.Fatal(err)
		}
		page, total, err := st.ListUserPayments(ctx, u, 2, 0)
		if err != nil || total != 5 || len(page) != 2 || page[0].Amount != "4 ₽" || page[1].Amount != "3 ₽" {
			t.Fatalf("первая страница: total=%d %+v %v", total, page, err)
		}
		tail, _, _ := st.ListUserPayments(ctx, u, 2, 4)
		if len(tail) != 1 || tail[0].Amount != "0 ₽" {
			t.Fatalf("последняя страница: %+v", tail)
		}
		got, err := st.GetPayment(ctx, page[0].ID)
		if err != nil || got == nil || got.TelegramID != u || got.Snapshot == nil || got.Snapshot.Code != "vip" {
			t.Fatalf("платёж по номеру: %+v %v", got, err)
		}
		if none, err := st.GetPayment(ctx, 42); err != nil || none != nil {
			t.Fatalf("несуществующий платёж: %+v %v", none, err)
		}
	})
}

// Автосписания и незакрытые счета обязаны переживать перенос базы: без них
// после переезда у людей молча отключалось автопродление, а оплаченный, но
// не доставленный счёт переставал добиваться реконсилятором.
func TestTransferKeepsAutoPayAndPending(t *testing.T) {
	src := openSQLiteTest(t)
	dst := openSQLiteTest(t)
	ctx := context.Background()

	if err := src.SetAutoPay(ctx, &model.AutoPay{
		TelegramID: 777, Method: model.PayMethodYooKassa, MethodID: "pm_1", Title: "Карта •• 4242",
		Months: 3, Amount: "450", Currency: "RUB", Enabled: true, PaidPeriod: "2030-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := src.AddPendingInvoice(ctx, &model.PendingInvoice{
		ID: 42, Method: model.PayMethodCryptoBot, ExtID: "cb_42", TelegramID: 777, Months: 6,
		Purpose: "sub", Kopecks: 0,
	}); err != nil {
		t.Fatal(err)
	}

	if err := Transfer(ctx, src, dst); err != nil {
		t.Fatal(err)
	}

	ap, err := dst.GetAutoPay(ctx, 777)
	if err != nil || ap == nil {
		t.Fatalf("автосписание не перенеслось: %v", err)
	}
	if ap.MethodID != "pm_1" || ap.Months != 3 || !ap.Enabled || ap.PaidPeriod != "2030-01-01T00:00:00Z" {
		t.Fatalf("поля автосписания потеряны: %+v", ap)
	}

	list, err := dst.ListUnresolvedPending(ctx, "2099-12-31T00:00:00Z", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("незакрытый счёт не перенёсся: len=%d err=%v", len(list), err)
	}
	if list[0].ExtID != "cb_42" || list[0].Months != 6 {
		t.Fatalf("поля счёта потеряны: %+v", list[0])
	}
}

// Круговой прогон снимка через реальное хранилище. Отдельный тест нужен
// потому, что app-тесты ходят через подменённое хранилище: расхождение между
// списком колонок в SELECT и аргументами Scan там не проявляется вовсе, а в
// бою означает, что метод всегда возвращает ошибку.
func TestSnapshotRoundTrip(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		snap := &model.PlanSnapshot{
			Months: 3, TrafficGB: 100, DeviceLimit: 5, Strategy: "MONTH",
			IntSquads: []string{"sq-1", "sq-2"}, ExtSquad: "ext-1", Price: "450", Currency: "₽",
		}

		if err := st.AddPendingInvoice(ctx, &model.PendingInvoice{
			ID: 7001, Method: PayMethodTest, ExtID: "rt_pending", TelegramID: 601, Months: 3, Snapshot: snap,
		}); err != nil {
			t.Fatal(err)
		}
		got, err := st.PendingByExtID(ctx, "rt_pending")
		if err != nil {
			t.Fatalf("PendingByExtID вернул ошибку: %v", err)
		}
		if got == nil || got.Snapshot == nil {
			t.Fatalf("снимок не прочитался из счёта: %+v", got)
		}
		if got.Snapshot.DeviceLimit != 5 || len(got.Snapshot.IntSquads) != 2 || got.Snapshot.ExtSquad != "ext-1" {
			t.Fatalf("снимок счёта искажён: %+v", got.Snapshot)
		}
		list, err := st.ListUnresolvedPending(ctx, "2099-12-31T00:00:00Z", 10)
		if err != nil || len(list) != 1 || list[0].Snapshot == nil {
			t.Fatalf("снимок не читается списком: len=%d err=%v", len(list), err)
		}

		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 601, Method: PayMethodTest, Months: 3, Amount: "450", Status: model.PaymentPaid,
			ExtID: "rt_pay", Snapshot: snap,
		}); err != nil {
			t.Fatal(err)
		}
		paid, err := st.PaidPayments(ctx)
		if err != nil || len(paid) != 1 || paid[0].Snapshot == nil || paid[0].Snapshot.TrafficGB != 100 {
			t.Fatalf("снимок платежа не прочитался: %+v err=%v", paid, err)
		}

		r := &model.P2PRequest{TelegramID: 601, Months: 3, Price: "450", Status: model.P2PAwaiting, Snapshot: snap}
		if err := st.CreateP2PRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		gotReq, err := st.GetP2PRequest(ctx, r.ID)
		if err != nil || gotReq == nil || gotReq.Snapshot == nil || gotReq.Snapshot.Months != 3 {
			t.Fatalf("снимок заявки не прочитался: %+v err=%v", gotReq, err)
		}

		if err := st.SetAutoPay(ctx, &model.AutoPay{
			TelegramID: 601, Method: model.PayMethodYooKassa, MethodID: "pm", Months: 3, Snapshot: snap,
		}); err != nil {
			t.Fatal(err)
		}
		ap, err := st.GetAutoPay(ctx, 601)
		if err != nil || ap == nil || ap.Snapshot == nil || ap.Snapshot.DeviceLimit != 5 {
			t.Fatalf("снимок автосписания не прочитался: %+v err=%v", ap, err)
		}
		aps, err := st.ListAutoPay(ctx)
		if err != nil || len(aps) != 1 || aps[0].Snapshot == nil {
			t.Fatalf("снимок автосписания не читается списком: len=%d err=%v", len(aps), err)
		}

		_ = st.UpsertUser(ctx, 601)
		if err := st.SetUserSnapshot(ctx, 601, snap); err != nil {
			t.Fatal(err)
		}
		u, err := st.GetUser(ctx, 601)
		if err != nil || u == nil || u.Snapshot == nil || u.Snapshot.Price != "450" {
			t.Fatalf("снимок пользователя не прочитался: %+v err=%v", u, err)
		}
	})
}

const PayMethodTest = model.PayMethodCryptoBot

// Запросы сверки лимитов ходят только из фоновой задачи, а app-тесты работают
// с подменённым хранилищем — без этого теста расхождение SELECT/Scan в них
// осталось бы незамеченным до боя.
func TestSubRepairQueries(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		snap := &model.PlanSnapshot{Months: 6, DeviceLimit: 4, TrafficGB: 300}

		_ = st.UpsertUser(ctx, 701)
		_ = st.UpsertUser(ctx, 702)
		if err := st.SetSubExpiry(ctx, 701, "2099-01-01T00:00:00Z", "paid"); err != nil {
			t.Fatal(err)
		}

		targets, err := st.ListSubRepairTargets(ctx)
		if err != nil {
			t.Fatalf("ListSubRepairTargets: %v", err)
		}
		if len(targets) != 1 || targets[0].TelegramID != 701 {
			t.Fatalf("в выборку должен попасть только подписчик: %+v", targets)
		}

		// Пополнение баланса покупкой не считается.
		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 701, Method: model.PayMethodYooKassa, Months: 0, Amount: "500",
			Status: model.PaymentPaid, Comment: "topup", ExtID: "top_701",
		}); err != nil {
			t.Fatal(err)
		}
		if last, _ := st.LastPaidSubPayment(ctx, 701); last != nil {
			t.Fatalf("пополнение не должно считаться покупкой: %+v", last)
		}

		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 701, Method: model.PayMethodYooKassa, Months: 6, Amount: "900",
			Status: model.PaymentPaid, ExtID: "buy_701", CreatedAt: "2026-01-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
		last, err := st.LastPaidSubPayment(ctx, 701)
		if err != nil || last == nil {
			t.Fatalf("покупка не найдена: %+v err=%v", last, err)
		}
		if last.ExtID != "buy_701" || last.Snapshot != nil {
			t.Fatalf("покупка прочитана неверно: %+v", last)
		}

		if err := st.SetPaymentSnapshot(ctx, last.ID, snap); err != nil {
			t.Fatal(err)
		}
		last, _ = st.LastPaidSubPayment(ctx, 701)
		if last == nil || last.Snapshot == nil || last.Snapshot.DeviceLimit != 4 {
			t.Fatalf("снимок не дописался в платёж: %+v", last)
		}

		// Более свежая покупка вытесняет предыдущую.
		if err := st.AddPayment(ctx, &model.Payment{
			TelegramID: 701, Method: model.PayMethodStars, Months: 1, Amount: "100",
			Status: model.PaymentPaid, ExtID: "buy_701_new", CreatedAt: "2026-02-01T00:00:00Z",
		}); err != nil {
			t.Fatal(err)
		}
		last, _ = st.LastPaidSubPayment(ctx, 701)
		if last == nil || last.ExtID != "buy_701_new" {
			t.Fatalf("последней должна быть свежая покупка: %+v", last)
		}
		if none, _ := st.LastPaidSubPayment(ctx, 702); none != nil {
			t.Fatalf("у пользователя без покупок ничего быть не должно: %+v", none)
		}
	})
}

// Тарифы читаются и пишутся только этими запросами, а app-тесты ходят через
// подменённое хранилище — расхождение списка колонок и аргументов Scan видно
// лишь на настоящей базе.
func TestPlanRoundTrip(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		gb := 500
		dev := 0
		squads := []string{"sq-year"}
		ext := ""
		p := &model.Plan{
			Code: "base", Name: "Базовый", Description: "описание", Icon: "🚀",
			Order: 1, Enabled: true, TrafficGB: 100, DeviceLimit: 3, Strategy: "MONTH",
			IntSquads: []string{"sq-1", "sq-2"}, ExtSquad: "ext-1",
			Availability: model.PlanAvailAll, Currency: "₽", FromConfig: true,
			AddSubTrafficGB: &dev, AddSubSquads: []string{"sq-add"},
			Durations: []model.PlanDuration{
				{Months: 1, Base: "150", P2P: "140", YooKassa: "160", Stars: 99},
				{Months: 12, Base: "1500", TrafficGB: &gb, DeviceLimit: &dev, IntSquads: &squads, ExtSquad: &ext},
			},
		}
		if err := st.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
		// Безлимит доп-подписки (0) обязан пережить хранение, а «как в общих»
		// (nil) — не превратиться в безлимит.
		if got, _ := st.GetPlan(ctx, "base"); got == nil || got.AddSubTrafficGB == nil || *got.AddSubTrafficGB != 0 ||
			len(got.AddSubSquads) != 1 || got.AddSubSquads[0] != "sq-add" {
			t.Fatalf("условия доп-подписки тарифа искажены: %+v", got)
		}
		inh := *p
		inh.Code = "inherit"
		inh.AddSubTrafficGB, inh.AddSubSquads = nil, nil
		if err := st.SavePlan(ctx, &inh); err != nil {
			t.Fatal(err)
		}
		if got, _ := st.GetPlan(ctx, "inherit"); got == nil || got.AddSubTrafficGB != nil || got.AddSubSquads != nil {
			t.Fatalf("«как в общих» не сохранилось: %+v", got)
		}
		_ = st.DeletePlan(ctx, "inherit")
		if p.CreatedAt == "" || p.UpdatedAt == "" {
			t.Fatalf("время не проставилось: %+v", p)
		}

		got, err := st.GetPlan(ctx, "base")
		if err != nil || got == nil {
			t.Fatalf("GetPlan: %+v err=%v", got, err)
		}
		if !got.FromConfig {
			t.Fatalf("признак «ведомый от конфига» не прочитался: %+v", got)
		}
		if got.Name != "Базовый" || got.Description != "описание" || got.Icon != "🚀" ||
			got.Order != 1 || !got.Enabled || got.TrafficGB != 100 || got.DeviceLimit != 3 ||
			got.Strategy != "MONTH" || got.ExtSquad != "ext-1" || got.Currency != "₽" ||
			got.Availability != model.PlanAvailAll {
			t.Fatalf("поля тарифа искажены: %+v", got)
		}
		if len(got.IntSquads) != 2 || got.IntSquads[1] != "sq-2" {
			t.Fatalf("сквады искажены: %+v", got.IntSquads)
		}
		if len(got.Durations) != 2 {
			t.Fatalf("длительности не прочитались: %+v", got.Durations)
		}
		d1 := got.Duration(1)
		if d1 == nil || d1.Base != "150" || d1.Stars != 99 {
			t.Fatalf("длительность 1 мес искажена: %+v", d1)
		}
		if d1.Fiat(model.PayMethodP2P) != "140" || d1.Fiat(model.PayMethodYooKassa) != "160" ||
			d1.Fiat(model.PayMethodStars) != "150" {
			t.Fatalf("цены по способам оплаты искажены: %+v", d1)
		}
		// Переопределения длительности — указатели: ноль обязан пережить
		// хранение и остаться нулём, а не превратиться в «не задано».
		d12 := got.Duration(12)
		if d12 == nil || d12.TrafficGB == nil || *d12.TrafficGB != 500 {
			t.Fatalf("переопределение трафика потерялось: %+v", d12)
		}
		if d12.DeviceLimit == nil || *d12.DeviceLimit != 0 {
			t.Fatalf("нулевое переопределение устройств потерялось: %+v", d12)
		}
		if got.DeviceLimitFor(d12) != 0 || got.DeviceLimitFor(d1) != 3 {
			t.Fatalf("лимит устройств по длительности неверен: %d / %d",
				got.DeviceLimitFor(d12), got.DeviceLimitFor(d1))
		}
		if got.TrafficGBFor(d12) != 500 || got.TrafficGBFor(d1) != 100 {
			t.Fatalf("трафик по длительности неверен: %d / %d",
				got.TrafficGBFor(d12), got.TrafficGBFor(d1))
		}
		if sq := got.IntSquadsFor(d12); len(sq) != 1 || sq[0] != "sq-year" {
			t.Fatalf("сквады длительности неверны: %+v", sq)
		}
		if got.ExtSquadFor(d12) != "" || got.ExtSquadFor(d1) != "ext-1" {
			t.Fatalf("внешний сквад по длительности неверен: %q / %q",
				got.ExtSquadFor(d12), got.ExtSquadFor(d1))
		}

		// Повторное сохранение — обновление, а не второй тариф.
		p.Name = "Базовый 2"
		p.Enabled = false
		p.Durations = p.Durations[:1]
		if err := st.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
		got, _ = st.GetPlan(ctx, "base")
		if got == nil || got.Name != "Базовый 2" || got.Enabled || len(got.Durations) != 1 {
			t.Fatalf("обновление не применилось: %+v", got)
		}

		second := &model.Plan{Code: "vip", Name: "VIP", Order: 0, Availability: "мусор"}
		// Тариф, заведённый не из конфига, обязан таким и остаться.
		if err := st.SavePlan(ctx, second); err != nil {
			t.Fatal(err)
		}
		list, err := st.ListPlans(ctx)
		if err != nil || len(list) != 2 {
			t.Fatalf("ListPlans: len=%d err=%v", len(list), err)
		}
		if list[0].Code != "vip" || list[1].Code != "base" {
			t.Fatalf("порядок витрины неверен: %+v", list)
		}
		if list[0].FromConfig {
			t.Fatalf("тариф не из конфига помечен ведомым: %+v", list[0])
		}
		if list[0].Availability != model.PlanAvailAll {
			t.Fatalf("неизвестный режим доступности должен схлопываться в 'всем': %q", list[0].Availability)
		}

		if err := st.SavePlan(ctx, &model.Plan{Code: "не код"}); !errors.Is(err, ErrPlanCode) {
			t.Fatalf("недопустимый код должен отклоняться: %v", err)
		}
		if err := st.DeletePlan(ctx, "vip"); err != nil {
			t.Fatal(err)
		}
		if gone, _ := st.GetPlan(ctx, "vip"); gone != nil {
			t.Fatalf("тариф не удалился: %+v", gone)
		}
		if none, err := st.GetPlan(ctx, "нет-такого"); err != nil || none != nil {
			t.Fatalf("отсутствующий тариф: %+v err=%v", none, err)
		}
	})
}

// Тарифы обязаны переживать переезд базы: снимок без них стирал бы всю сетку.
func TestPlansInSnapshot(t *testing.T) {
	ctx := context.Background()
	src := openSQLiteTest(t)
	if err := src.SavePlan(ctx, &model.Plan{
		Code: "base", Name: "Базовый", Enabled: true, Currency: "₽",
		Durations: []model.PlanDuration{{Months: 3, Base: "400"}},
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := src.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Plans) != 1 {
		t.Fatalf("тарифы не попали в снимок: %+v", snap.Plans)
	}
	dst := openSQLiteTest(t)
	if err := dst.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	got, err := dst.GetPlan(ctx, "base")
	if err != nil || got == nil || got.Name != "Базовый" || len(got.Durations) != 1 ||
		got.Durations[0].Base != "400" {
		t.Fatalf("тариф не восстановился из снимка: %+v err=%v", got, err)
	}
}

// Намерение покупки — носитель выбранного срока и (для Stars) снимка условий.
// Запросы к нему ходят только отсюда, поэтому round-trip против настоящей базы
// обязателен.
func TestPurchaseIntentRoundTrip(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		snap := &model.PlanSnapshot{Months: 12, DeviceLimit: 5, TrafficGB: 200, Price: "1400"}

		// Telegram-ID давно больше 2^31 — на int4-колонке это падало и на
		// записи, и на чтении, а вместе с ними и вся покупка из чата.
		const bigID int64 = 7654321098
		if err := st.SetPurchaseIntent(ctx, &model.PurchaseIntent{TelegramID: bigID, Months: 6}); err != nil {
			t.Fatalf("большой telegram_id не записался: %v", err)
		}
		if got, err := st.PurchaseIntent(ctx, bigID); err != nil || got == nil || got.Months != 6 {
			t.Fatalf("большой telegram_id не прочитался: %+v err=%v", got, err)
		}

		if none, err := st.PurchaseIntent(ctx, 801); err != nil || none != nil {
			t.Fatalf("без выбора должно быть пусто: %+v err=%v", none, err)
		}
		if err := st.SetPurchaseIntent(ctx, &model.PurchaseIntent{
			TelegramID: 801, PlanCode: "base", Months: 12,
		}); err != nil {
			t.Fatal(err)
		}
		got, err := st.PurchaseIntent(ctx, 801)
		if err != nil || got == nil || got.Months != 12 || got.PlanCode != "base" || got.CreatedAt == "" {
			t.Fatalf("намерение не прочиталось: %+v err=%v", got, err)
		}

		// Повторная запись вытесняет предыдущий выбор, а не плодит строки.
		if err := st.SetPurchaseIntent(ctx, &model.PurchaseIntent{
			TelegramID: 801, PlanCode: "vip", Months: 0, Days: 7,
		}); err != nil {
			t.Fatal(err)
		}
		got, _ = st.PurchaseIntent(ctx, 801)
		if got == nil || got.PlanCode != "vip" || got.Months != 0 || got.Days != 7 {
			t.Fatalf("выбор не обновился: %+v", got)
		}

		// Условия выставленного счёта живут отдельно и по сроку не путаются.
		if err := st.SetInvoiceSnapshot(ctx, 801, model.PayMethodStars, 12, snap); err != nil {
			t.Fatal(err)
		}
		gotSnap, _, err := st.InvoiceSnapshot(ctx, 801, model.PayMethodStars, 12)
		if err != nil || gotSnap == nil || gotSnap.DeviceLimit != 5 || gotSnap.TrafficGB != 200 {
			t.Fatalf("условия счёта искажены: %+v err=%v", gotSnap, err)
		}
		if other, _, _ := st.InvoiceSnapshot(ctx, 801, model.PayMethodStars, 1); other != nil {
			t.Fatalf("условия чужого срока не должны находиться: %+v", other)
		}
		// Снятие выбора не трогает условия уже выставленного счёта.
		cur, _ := st.PurchaseIntent(ctx, 801)
		if err := st.DeletePurchaseIntentFor(ctx, 801, cur.Months, cur.CreatedAt); err != nil {
			t.Fatal(err)
		}
		if left, _ := st.PurchaseIntent(ctx, 801); left != nil {
			t.Fatalf("выбор на этот срок должен был сняться: %+v", left)
		}
		if kept, _, _ := st.InvoiceSnapshot(ctx, 801, model.PayMethodStars, 12); kept == nil {
			t.Fatal("условия неоплаченного счёта пропали вместе с выбором")
		}
		// А снятие выбора на ЧУЖОЙ срок или по устаревшей отметке времени
		// ничего не трогает: между чтением и удалением человек мог выбрать
		// заново.
		fresh := &model.PurchaseIntent{TelegramID: 801, Months: 3}
		if err := st.SetPurchaseIntent(ctx, fresh); err != nil {
			t.Fatal(err)
		}
		if err := st.DeletePurchaseIntentFor(ctx, 801, 12, fresh.CreatedAt); err != nil {
			t.Fatal(err)
		}
		if left, _ := st.PurchaseIntent(ctx, 801); left == nil || left.Months != 3 {
			t.Fatalf("снят чужой выбор: %+v", left)
		}
		if err := st.DeletePurchaseIntentFor(ctx, 801, 3, "2020-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		if left, _ := st.PurchaseIntent(ctx, 801); left == nil {
			t.Fatal("выбор снят по устаревшей отметке времени")
		}
		if err := st.DeleteInvoiceSnapshot(ctx, 801, model.PayMethodStars, 12); err != nil {
			t.Fatal(err)
		}
		if left, _, _ := st.InvoiceSnapshot(ctx, 801, model.PayMethodStars, 12); left != nil {
			t.Fatalf("условия счёта не удалились: %+v", left)
		}

		// Удаление пользователя не должно оставлять его намерение в базе.
		_ = st.UpsertUser(ctx, 801)
		if err := st.DeleteUser(ctx, 801); err != nil {
			t.Fatal(err)
		}
		if left, _ := st.PurchaseIntent(ctx, 801); left != nil {
			t.Fatalf("намерение пережило удаление пользователя: %+v", left)
		}

		if err := st.SetPurchaseIntent(ctx, &model.PurchaseIntent{TelegramID: 802, Months: 1}); err != nil {
			t.Fatal(err)
		}
		if err := st.DeletePurchaseIntent(ctx, 802); err != nil {
			t.Fatal(err)
		}
		if left, _ := st.PurchaseIntent(ctx, 802); left != nil {
			t.Fatalf("намерение не удалилось: %+v", left)
		}
	})
}

// Незавершённая покупка обязана пережить переезд базы: иначе выбравший год
// доплатит месяц.
func TestPurchaseIntentInSnapshot(t *testing.T) {
	ctx := context.Background()
	src := openSQLiteTest(t)
	if err := src.SetPurchaseIntent(ctx, &model.PurchaseIntent{
		TelegramID: 803, PlanCode: "base", Months: 6,
	}); err != nil {
		t.Fatal(err)
	}
	if err := src.SetInvoiceSnapshot(ctx, 803, model.PayMethodStars, 6,
		&model.PlanSnapshot{Months: 6, DeviceLimit: 4}); err != nil {
		t.Fatal(err)
	}
	snap, err := src.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Intents) != 1 {
		t.Fatalf("намерения не попали в снимок: %+v", snap.Intents)
	}
	dst := openSQLiteTest(t)
	if err := dst.Import(ctx, snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.InvoiceSnaps) != 1 {
		t.Fatalf("условия счетов не попали в снимок: %+v", snap.InvoiceSnaps)
	}
	got, err := dst.PurchaseIntent(ctx, 803)
	if err != nil || got == nil || got.Months != 6 {
		t.Fatalf("намерение не восстановилось: %+v err=%v", got, err)
	}
	gotSnap, _, err := dst.InvoiceSnapshot(ctx, 803, model.PayMethodStars, 6)
	if err != nil || gotSnap == nil || gotSnap.DeviceLimit != 4 {
		t.Fatalf("условия счёта не восстановились: %+v err=%v", gotSnap, err)
	}
}

// Одна битая строка справочника не должна обрывать переезд базы: тарифы —
// единственная сущность с валидацией кода, и на ней Import спотыкался целиком.
func TestImportSkipsInvalidPlan(t *testing.T) {
	ctx := context.Background()
	dst := openSQLiteTest(t)
	err := dst.Import(ctx, &Snapshot{Plans: []model.Plan{
		{Code: "не код", Name: "битый"},
		{Code: "base", Name: "Базовый"},
	}})
	if err != nil {
		t.Fatalf("импорт прервался из-за битого тарифа: %v", err)
	}
	if good, _ := dst.GetPlan(ctx, "base"); good == nil {
		t.Fatal("нормальный тариф не импортировался")
	}
}

// Сброс согласий с документами: в SQLite колонка NOT NULL, в Postgres —
// nullable, поэтому запрос у движков разный, и проверять его надо на живой БД.
func TestSQLite_ResetTermsAccepted(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTest(t)

	for _, id := range []int64{11, 22} {
		if err := st.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := st.SetTermsAccepted(ctx, id, "2026-08-18T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ResetTermsAccepted(ctx); err != nil {
		t.Fatalf("сброс согласий: %v", err)
	}
	for _, id := range []int64{11, 22} {
		u, err := st.GetUser(ctx, id)
		if err != nil || u == nil {
			t.Fatalf("пользователь %d: %v", id, err)
		}
		if u.TermsAcceptedAt != "" {
			t.Fatalf("согласие не снято у %d: %q", id, u.TermsAcceptedAt)
		}
	}
}

// Зачисление пополнения — одна транзакция: барьер по ext_id срабатывает до
// денег, дубль баланса не касается, а откат не оставляет платёж без баланса.
func TestAddPaymentAndBalanceAtomic(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const uid int64 = 4242
		if err := st.UpsertUser(ctx, uid); err != nil {
			t.Fatal(err)
		}

		pay := &model.Payment{TelegramID: uid, Method: "yookassa", Amount: "1000 ₽", Status: model.PaymentPaid, ExtID: "yk-1", Comment: "topup"}
		if err := st.AddPaymentAndBalance(ctx, pay, 100000); err != nil {
			t.Fatalf("первое зачисление: %v", err)
		}
		if u, _ := st.GetUser(ctx, uid); u == nil || u.Balance != 100000 {
			t.Fatalf("баланс после зачисления: %+v", u)
		}

		// Повтор доставки: дубль по ext_id, баланс НЕ меняется.
		dup := &model.Payment{TelegramID: uid, Method: "yookassa", Amount: "1000 ₽", Status: model.PaymentPaid, ExtID: "yk-1", Comment: "topup"}
		if err := st.AddPaymentAndBalance(ctx, dup, 100000); !errors.Is(err, ErrDuplicateExtID) {
			t.Fatalf("повтор должен быть дублем, получено: %v", err)
		}
		if u, _ := st.GetUser(ctx, uid); u == nil || u.Balance != 100000 {
			t.Fatalf("дубль изменил баланс: %+v", u)
		}
		if done, _ := st.PaymentByExtID(ctx, "yk-1"); !done {
			t.Fatal("платёж не записан")
		}

		// Другой ext_id проходит и складывается.
		p2 := &model.Payment{TelegramID: uid, Method: "yookassa", Amount: "500 ₽", Status: model.PaymentPaid, ExtID: "yk-2", Comment: "topup"}
		if err := st.AddPaymentAndBalance(ctx, p2, 50000); err != nil {
			t.Fatal(err)
		}
		if u, _ := st.GetUser(ctx, uid); u == nil || u.Balance != 150000 {
			t.Fatalf("баланс после второго зачисления: %+v", u)
		}

		// Пользователя может не быть вовсе — зачисление его заводит.
		const fresh int64 = 4343
		p3 := &model.Payment{TelegramID: fresh, Method: "cryptobot", Amount: "10 USDT", Status: model.PaymentPaid, ExtID: "cb-1", Comment: "topup"}
		if err := st.AddPaymentAndBalance(ctx, p3, 70000); err != nil {
			t.Fatal(err)
		}
		if u, _ := st.GetUser(ctx, fresh); u == nil || u.Balance != 70000 {
			t.Fatalf("новый пользователь: %+v", u)
		}
	})
}

func TestGeneratedRecordIDsUniqueConcurrently(t *testing.T) {
	const count = 1000
	ids := make(chan int64, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); ids <- nextRecordID() }()
	}
	wg.Wait()
	close(ids)
	seen := make(map[int64]bool, count)
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate ID %d", id)
		}
		seen[id] = true
	}
}

func TestAdminAuditPersistsAndPaginates(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		for i := 0; i < 3; i++ {
			if err := st.AddAdminAudit(ctx, 42, "web", "POST /api/admin/users/{id}/access", "123", 200); err != nil {
				t.Fatal(err)
			}
		}
		items, total, err := st.ListAdminAudit(ctx, 2, 1)
		if err != nil || total != 3 || len(items) != 2 || items[0].ActorID != "42" || items[0].Target != "123" {
			t.Fatalf("items=%+v total=%d err=%v", items, total, err)
		}
	})
}

// Незакрытые счета одного человека: только его, только свежие, без закрытых.
func TestListUserPending(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		add := func(id, uid int64, ext, created string) {
			if err := st.AddPendingInvoice(ctx, &model.PendingInvoice{
				ID: id, Method: PayMethodTest, ExtID: ext, TelegramID: uid, Months: 1, CreatedAt: created,
			}); err != nil {
				t.Fatal(err)
			}
		}
		add(8001, 701, "up_old", "2020-01-01T00:00:00Z")
		add(8002, 701, "up_new", "2030-01-02T00:00:00Z")
		add(8003, 701, "up_done", "2030-01-03T00:00:00Z")
		add(8004, 702, "up_other", "2030-01-04T00:00:00Z")
		if err := st.ResolvePending(ctx, 8003); err != nil {
			t.Fatal(err)
		}
		list, err := st.ListUserPending(ctx, 701, "2030-01-01T00:00:00Z", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].ExtID != "up_new" {
			t.Fatalf("счета человека: %+v", list)
		}
	})
}

// Заявка на пополнение переводом: назначение и сумма переживают запись,
// исправленная админом сумма сохраняется, в «уже платил» пополнение не идёт.
func TestP2PTopUpRequestFields(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		const u int64 = 1000000001
		_ = st.UpsertUser(ctx, u)
		r := &model.P2PRequest{TelegramID: u, Price: "500", Status: model.P2PSubmitted, Card: "CARD",
			Purpose: model.P2PPurposeTopUp, Kopecks: 50000}
		if err := st.CreateP2PRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
		got, err := st.GetP2PRequest(ctx, r.ID)
		if err != nil || got == nil || !got.IsTopUp() || got.Kopecks != 50000 {
			t.Fatalf("заявка: %+v %v", got, err)
		}
		if ok, err := st.SetP2PAmount(ctx, r.ID, "449.90", 44990); err != nil || !ok {
			t.Fatalf("сумма не изменена: %v %v", ok, err)
		}
		// Запись заявки со старой копией (чек в ту же секунду) сумму не
		// откатывает.
		got.Status = model.P2PApproved
		if err := st.UpdateP2PRequest(ctx, got); err != nil {
			t.Fatal(err)
		}
		if g, _ := st.GetP2PRequest(ctx, r.ID); g == nil || g.Kopecks != 44990 || g.Price != "449.90" {
			t.Fatalf("исправленная сумма не сохранилась: %+v", g)
		}
		if ok, _ := st.SetP2PAmount(ctx, r.ID, "1", 100); ok {
			t.Fatal("сумма решённой заявки изменилась")
		}
		buy := &model.P2PRequest{TelegramID: u, Months: 1, Price: "150", Status: model.P2PSubmitted}
		_ = st.CreateP2PRequest(ctx, buy)
		if ok, _ := st.SetP2PAmount(ctx, buy.ID, "1", 100); ok {
			t.Fatal("сумма заявки на покупку изменилась")
		}
		if ok, err := st.HasApprovedPurchase(ctx, u); err != nil || ok {
			t.Fatalf("пополнение засчитано покупкой: %v %v", ok, err)
		}
		snap, err := st.Export(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range snap.P2P {
			if p.ID == r.ID && p.IsTopUp() && p.Kopecks == 44990 {
				found = true
			}
		}
		if !found {
			t.Fatal("выгрузка потеряла назначение или сумму заявки")
		}
	})
}

// Ключ ссылки тарифа хранится и переживает обновление строки.
func TestPlanLinkKeyRoundTrip(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx := context.Background()
		p := &model.Plan{Code: "lnkplan", Name: "По ссылке", Availability: model.PlanAvailLink}
		if err := st.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
		if got, _ := st.GetPlan(ctx, "lnkplan"); got == nil || got.LinkKey != "" {
			t.Fatalf("новый тариф без ключа: %+v", got)
		}
		p.LinkKey = "k2k2k2k2k2k2"
		if err := st.SavePlan(ctx, p); err != nil {
			t.Fatal(err)
		}
		got, _ := st.GetPlan(ctx, "lnkplan")
		if got == nil || got.LinkKey != "k2k2k2k2k2k2" {
			t.Fatalf("ключ ссылки не сохранился: %+v", got)
		}
		list, _ := st.ListPlans(ctx)
		if len(list) != 1 || list[0].LinkKey != "k2k2k2k2k2k2" {
			t.Fatalf("ключ ссылки потерян в списке: %+v", list)
		}
	})
}
