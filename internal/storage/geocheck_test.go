package storage

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"remnabot/internal/model"
)

func TestGeoReports(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		b := baseOf(t, st)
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
			if err := b.SetGeoWatch(ctx, id, service, on, "2026-12-25T09:00:00Z"); err != nil {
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
		if all, err := b.GeoWatchers(ctx); err != nil || len(all) != 2 || len(all[two]) != 1 || all[two]["netflix"] != "2026-12-25T09:00:00Z" {
			t.Fatalf("все: %v %v", all, err)
		}
		// Разослано одному; метка назад не двигается.
		for _, at := range []string{"2026-12-25T10:00:00Z", "2026-12-25T08:00:00Z"} {
			if err := b.SetGeoSeen(ctx, one, at); err != nil {
				t.Fatal(err)
			}
		}
		if all, err := b.GeoWatchers(ctx); err != nil || all[one]["claude"] != "2026-12-25T10:00:00Z" || all[two]["netflix"] != "2026-12-25T09:00:00Z" {
			t.Fatalf("метки: %+v %v", all, err)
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

// История проверок: пишется вместе с отчётом, точка не двоится, старое и история
// удалённой ноды убираются.
func TestGeoHistory(t *testing.T) {
	eachStore(t, func(t *testing.T, st Storage) {
		ctx, b := context.Background(), baseOf(t, st)
		risk := 40
		point := func(node, at string) model.GeoPoint {
			return model.GeoPoint{NodeUUID: node, CheckedAt: at, IP: "198.51.100.1", Type: "hosting", Risk: &risk, Flags: []string{"vpn"},
				Changes: []model.GeoChange{{Item: "services:spotify", Was: model.GeoAnswer{State: "yes", Country: "de"}, Now: model.GeoAnswer{State: "no", Country: "nl"}}}}
		}
		save := func(node, at string, points ...model.GeoPoint) {
			t.Helper()
			if err := b.SaveGeoReport(ctx, &model.GeoReport{NodeUUID: node, CheckedAt: at}, points...); err != nil {
				t.Fatal(err)
			}
		}
		times := func(points []model.GeoPoint) string {
			var out []string
			for _, p := range points {
				out = append(out, p.NodeUUID+p.CheckedAt[5:10])
			}
			return strings.Join(out, " ")
		}
		history := func(limit int) map[string][]model.GeoPoint {
			t.Helper()
			m, err := b.ListGeoPoints(ctx, limit)
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		unsent := func() string {
			t.Helper()
			list, err := b.UnsentGeoPoints(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return times(list)
		}
		save("a", "2026-06-02T10:00:00Z", point("a", "2026-06-01T10:00:00Z"), point("a", "2026-06-02T10:00:00Z"))
		// Прошлая проверка уже записана — второй раз не пишется.
		save("a", "2026-06-03T10:00:00Z", point("a", "2026-06-02T10:00:00Z"), point("a", "2026-06-03T10:00:00Z"))
		save("b", "2026-06-04T10:00:00Z", point("b", "2026-06-04T10:00:00Z"))
		if got := times(history(9)["a"]); got != "a06-03 a06-02 a06-01" {
			t.Fatalf("история: %s", got)
		}
		if h := history(2); times(h["a"]) != "a06-03 a06-02" || times(h["b"]) != "b06-04" {
			t.Fatalf("последние две: %+v", h)
		}
		if got, want := history(1)["b"][0], point("b", "2026-06-04T10:00:00Z"); !reflect.DeepEqual(got, want) {
			t.Fatalf("точка: %+v", got)
		}
		if got := unsent(); got != "a06-01 a06-02 a06-03 b06-04" {
			t.Fatalf("не разослано: %s", got)
		}
		if err := b.MarkGeoSent(ctx, "2026-06-03T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
		if got := unsent(); got != "b06-04" {
			t.Fatalf("после рассылки: %s", got)
		}
		if err := b.DeleteGeoReport(ctx, "b"); err != nil {
			t.Fatal(err)
		}
		if h := history(9); len(h) != 1 || unsent() != "" {
			t.Fatalf("после удаления ноды: %+v", h)
		}
		// 180 дней от 30 ноября — 3 июня.
		save("c", "2026-11-30T10:00:00Z", point("c", "2026-11-30T10:00:00Z"))
		if h := history(9); times(h["a"]) != "a06-03" || len(h["c"]) != 1 {
			t.Fatalf("чистка: %+v", h)
		}
		// Не записался отчёт — нет и точки.
		if err := b.SaveGeoReport(ctx, &model.GeoReport{CheckedAt: "2026-12-01T10:00:00Z"}, point("d", "2026-12-01T10:00:00Z")); err == nil || len(history(9)["d"]) != 0 {
			t.Fatalf("точка без отчёта: %v", err)
		}
	})
}
