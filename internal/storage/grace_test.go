package storage

import (
	"context"
	"testing"

	"remnabot/internal/model"
)

func TestGraceRoundTrip(t *testing.T) {
	st := openSQLiteTest(t)
	ctx := context.Background()
	three := 3
	g := &model.GraceState{
		TelegramID: 7, PaidExpire: "2026-12-01T00:00:00Z", GraceUntil: "2026-12-08T00:00:00Z", StartedAt: "2026-12-01T00:01:00Z",
		Orig:    model.GraceParams{Squads: []string{"a"}, SquadsSet: true, Traffic: 10, Strategy: "MONTH", HWID: &three, HWIDSet: true},
		Applied: model.GraceParams{Squads: []string{"g"}, SquadsSet: true, Traffic: 1, Strategy: "NO_RESET"},
	}
	if err := st.SaveGrace(ctx, g); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetGrace(ctx, 7)
	if err != nil || got == nil || !got.Active() || got.Orig.HWID == nil || *got.Orig.HWID != 3 || got.Applied.Squads[0] != "g" || got.GraceUntil != g.GraceUntil {
		t.Fatalf("чтение: %+v %v", got, err)
	}
	if n, _ := st.CountActiveGraces(ctx); n != 1 {
		t.Fatalf("активных %d", n)
	}
	if err := st.EndGrace(ctx, 7, "2026-12-08T00:02:00Z"); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountActiveGraces(ctx); n != 0 {
		t.Fatalf("активных после конца %d", n)
	}
	if err := st.PurgeEndedGraces(ctx, "2026-12-09T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetGrace(ctx, 7); got != nil {
		t.Fatalf("завершённый грейс не убран: %+v", got)
	}
	if none, err := st.GetGrace(ctx, 8); none != nil || err != nil {
		t.Fatalf("нет строки: %+v %v", none, err)
	}
}
