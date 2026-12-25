package storage

import (
	"context"
	"os"
	"slices"
	"testing"

	"remnabot/internal/model"
)

func TestGeoReports(t *testing.T) {
	check := func(t *testing.T, b *base) {
		ctx := context.Background()
		one := func() model.GeoReport {
			t.Helper()
			list, err := b.ListGeoReports(ctx)
			if err != nil || len(list) != 1 {
				t.Fatalf("отчёты: %+v %v", list, err)
			}
			return list[0]
		}
		// Первая же попытка не удалась: строка есть, отчёта нет.
		if err := b.SaveGeoFailure(ctx, "n1", "2026-12-25T10:00:00Z", "нет связи"); err != nil {
			t.Fatal(err)
		}
		if r := one(); r.CheckedAt != "" || r.Error != "нет связи" || r.TriedAt != "2026-12-25T10:00:00Z" || len(r.Blocks) != 0 {
			t.Fatalf("сбой: %+v", r)
		}
		ok := &model.GeoReport{NodeUUID: "n1", CheckedAt: "2026-12-25T11:00:00Z", Detail: []byte(`{"tool":"0.3.0"}`),
			Blocks: map[string][]model.GeoItem{model.GeoBlockServices: {{ID: "google", Name: "Google", Country: "nl"}}}}
		if err := b.SaveGeoReport(ctx, ok); err != nil {
			t.Fatal(err)
		}
		if r := one(); r.Error != "" || r.CheckedAt != ok.CheckedAt || r.TriedAt != ok.CheckedAt || r.Blocks[model.GeoBlockServices][0].Country != "nl" {
			t.Fatalf("отчёт: %+v", r)
		}
		// Сбой следующей проверки прежний отчёт не стирает.
		if err := b.SaveGeoFailure(ctx, "n1", "2027-01-01T10:00:00Z", "таймаут"); err != nil {
			t.Fatal(err)
		}
		if r := one(); r.Error != "таймаут" || r.CheckedAt != ok.CheckedAt || len(r.Blocks) != 1 {
			t.Fatalf("после сбоя: %+v", r)
		}
		if d, err := b.GeoReportDetail(ctx, "n1"); err != nil || string(d) != `{"tool":"0.3.0"}` {
			t.Fatalf("полный отчёт после сбоя: %s %v", d, err)
		}
		if d, err := b.GeoReportDetail(ctx, "нет"); err != nil || d != nil {
			t.Fatalf("полный отчёт неизвестной ноды: %s %v", d, err)
		}
		if err := b.DeleteGeoReport(ctx, "n1"); err != nil {
			t.Fatal(err)
		}
		if list, err := b.ListGeoReports(ctx); err != nil || len(list) != 0 {
			t.Fatalf("после удаления: %+v %v", list, err)
		}
	}
	t.Run("sqlite", func(t *testing.T) { check(t, baseOf(t, openSQLiteTest(t))) })
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("TEST_POSTGRES_DSN не задан")
		}
		st, err := Open(model.DBPostgres, dsn, testCrypter(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		if err := st.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
		b := baseOf(t, st)
		if _, err := b.db.Exec("DELETE FROM geo_reports"); err != nil {
			t.Fatal(err)
		}
		check(t, b)
	})
}

// «Мои сервисы»: повторная отметка не двоится, номер вида 2^33 помещается,
// удаление и перенос аккаунта забирают отметки с собой.
func TestGeoWatch(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx, b := context.Background(), baseOf(t, st)
		const one, two = int64(1000000001), int64(8589934592)
		set := func(id int64, service string, on bool) {
			t.Helper()
			if err := b.SetGeoWatch(ctx, id, service, on); err != nil {
				t.Fatal(err)
			}
		}
		set(one, "spotify", true)
		set(one, "spotify", true)
		set(one, "claude", true)
		set(two, "netflix", true)
		set(two, "gone", true)
		set(two, "gone", false)
		if list, err := b.ListGeoWatch(ctx, one); err != nil || !slices.Equal(list, []string{"claude", "spotify"}) {
			t.Fatalf("отметки: %v %v", list, err)
		}
		if all, err := b.GeoWatchers(ctx); err != nil || len(all) != 2 || !slices.Equal(all[two], []string{"netflix"}) {
			t.Fatalf("все: %v %v", all, err)
		}
		if err := st.UpsertUser(ctx, one); err != nil {
			t.Fatal(err)
		}
		if err := b.MoveAccount(ctx, one, 1000000002); err != nil {
			t.Fatal(err)
		}
		if list, _ := b.ListGeoWatch(ctx, 1000000002); len(list) != 2 {
			t.Fatalf("после переноса: %v", list)
		}
		if err := st.DeleteUser(ctx, 1000000002); err != nil {
			t.Fatal(err)
		}
		if all, _ := b.GeoWatchers(ctx); len(all) != 1 {
			t.Fatalf("после удаления: %v", all)
		}
	})
}
