package app

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

type failMoneyAuditStore struct {
	storage.Storage
	topUpErr, rollbackErr, paymentErr error
}

func (s *failMoneyAuditStore) AddPaymentAndBalance(ctx context.Context, payment *model.Payment, kopecks int64) error {
	if s.topUpErr != nil {
		return s.topUpErr
	}
	return s.Storage.AddPaymentAndBalance(ctx, payment, kopecks)
}

func (s *failMoneyAuditStore) UpdateP2PRequest(ctx context.Context, req *model.P2PRequest) error {
	if req.Status == model.P2PSubmitted && s.rollbackErr != nil {
		return s.rollbackErr
	}
	return s.Storage.UpdateP2PRequest(ctx, req)
}

func (s *failMoneyAuditStore) AddPayment(ctx context.Context, payment *model.Payment) error {
	if s.paymentErr != nil {
		return s.paymentErr
	}
	return s.Storage.AddPayment(ctx, payment)
}

func TestTelegramP2PAuditSeparatesConfirmedRollbackFromPartialDecision(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	first := model.P2PRequest{ID: 210, TelegramID: -10, Status: model.P2PSubmitted, Price: "100", Purpose: model.P2PPurposeTopUp, Kopecks: 10000}
	second := model.P2PRequest{ID: 211, TelegramID: -11, Status: model.P2PSubmitted, Price: "150", Purpose: model.P2PPurposeTopUp, Kopecks: 15000}
	for _, r := range []*model.P2PRequest{&first, &second} {
		if err := st.UpsertUser(ctx, r.TelegramID); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateP2PRequest(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	fixture := &failMoneyAuditStore{Storage: st, topUpErr: errors.New("ledger unavailable")}
	a.store = fixture
	a.handleCallback(ctx, cb(admin, "adm:pok:210"))
	if req, err := st.GetP2PRequest(ctx, first.ID); err != nil || req == nil || req.Status != model.P2PSubmitted {
		t.Fatalf("rolled-back request: %+v, %v", req, err)
	}
	fixture.rollbackErr = errors.New("request rollback unavailable")
	a.handleCallback(ctx, cb(admin, "adm:pok:210"))
	if req, err := st.GetP2PRequest(ctx, first.ID); err != nil || req == nil || req.Status != model.P2PApproved {
		t.Fatalf("partially approved request: %+v, %v", req, err)
	}
	fixture.paymentErr = errors.New("could not append payment history")
	a.handleCallback(ctx, cb(admin, "adm:pno:211"))
	a.handleMessage(ctx, privText(admin, "private reason belongs in payment history only"))
	if req, err := st.GetP2PRequest(ctx, second.ID); err != nil || req == nil || req.Status != model.P2PRejected {
		t.Fatalf("partially rejected request: %+v, %v", req, err)
	}
	rows, total, err := st.ListAdminAudit(ctx, 20, 0)
	want := []struct {
		action, target string
		status         int
	}{
		{"input:p2p_reject", "", telegramAuditPartial},
		{"adm:pno", "211", 0},
		{"adm:pok", "210", telegramAuditPartial},
		{"adm:pok", "210", telegramAuditFailed},
	}
	if err != nil || total != len(want) || len(rows) != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", rows, total, err)
	}
	for i, row := range rows {
		if row.Action != want[i].action || row.Target != want[i].target || row.Status != want[i].status {
			t.Errorf("entry %d: %+v, want %+v", i, row, want[i])
		}
	}
}

func TestTelegramGrantAuditDistinguishesStoredGrantFromMissingHistory(t *testing.T) {
	a, messenger, st := bkTestApp(t)
	ctx := context.Background()
	_, panel := newGrantPanel(t, time.Now().UTC().Add(20*24*time.Hour).Format(time.RFC3339))
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: panel.URL, APIToken: "fixture"})
	if err := st.UpsertUser(ctx, grantUser); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePlan(ctx, &model.Plan{
		Code: "vip", Name: "Audit plan", Enabled: true,
		Durations: []model.PlanDuration{{Months: 1, Base: "450"}},
	}); err != nil {
		t.Fatal(err)
	}
	admin := a.cfg.AdminID
	id := strconv.FormatInt(grantUser, 10)
	grant := func() string {
		a.handleCallback(ctx, cb(admin, "usr:gr:"+id))
		a.handleCallback(ctx, cb(admin, "usr:grp:"+id+":"+planEditHash("vip")))
		a.handleCallback(ctx, cb(admin, "usr:grt:"+id+":1"))
		nonce := grantNonce(t, messenger)
		a.handleCallback(ctx, cb(admin, "usr:grok:"+id+":"+nonce))
		return nonce
	}
	a.store = &failMoneyAuditStore{Storage: st, paymentErr: errors.New("ledger unavailable")}
	unconfirmed := grant()
	if paid, err := st.PaymentByExtID(ctx, grantExtID(grantUser, unconfirmed)); err != nil || paid {
		t.Fatalf("failed payment write unexpectedly committed: %v, %v", paid, err)
	}
	a.store = st
	confirmed := grant()
	if paid, err := st.PaymentByExtID(ctx, grantExtID(grantUser, confirmed)); err != nil || !paid {
		t.Fatalf("completed grant missing: %v, %v", paid, err)
	}
	rows, total, err := st.ListAdminAudit(ctx, 20, 0)
	if err != nil || total != 2 || len(rows) != 2 || rows[0].Status != telegramAuditOK || rows[1].Status != telegramAuditPartial {
		t.Fatalf("audit: %+v, total=%d, err=%v", rows, total, err)
	}
	for _, row := range rows {
		if row.Action != "usr:grok" || row.Target != id {
			t.Errorf("unexpected grant audit target: %+v", row)
		}
	}
}

