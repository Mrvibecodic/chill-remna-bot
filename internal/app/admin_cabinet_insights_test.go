package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

func insightUsers(t *testing.T, st storage.Storage, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if err := st.UpsertUser(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAdminUsersListPlanSortAndCSV(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	insightUsers(t, st, 1, 2, 3)
	soon := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	later := time.Now().Add(240 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	for id, exp := range map[int64]string{1: later, 2: soon, 3: past} {
		if err := st.SetSubExpiry(ctx, id, exp, "sub"); err != nil {
			t.Fatal(err)
		}
		if err := st.SetUserSnapshot(ctx, id, &model.PlanSnapshot{Code: "pro", Name: "Про", Months: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddBalance(ctx, 3, 50000); err != nil {
		t.Fatal(err)
	}
	ids := func(q model.AdminUsersQuery) []string {
		rows, total, err := a.AdminWebUsersList(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if total != len(rows) {
			t.Fatalf("total %d, rows %d", total, len(rows))
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	// На тарифе — только с действующей подпиской; раньше кончается — выше.
	if got := strings.Join(ids(model.AdminUsersQuery{Plan: "pro", Sort: model.AdminUsersSortExpires}), ","); got != "2,1" {
		t.Fatalf("plan+expires: %s", got)
	}
	if got := ids(model.AdminUsersQuery{Sort: model.AdminUsersSortBalance}); got[0] != "3" {
		t.Fatalf("balance: %v", got)
	}
	rows, _, err := a.AdminWebUsersList(ctx, model.AdminUsersQuery{Plan: "pro"})
	if err != nil || rows[0].Plan != "Про" || rows[0].CreatedAt == "" {
		t.Fatalf("row: %+v %v", rows, err)
	}
	if _, _, err := a.AdminWebUsersList(ctx, model.AdminUsersQuery{Sort: "random"}); err == nil {
		t.Fatal("unknown sort accepted")
	}
	data, n, total, err := a.AdminWebUsersCSV(ctx, model.AdminUsersQuery{Filter: model.AdminUsersExpired})
	if err != nil || n != 1 || total != 1 || !strings.Contains(string(data), "\n3,") || !strings.Contains(string(data), ",expired,") || !strings.Contains(string(data), "500") {
		t.Fatalf("csv: %q %d %d %v", data, n, total, err)
	}
}

func TestAdminPaymentsFilteredByKindAndDates(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	insightUsers(t, st, 1)
	for _, p := range []model.Payment{
		{TelegramID: 1, Method: model.PayMethodYooKassa, Months: 1, Amount: "100", Status: model.PaymentPaid, CreatedAt: "2026-11-10T10:00:00Z"},
		{TelegramID: 1, Method: model.PayMethodYooKassa, Months: 0, Amount: "300", Status: model.PaymentPaid, CreatedAt: "2026-11-20T10:00:00Z"},
		{TelegramID: 1, Method: model.PayMethodGrant, Months: 1, Status: model.PaymentPaid, CreatedAt: "2026-11-21T10:00:00Z"},
	} {
		if err := st.AddPayment(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	items, total, truncated, err := a.AdminWebPaymentsFiltered(ctx, model.PaymentFilter{Kind: "topup"}, 0)
	if err != nil || total != 1 || truncated || items[0].Amount != "300" || items[0].Kind != "topup" {
		t.Fatalf("kind: %+v %d %v", items, total, err)
	}
	if _, total, _, err = a.AdminWebPaymentsFiltered(ctx, model.PaymentFilter{From: "2026-11-15", To: "2026-11-20"}, 0); err != nil || total != 1 {
		t.Fatalf("dates: %d %v", total, err)
	}
	if _, total, _, err = a.AdminWebPaymentsFiltered(ctx, model.PaymentFilter{Method: model.PayMethodGrant}, 0); err != nil || total != 1 {
		t.Fatalf("method: %d %v", total, err)
	}
	for _, bad := range []model.PaymentFilter{{Status: "x"}, {Kind: "x"}, {Method: "A;"}, {From: "2026-13-01"}, {From: "2026-11-20", To: "2026-11-01"}} {
		if _, _, _, err := a.AdminWebPaymentsFiltered(ctx, bad, 0); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestGraceOutcomeStats(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	insightUsers(t, st, 1, 2, 3)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	// 1 — оплатил во время грейса, 2 — выдан срок без оплаты, 3 — истёк.
	if err := st.AddPayment(ctx, &model.Payment{TelegramID: 1, Method: model.PayMethodYooKassa, Months: 1, Amount: "100", Status: model.PaymentPaid, CreatedAt: at(-48 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	a.logGraceOutcome(ctx, &model.GraceState{TelegramID: 1, StartedAt: at(-72 * time.Hour), EndedAt: at(-47 * time.Hour)}, model.GraceGranted)
	a.logGraceOutcome(ctx, &model.GraceState{TelegramID: 2, StartedAt: at(-72 * time.Hour), EndedAt: at(-24 * time.Hour)}, model.GraceGranted)
	a.logGraceOutcome(ctx, &model.GraceState{TelegramID: 3, StartedAt: at(-60 * 24 * time.Hour), EndedAt: at(-50 * 24 * time.Hour)}, model.GraceExpired)
	if err := st.SaveGrace(ctx, &model.GraceState{TelegramID: 3, PaidExpire: at(-time.Hour), GraceUntil: at(72 * time.Hour), StartedAt: at(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	g := a.AdminWebGrace(ctx)
	if g.Stats30 == nil || g.StatsAll == nil {
		t.Fatalf("no stats: %+v", g)
	}
	if *g.Stats30 != (model.AdminGraceStats{Started: 3, Paid: 1, Renewed: 1}) {
		t.Fatalf("30 days: %+v", *g.Stats30)
	}
	if *g.StatsAll != (model.AdminGraceStats{Started: 4, Paid: 1, Renewed: 1, Expired: 1}) {
		t.Fatalf("all: %+v", *g.StatsAll)
	}
}

func TestAdminAnalyticsPeriodExtras(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	insightUsers(t, st, 1, 2, 3, 4, 9)
	// События — до часа назад: сразу после полуночи это ещё вчера.
	from := time.Now().Add(-time.Hour).In(displayTZ).Format(time.DateOnly)
	to := time.Now().In(displayTZ).Format(time.DateOnly)
	stamp := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	if err := st.SetReferredBy(ctx, 1, 9); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateInvite(ctx, &model.Invite{Code: "777"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.RedeemInvite(ctx, "777", 2); err != nil || !ok {
		t.Fatalf("invite: %v %v", ok, err)
	}
	if err := st.SetTrialUsed(ctx, 3, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSubExpiry(ctx, 4, time.Now().Add(-30*time.Minute).UTC().Format(time.RFC3339), "sub"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []model.Payment{
		{TelegramID: 1, Method: model.PayMethodYooKassa, Months: 1, Amount: "100", Status: model.PaymentPaid, CreatedAt: stamp},
		{TelegramID: 2, Method: model.PayMethodStars, Months: 1, Amount: "50 ⭐", Status: model.PaymentPaid, CreatedAt: stamp},
		{TelegramID: 3, Method: model.PayMethodYooKassa, Months: 1, Amount: "200", Status: model.PaymentPaid, CreatedAt: stamp},
		{TelegramID: 3, Method: model.PayMethodYooKassa, Months: 1, Amount: "70", Status: model.PaymentRefunded, CreatedAt: stamp},
	} {
		if err := st.AddPayment(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	d, err := a.AdminWebAnalyticsPeriod(ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Methods) != 2 || d.Methods[0].Method != model.PayMethodYooKassa || d.Methods[0].Amount != 300 || d.Methods[0].Payments != 2 {
		t.Fatalf("methods: %+v", d.Methods)
	}
	if len(d.Other) != 1 || d.Other[0].Currency != "⭐" || d.Other[0].Amount != 50 {
		t.Fatalf("other: %+v", d.Other)
	}
	if d.Refunds != 1 || d.RefundsRub != 70 {
		t.Fatalf("refunds: %d %v", d.Refunds, d.RefundsRub)
	}
	if d.SourceRef != 1 || d.SourceInvite != 1 || d.SourceSelf != 1 {
		t.Fatalf("sources: %+v", d.AdminAnalyticsExtra)
	}
	if d.Trials != 1 || d.TrialsPaid != 1 || d.Churned != 1 {
		t.Fatalf("trials/churn: %+v", d.AdminAnalyticsExtra)
	}
}

func TestAdminDashboardSignalsAndOrigins(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	insightUsers(t, st, 1, 2, 3)
	soon := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	sooner := time.Now().Add(30 * time.Minute).UTC().Format(time.RFC3339)
	_ = st.SetSubExpiry(ctx, 1, soon, "sub")
	_ = st.SetSubExpiry(ctx, 2, sooner, "sub")
	if err := st.SetAutoPay(ctx, &model.AutoPay{TelegramID: 1, Method: model.PayMethodYooKassa, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateAutoPayResult(ctx, 1, "", "", 2, "declined"); err != nil {
		t.Fatal(err)
	}
	a.cfg.Commit = "aaaa111"
	a.botCfg.UpdateCheck = model.UpdateCheckConfig{Enabled: true, LastSeenAt: "bbbb222", SeenFrom: "aaaa111"}
	d, err := a.AdminWebDashboard(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.NewToday != 3 || d.New7 != 3 || d.AutoPayFailed != 1 || !d.UpdateAvailable {
		t.Fatalf("signals: %+v", d.AdminDashboardExtra)
	}
	if len(d.ExpiringSoon) != 2 || d.ExpiringSoon[0].User.ID != "2" {
		t.Fatalf("expiring: %+v", d.ExpiringSoon)
	}

	if err := st.SetReferredBy(ctx, 3, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordAccessRequest(ctx, model.AdminAccessRequestCabinet, 3); err != nil {
		t.Fatal(err)
	}
	items, _, err := a.AdminWebAccessRequests(ctx, model.AdminAccessRequestCabinet, 0)
	if err != nil || len(items) != 1 || items[0].Referrer == nil || items[0].Referrer.ID != "1" || items[0].JoinedAt == "" {
		t.Fatalf("origins: %+v %v", items, err)
	}
}

func TestAdminAuditFilterMoscowDays(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	if err := st.AddAdminAudit(ctx, 7, "web", "POST /api/admin/users/{id}/extend", "1", 200); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(displayTZ).Format(time.DateOnly)
	yesterday := time.Now().In(displayTZ).AddDate(0, 0, -1).Format(time.DateOnly)
	for _, tc := range []struct {
		f    model.AdminAuditFilter
		want int
	}{
		{model.AdminAuditFilter{From: today, To: today}, 1},
		{model.AdminAuditFilter{To: yesterday}, 0},
		{model.AdminAuditFilter{From: today, UserID: 1}, 1},
		{model.AdminAuditFilter{ActorID: 8}, 0},
	} {
		_, total, err := a.AdminWebAuditFiltered(ctx, tc.f, 0)
		if err != nil || total != tc.want {
			t.Fatalf("%+v: %d %v", tc.f, total, err)
		}
	}
	for _, bad := range []model.AdminAuditFilter{{Source: "x"}, {From: "2026-02-30"}, {From: today, To: yesterday}} {
		if _, _, err := a.AdminWebAuditFiltered(ctx, bad, 0); !errors.Is(err, model.ErrAdminBadQuery) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	if _, _, err := a.AdminWebUsersList(ctx, model.AdminUsersQuery{Sort: "x"}); !errors.Is(err, model.ErrAdminBadQuery) {
		t.Fatalf("sort: %v", err)
	}
}

func TestInviteNoteCountsLetters(t *testing.T) {
	a, _, _ := bkTestApp(t)
	ctx := context.Background()
	note := strings.Repeat("я", 200)
	inv, _, err := a.AdminWebCreateInvite(ctx, 0, 0, "  "+note+"  ")
	if err != nil || inv.Note != note {
		t.Fatalf("200 letters: %q %v", inv.Note, err)
	}
	if _, _, err := a.AdminWebCreateInvite(ctx, 0, 0, note+"я"); err == nil {
		t.Fatal("201 letters accepted")
	}
}

// После обновления последняя увиденная сборка — от прошлой проверки, сделанной
// старой сборкой: обновления нет, пока новая сборка сама не проверит.
func TestDashboardUpdateAfterSelfUpdate(t *testing.T) {
	a, _, _ := bkTestApp(t)
	ctx := context.Background()
	a.cfg.Commit = "cccc333"
	a.botCfg.UpdateCheck = model.UpdateCheckConfig{Enabled: true, LastSeenAt: "cccc333", SeenFrom: "aaaa111"}
	if d, err := a.AdminWebDashboard(ctx); err != nil || d.UpdateAvailable {
		t.Fatalf("updated to the seen build: %v %v", d.UpdateAvailable, err)
	}
	a.botCfg.UpdateCheck = model.UpdateCheckConfig{Enabled: true, LastSeenAt: "bbbb222", SeenFrom: "aaaa111"}
	if d, err := a.AdminWebDashboard(ctx); err != nil || d.UpdateAvailable {
		t.Fatalf("stale check from the old build: %v %v", d.UpdateAvailable, err)
	}
	// Проверка, сделанная этой сборкой, записывает, кто видел.
	a.setUpdateSeen(ctx, "dddd444")
	if u := a.botCfg.UpdateCheck; u.LastSeenAt != "dddd444" || u.SeenFrom != "cccc333" {
		t.Fatalf("seen: %+v", u)
	}
	if d, err := a.AdminWebDashboard(ctx); err != nil || !d.UpdateAvailable {
		t.Fatalf("newer build seen by this one: %v %v", d.UpdateAvailable, err)
	}
}