func TestTelegramWalletPromoAndWhitelistAuditRecordsPersistedOutcomes(t *testing.T) {
	a, _, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	a.handleCallback(ctx, cb(admin, "wal:forecast"))
	a.store = configSaveFailureStore{st}
	a.handleCallback(ctx, cb(admin, "wal:topup"))
	if !a.topUpEnabled() || a.forecastShown() {
		t.Fatal("wallet state did not match persisted settings")
	}
	a.store = st
	a.handleCallback(ctx, cb(admin, "pr:add"))
	a.handleMessage(ctx, privText(admin, "FIXTURE balance 10 5 7"))
	if p, err := st.GetPromo(ctx, "FIXTURE"); err != nil || p == nil || p.MaxUses != 5 {
		t.Fatalf("created promo: %+v, %v", p, err)
	}
	a.handleCallback(ctx, cb(admin, "pr:add"))
	a.handleMessage(ctx, privText(admin, "INVALID balance 10 unlimited"))
	if p, err := st.GetPromo(ctx, "INVALID"); err != nil || p != nil {
		t.Fatalf("malformed limit unexpectedly created a promo: %+v, %v", p, err)
	}
	a.handleCallback(ctx, cb(admin, "pr:del:FIXTURE"))
	a.handleCallback(ctx, cb(admin, "usr:wladd"))
	a.handleMessage(ctx, privText(admin, "991 invalid"))
	a.handleCallback(ctx, cb(admin, "usr:wldel:991"))
	if exists, err := st.IsWhitelistID(ctx, 991); err != nil || exists {
		t.Fatalf("removed whitelist ID: %v, %v", exists, err)
	}
	if p, err := st.GetPromo(ctx, "FIXTURE"); err != nil || p != nil {
		t.Fatalf("deleted promo: %+v, %v", p, err)
	}
	rows, total, err := st.ListAdminAudit(ctx, 20, 0)
	want := []struct {
		action, target string
		status         int
	}{
		{"usr:wldel", "991", telegramAuditOK},
		{"input:wl_add", "", telegramAuditPartial},
		{"pr:del", "", telegramAuditOK},
		{"input:promo_create", "", telegramAuditFailed},
		{"input:promo_create", "", telegramAuditOK},
		{"wal:topup", "", telegramAuditFailed},
		{"wal:forecast", "", telegramAuditOK},
	}
	if err != nil || total != len(want) || len(rows) != len(want) {
		t.Fatalf("audit: %+v, total=%d, err=%v", rows, total, err)
	}
	for i, row := range rows {
		if row.Action != want[i].action || row.Target != want[i].target || row.Status != want[i].status {
			t.Errorf("entry %d: %+v, want %+v", i, row, want[i])
		}
	}
}
