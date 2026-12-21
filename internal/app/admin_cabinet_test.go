package app

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"remnabot/internal/crypto"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func TestAdminPromoUsesSameParser(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	if err := a.AdminWebCreatePromo(context.Background(), "summer days 7 3 30"); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListPromos(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("promos=%v err=%v", items, err)
	}
	if items[0].Code != "SUMMER" || items[0].Kind != model.PromoKindDays || items[0].Value != 7 || items[0].MaxUses != 3 || items[0].ExpiresAt == "" {
		t.Fatalf("unexpected promo: %+v", items[0])
	}
	if err := a.AdminWebCreatePromo(context.Background(), "bad traffic 999999999"); err == nil {
		t.Fatal("excessive traffic accepted")
	}
	if err := a.AdminWebDeletePromo(context.Background(), "summer"); err != nil {
		t.Fatal(err)
	}
	items, err = store.ListPromos(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("delete: %v %v", items, err)
	}
}

func TestAdminSystemStatusWithoutPanel(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.botCfg = &model.BotConfig{Installed: true, DBKind: model.DBSQLite}
	status := a.AdminWebSystemStatus(context.Background())
	if !status.Configured || status.Database != model.DBSQLite || status.PanelAvailable || status.Resources.Cores == 0 || status.Resources.MemoryUsed == 0 || status.Resources.MemoryScope == "" {
		t.Fatalf("status=%+v", status)
	}
}

func TestSystemStatusIncludesEnabledProviders(t *testing.T) {
	cfg := &model.BotConfig{}
	cfg.CryptoBot.Enabled, cfg.Platega.Enabled, cfg.Heleket.Enabled, cfg.YooMoney.Enabled, cfg.Tribute.Enabled = true, true, true, true, true
	got := enabledMethods(cfg)
	for _, name := range []string{"Crypto Bot", "Platega", "Heleket", "ЮMoney", "Tribute"} {
		if !strings.Contains(got, name) {
			t.Fatalf("missing %q in %q", name, got)
		}
	}
}

func TestAdminUserTorrentReportsPagination(t *testing.T) {
	a, _, st := newTestApp(t)
	a.store = st
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		if err := st.AddTorrentReport(ctx, &model.TorrentReport{TelegramID: -123, IP: "192.0.2.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddTorrentReport(ctx, &model.TorrentReport{TelegramID: 999}); err != nil {
		t.Fatal(err)
	}
	first, total, err := a.AdminWebUserTorrentReports(ctx, -123, 0)
	if err != nil || total != 12 || len(first) != 10 || first[0].UserID != "-123" {
		t.Fatalf("first=%v total=%d err=%v", first, total, err)
	}
	last, total, err := a.AdminWebUserTorrentReports(ctx, -123, 1)
	if err != nil || total != 12 || len(last) != 2 {
		t.Fatalf("last=%v total=%d err=%v", last, total, err)
	}
	if _, _, err := a.AdminWebUserTorrentReports(ctx, 0, 0); err == nil {
		t.Fatal("zero id accepted")
	}
}

func TestAdminTorrentCounts(t *testing.T) {
	a, _, st := newTestApp(t)
	a.store = st
	ctx := context.Background()
	for _, at := range []time.Time{time.Now().UTC().Add(-time.Hour), time.Now().UTC().AddDate(0, 0, -40)} {
		if err := st.AddTorrentReport(ctx, &model.TorrentReport{TelegramID: 1, CreatedAt: at.Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	total, recent, err := a.AdminWebTorrentCounts(ctx)
	if err != nil || total != 2 || recent != 1 {
		t.Fatalf("total=%d recent=%d err=%v", total, recent, err)
	}
	reports, _, err := a.AdminWebTorrentReports(ctx, 0)
	if err != nil || len(reports) != 2 || reports[0].Last30Days != 1 || reports[1].Last30Days != 1 {
		t.Fatalf("reports=%+v err=%v", reports, err)
	}
}

func TestAdminAnalyticsPeriodMoscowBoundariesAndCurrency(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	for _, p := range []model.Payment{
		{TelegramID: 1, Method: model.PayMethodP2P, Status: model.PaymentPaid, Amount: "100 RUB", CreatedAt: "2026-01-01T21:00:00Z"},
		{TelegramID: 1, Method: model.PayMethodBalance, Status: model.PaymentPaid, Amount: "50 RUB", CreatedAt: "2026-01-02T10:00:00Z"},
		{TelegramID: 2, Method: model.PayMethodCryptoBot, Status: model.PaymentPaid, Amount: "5 USDT", CreatedAt: "2026-01-02T20:59:59Z"},
		{TelegramID: 3, Method: model.PayMethodP2P, Status: model.PaymentPaid, Amount: "500 RUB", CreatedAt: "2026-01-02T21:00:00Z"},
	} {
		if err := store.AddPayment(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	out, err := a.AdminWebAnalyticsPeriod(ctx, "2026-01-02", "2026-01-02")
	if err != nil || out.Payments != 3 || out.Payers != 2 || out.Revenue != 100 {
		t.Fatalf("result=%+v err=%v", out, err)
	}
	if _, err := a.AdminWebAnalyticsPeriod(ctx, "2026-01-03", "2026-01-02"); err == nil {
		t.Fatal("reversed dates accepted")
	}
}

func TestAdminResendSubscriptionDoesNotChangePaymentOrPanel(t *testing.T) {
	panel, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, msg, store := grantApp(t, srv.URL)
	ctx := context.Background()
	payment := model.Payment{TelegramID: grantUser, Method: model.PayMethodStars, Months: 1, Status: model.PaymentPaid}
	if err := store.AddPayment(ctx, &payment); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebResendSubscription(ctx, payment.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.joined(), "https://sub.example.com/x") || panel.patchCount() != 0 {
		t.Fatal("notification missing or panel modified")
	}
	rejected := model.Payment{TelegramID: grantUser, Method: model.PayMethodP2P, Months: 1, Status: model.PaymentRejected}
	if err := store.AddPayment(ctx, &rejected); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebResendSubscription(ctx, rejected.ID); err == nil {
		t.Fatal("rejected payment accepted")
	}
	for _, unsupported := range []model.Payment{
		{TelegramID: grantUser, Method: model.PayMethodP2P, Status: model.PaymentPaid},
		{TelegramID: grantUser, Method: model.PayMethodStars, Status: model.PaymentPaid, Snapshot: &model.PlanSnapshot{Kind: model.PlanKindTraffic, PackID: "pack"}},
	} {
		if err := store.AddPayment(ctx, &unsupported); err != nil {
			t.Fatal(err)
		}
		if err := a.AdminWebResendSubscription(ctx, unsupported.ID); err == nil {
			t.Fatal("non-subscription payment accepted")
		}
	}
	msg.kbFail = true
	if err := a.AdminWebResendSubscription(ctx, payment.ID); err == nil {
		t.Fatal("failed delivery reported as success")
	}
}

func TestAdminResendSubscriptionRejectsExpired(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	payment := model.Payment{TelegramID: grantUser, Method: model.PayMethodStars, Months: 1, Status: model.PaymentPaid}
	if err := store.AddPayment(context.Background(), &payment); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebResendSubscription(context.Background(), payment.ID); err == nil {
		t.Fatal("expired subscription accepted")
	}
}

func TestAdminResendReceiptReportsOriginalChargeWithoutCrediting(t *testing.T) {
	a, msg, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	const uid int64 = 555
	if err := store.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	payment := model.Payment{TelegramID: uid, Method: model.PayMethodCryptoBot, Amount: "5 USDT <x>", Status: model.PaymentPaid, CreatedAt: "2026-01-01T00:00:00Z"}
	if err := store.AddPayment(ctx, &payment); err != nil {
		t.Fatal(err)
	}
	before, _ := store.GetUser(ctx, uid)
	if err := a.AdminWebResendReceipt(ctx, payment.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := store.GetUser(ctx, uid)
	if before.Balance != after.Balance || !strings.Contains(msg.joined(), "5 USDT &lt;x&gt;") || !strings.Contains(msg.joined(), "Нового начисления не производилось") {
		t.Fatalf("unexpected notice or balance: %s", msg.joined())
	}
	rejected := model.Payment{TelegramID: uid, Method: model.PayMethodP2P, Status: model.PaymentRejected}
	if err := store.AddPayment(ctx, &rejected); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebResendReceipt(ctx, rejected.ID); err == nil {
		t.Fatal("rejected payment accepted")
	}
	msg.kbFail = true
	if err := a.AdminWebResendReceipt(ctx, payment.ID); err == nil {
		t.Fatal("failed delivery accepted")
	}
}

func TestTelegramPaymentNoticeRequiresCurrentConfirmation(t *testing.T) {
	a, msg, store := bkTestApp(t)
	ctx := context.Background()
	admin, uid := a.cfg.AdminID, int64(555)
	if err := store.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	payment := model.Payment{
		TelegramID: uid, Method: model.PayMethodStars, Status: model.PaymentPaid,
		Amount: "42 XTR", Snapshot: &model.PlanSnapshot{Kind: model.PlanKindTraffic, PackID: "extra", PackGB: 15},
	}
	if err := store.AddPayment(ctx, &payment); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(payment.ID, 10)
	prepare := func(scope string) string {
		t.Helper()
		a.handleCallback(ctx, cb(admin, "pay:notice:r:"+id+":0:"+scope))
		draft := a.getUI(admin).paymentNotice
		if draft == nil {
			t.Fatalf("confirmation missing for %s", scope)
		}
		return id + ":" + draft.token
	}
	old := prepare("u")
	a.handleCallback(ctx, cb(admin, "usr:pay:"+id+":0"))
	a.handleCallback(ctx, cb(admin, "pay:noticeok:"+old))
	canceled := prepare("a")
	a.handleCallback(ctx, cb(admin, "pay:noticeback:"+canceled))
	a.handleCallback(ctx, cb(admin, "pay:noticeok:"+canceled))
	current := prepare("u")
	a.handleCallback(ctx, cb(uid, "pay:noticeok:"+current))
	receipt := "за пакет трафика 15 ГБ"
	if strings.Contains(msg.joined(), receipt) {
		t.Fatal("receipt delivered before the administrator confirmed")
	}
	a.handleCallback(ctx, cb(admin, "pay:noticeok:"+current))
	a.handleCallback(ctx, cb(admin, "pay:noticeok:"+current))
	if got := strings.Count(msg.joined(), receipt); got != 1 {
		t.Fatalf("receipts sent %d times", got)
	}
	entries, _, err := store.ListAdminAudit(ctx, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	var delivered, refused int
	for _, entry := range entries {
		if entry.Action != "pay:noticeok" {
			continue
		}
		if entry.Target != id || entry.Source != "telegram" {
			t.Fatalf("unexpected audit record: %+v", entry)
		}
		switch entry.Status {
		case telegramAuditOK:
			delivered++
		case telegramAuditFailed:
			refused++
		}
	}
	if delivered != 1 || refused != 3 {
		t.Fatalf("audit delivered=%d refused=%d", delivered, refused)
	}
}

func TestAdminPaymentPackDetailsAndRefundNotice(t *testing.T) {
	a, msg, store := bkTestApp(t)
	ctx := context.Background()
	const uid int64 = 555
	if err := store.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	payment := model.Payment{
		TelegramID: uid, Method: model.PayMethodStars, Amount: "42 XTR", Status: model.PaymentPaid,
		CreatedAt: "2026-01-01T00:00:00Z",
		Snapshot: &model.PlanSnapshot{Code: "legacy-traffic", Name: "Legacy traffic", Kind: model.PlanKindTraffic,
			PackID: "extra", PackGB: 15, TrafficGB: 50, DeviceLimit: 3},
	}
	if err := store.AddPayment(ctx, &payment); err != nil {
		t.Fatal(err)
	}
	detail, err := a.AdminWebPayment(i18n.WithLanguage(ctx, "en"), payment.ID)
	if err != nil || detail == nil {
		t.Fatalf("payment detail=%+v err=%v", detail, err)
	}
	if detail.Kind != "pack" || detail.Term != "pack + 15 GB" || detail.PlanName != "Legacy traffic" ||
		!detail.CanResendReceipt || detail.CanResendSubscription {
		t.Fatalf("pack detail=%+v", detail)
	}
	if terms := strings.Join(detail.Terms, "\n"); !strings.Contains(terms, "50 GB") || !strings.Contains(terms, "Devices") || strings.Contains(terms, "<b>") {
		t.Fatalf("English plain-text terms=%q", terms)
	}
	refund := payment
	refund.Comment = packRefundComment
	if err := store.AddPayment(ctx, &refund); err != nil {
		t.Fatal(err)
	}
	detail, err = a.AdminWebPayment(ctx, refund.ID)
	if err != nil || detail == nil || detail.Kind != "pack_refund" || detail.CanResendSubscription {
		t.Fatalf("refund detail=%+v err=%v", detail, err)
	}
	before, err := store.GetUser(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebResendReceipt(ctx, refund.ID); err != nil {
		t.Fatal(err)
	}
	after, err := store.GetUser(ctx, uid)
	if err != nil || after.Balance != before.Balance {
		t.Fatalf("refund balance changed: before=%+v after=%+v err=%v", before, after, err)
	}
	if got := msg.joined(); !strings.Contains(got, "возврате стоимости невыданного пакета на баланс") || !strings.Contains(got, "42 XTR") {
		t.Fatalf("unexpected refund notice: %s", got)
	}
}

func TestAdminGrantPreviewCommitOnce(t *testing.T) {
	panel, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, _ := grantApp(t, srv.URL)
	preview, err := a.AdminWebGrantPreview(context.Background(), grantUser, "vip", "", 1, 0, "session")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Nonce == "" || preview.Snapshot == nil {
		t.Fatal("missing preview")
	}
	if _, err = a.AdminWebGrantCommit(context.Background(), grantUser, preview.Nonce, "other-session"); err == nil {
		t.Fatal("different session used the grant preview")
	}
	if _, err = a.AdminWebGrantCommit(context.Background(), grantUser, preview.Nonce, "session"); err != nil {
		t.Fatal(err)
	}
	patches := panel.patchCount()
	if patches == 0 {
		t.Fatal("panel was not updated")
	}
	if _, err = a.AdminWebGrantCommit(context.Background(), grantUser, preview.Nonce, "session"); err == nil {
		t.Fatal("replayed grant accepted")
	}
	if panel.patchCount() != patches {
		t.Fatal("replay updated panel")
	}
}

func TestAdminGrantPreviewRejectsChangedPlan(t *testing.T) {
	panel, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	preview, err := a.AdminWebGrantPreview(context.Background(), grantUser, "vip", "", 1, 0, "session")
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.GetPlan(context.Background(), "vip")
	if err != nil || p == nil {
		t.Fatal("missing plan")
	}
	p.TrafficGB++
	if err = store.SavePlan(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if _, err = a.AdminWebGrantCommit(context.Background(), grantUser, preview.Nonce, "session"); err == nil {
		t.Fatal("changed plan accepted")
	}
	if panel.patchCount() != 0 {
		t.Fatal("changed plan updated panel")
	}
}

func TestAdminUserDetailAndFlags(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, _ := grantApp(t, srv.URL)
	ctx := context.Background()
	if err := a.AdminWebSetWhitelist(ctx, grantUser, true); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetP2PApproval(ctx, grantUser, true); err != nil {
		t.Fatal(err)
	}
	d, err := a.AdminWebUserDetail(ctx, grantUser)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Whitelisted || !d.P2PApproved || d.SubscriptionState != "present" || d.User.ID != "555" {
		t.Fatalf("detail: %+v", d)
	}
	if err := a.AdminWebSetWhitelist(ctx, grantUser, false); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetP2PApproval(ctx, grantUser, false); err != nil {
		t.Fatal(err)
	}
	d, err = a.AdminWebUserDetail(ctx, grantUser)
	if err != nil || d.Whitelisted || d.P2PApproved {
		t.Fatalf("after removal: %+v %v", d, err)
	}
}

func TestAdminWebP2PDecisionClearsNotificationDeduplication(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	ctx := context.Background()
	const uid int64 = 555
	if err := store.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	for _, approved := range []bool{true, false} {
		a.p2pReqNotified = map[int64]time.Time{uid: time.Now()}
		if err := a.AdminWebSetP2PApproval(ctx, uid, approved); err != nil {
			t.Fatal(err)
		}
		if _, ok := a.p2pReqNotified[uid]; ok {
			t.Fatal("notification deduplication not cleared")
		}
		u, err := store.GetUser(ctx, uid)
		if err != nil || u == nil || u.P2PApproved != approved {
			t.Fatalf("user=%+v err=%v", u, err)
		}
	}
}

func TestAdminBroadcastRejectsUnknownSegmentsAndConsumedPreview(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	ctx := context.Background()
	if _, err := a.AdminWebBroadcastPreview(ctx, model.AdminBroadcastDraft{Text: "hello", Segments: []string{"p:does-not-exist"}}, "session-a"); err == nil {
		t.Fatal("unknown segment could target everyone")
	}
	preview, err := a.AdminWebBroadcastPreview(ctx, model.AdminBroadcastDraft{Text: "hello"}, "session-a")
	if err != nil {
		t.Fatal(err)
	}
	a.bcastRunning.Store(true)
	if err := a.AdminWebBroadcastStart(ctx, preview.Nonce, "session-a"); err == nil {
		t.Fatal("concurrent broadcast accepted")
	}
	a.bcastRunning.Store(false)
	if err := a.AdminWebBroadcastStart(ctx, preview.Nonce, "session-a"); err == nil {
		t.Fatal("consumed preview accepted")
	}
}

func TestAdminReferralValidationAndPersistence(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	ctx := context.Background()
	c := model.ReferralConfig{Enabled: true, BonusKind: model.ReferralBonusDays, BonusValue: 7, InviteeKind: model.ReferralBonusBalance, InviteeValue: 5, Percent: 10}
	if err := a.AdminWebSetReferral(ctx, c); err != nil {
		t.Fatal(err)
	}
	got := a.AdminWebReferral()
	if got.BonusValue != 7 || got.InviteeValue != 5 || got.Percent != 10 || !got.Enabled {
		t.Fatalf("got %+v", got)
	}
	stored, ok, err := store.LoadConfig(ctx)
	if err != nil || !ok || stored.Referral.BonusValue != 7 {
		t.Fatalf("not saved: %v %v", ok, err)
	}
	c.Percent = 101
	if err := a.AdminWebSetReferral(ctx, c); err == nil {
		t.Fatal("invalid percent accepted")
	}
	if a.AdminWebReferral().Percent != 10 {
		t.Fatal("invalid config was published")
	}
}

func TestAdminDeleteBotOnlyRemovesUser(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	result, err := a.AdminWebDeleteUser(context.Background(), grantUser, false)
	if err != nil || !result.UserDeleted || !result.PaymentsDeleted || !result.RequestsDeleted || result.SubscriptionRequested {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	u, err := store.GetUser(context.Background(), grantUser)
	if err != nil || u != nil {
		t.Fatalf("user remains: %+v %v", u, err)
	}
}

func TestAdminInvitesCreateAndRevoke(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	a.botUser = "testbot"
	ctx := context.Background()
	inv, link, err := a.AdminWebCreateInvite(ctx, 2, 3, "")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Code == "" || inv.MaxUses != 3 || inv.ExpiresAt == "" || !strings.Contains(link, inv.Code) {
		t.Fatalf("invite=%+v link=%q", inv, link)
	}
	if err = a.AdminWebEditInvite(ctx, inv.Code, "revoke"); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetInvite(ctx, inv.Code)
	if err != nil || got == nil || !got.Revoked {
		t.Fatalf("invite=%+v err=%v", got, err)
	}
	if _, _, err = a.AdminWebCreateInvite(ctx, -1, 3, ""); err == nil {
		t.Fatal("negative days accepted")
	}
}

func TestAdminP2PTopupUsesSharedFinalizationOnce(t *testing.T) {
	a, _, store := p2pTopUpApp(t, true)
	ctx := context.Background()
	const uid int64 = 555
	if err := store.UpsertUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	r := &model.P2PRequest{TelegramID: uid, Price: "500", Kopecks: 50000, Purpose: model.P2PPurposeTopUp, Status: model.P2PSubmitted}
	if err := store.CreateP2PRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebP2PAmount(ctx, r.ID, "449,90"); err != nil {
		t.Fatal(err)
	}
	// Карточка с прежней суммой: зачислять показанное админу уже нельзя.
	if err := a.AdminWebP2PApprove(ctx, r.ID, "500"); err == nil {
		t.Fatal("approval with stale amount accepted")
	}
	if u, _ := store.GetUser(ctx, uid); u == nil || u.Balance != 0 {
		t.Fatalf("stale approval credited: %+v", u)
	}
	got, _ := store.GetP2PRequest(ctx, r.ID)
	if err := a.AdminWebP2PApprove(ctx, r.ID, got.Price); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebP2PApprove(ctx, r.ID, got.Price); err == nil {
		t.Fatal("second approval accepted")
	}
	u, err := store.GetUser(ctx, uid)
	if err != nil || u.Balance != 44990 {
		t.Fatalf("balance=%+v err=%v", u, err)
	}
}

func TestAdminWebReceiptIsEncryptedAndRemovedAfterDecision(t *testing.T) {
	a, _, store := p2pTopUpApp(t, true)
	ctx := context.Background()
	var err error
	a.crypter, err = crypto.NewFromKeyMaterial([]byte("test key"))
	if err != nil {
		t.Fatal(err)
	}
	const uid int64 = 555
	_ = store.UpsertUser(ctx, uid)
	r := &model.P2PRequest{TelegramID: uid, Price: "500", Kopecks: 50000, Purpose: model.P2PPurposeTopUp, Status: model.P2PAwaiting}
	if err = store.CreateP2PRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	data := []byte("%PDF-private-receipt-data")
	if err = a.CabinetP2PScreenshot(ctx, uid, r.ID, "receipt.pdf", data); err != nil {
		t.Fatal(err)
	}
	encoded, err := os.ReadFile(a.p2pReceiptPath(r.ID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), string(data)) {
		t.Fatal("receipt stored in plaintext")
	}
	got, err := a.AdminWebP2PReceipt(ctx, r.ID)
	if err != nil || string(got) != string(data) {
		t.Fatalf("receipt=%q err=%v", got, err)
	}
	if err = a.AdminWebP2PReject(ctx, r.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(a.p2pReceiptPath(r.ID)); !os.IsNotExist(err) {
		t.Fatalf("receipt remains: %v", err)
	}
}

func TestAdminWebReceiptRemovedOnUserCancellation(t *testing.T) {
	a, _, store := p2pTopUpApp(t, true)
	ctx := context.Background()
	var err error
	a.crypter, err = crypto.NewFromKeyMaterial([]byte("test key"))
	if err != nil {
		t.Fatal(err)
	}
	const uid int64 = 555
	_ = store.UpsertUser(ctx, uid)
	r := &model.P2PRequest{TelegramID: uid, Price: "500", Kopecks: 50000, Purpose: model.P2PPurposeTopUp, Status: model.P2PAwaiting}
	if err = store.CreateP2PRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err = a.CabinetP2PScreenshot(ctx, uid, r.ID, "receipt.pdf", []byte("%PDF-private")); err != nil {
		t.Fatal(err)
	}
	if result := a.MiniP2PCancel(ctx, uid, r.ID); !result.OK {
		t.Fatalf("cancel: %+v", result)
	}
	if _, err = os.Stat(a.p2pReceiptPath(r.ID)); !os.IsNotExist(err) {
		t.Fatalf("receipt remains: %v", err)
	}
}

func TestAdminRemindersValidation(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	ctx := context.Background()
	c := model.RemindersConfig{Enabled: true, TrialEnabled: true, TrialDaysBefore: 2, DaysList: []int{7, 1}}
	if err := a.AdminWebSetReminders(ctx, c); err != nil {
		t.Fatal(err)
	}
	stored, ok, err := store.LoadConfig(ctx)
	if err != nil || !ok || len(stored.Reminders.DaysList) != 2 {
		t.Fatalf("not saved: %v %v", ok, err)
	}
	c.DaysList = []int{8}
	if err := a.AdminWebSetReminders(ctx, c); err == nil {
		t.Fatal("invalid reminder window accepted")
	}
}

func TestAdminGatewaySecretIsNotReturnedAndCanBeChanged(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{YooKassa: model.YooKassaConfig{SecretKey: "private", ShopID: "42"}}
	ctx := context.Background()
	g, err := a.AdminWebGateway("yookassa")
	if err != nil || !g.SecretSet || g.Identifier != "42" {
		t.Fatalf("gateway=%+v err=%v", g, err)
	}
	encoded, _ := json.Marshal(g)
	if strings.Contains(string(encoded), "private") {
		t.Fatal("secret exposed")
	}
	enabled := true
	if err = a.AdminWebSetGateway(ctx, "yookassa", model.AdminGatewayUpdate{Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	stored, ok, err := store.LoadConfig(ctx)
	if err != nil || !ok || stored.YooKassa.SecretKey != "private" {
		t.Fatal("secret was overwritten")
	}
	clear := ""
	if err = a.AdminWebSetGateway(ctx, "yookassa", model.AdminGatewayUpdate{Secret: &clear}); err != nil {
		t.Fatal(err)
	}
	g, err = a.AdminWebGateway("yookassa")
	if err != nil || g.SecretSet {
		t.Fatal("secret was not cleared")
	}
	bad := "javascript:alert(1)"
	if err = a.AdminWebSetGateway(ctx, "yookassa", model.AdminGatewayUpdate{ReturnURL: &bad}); err == nil {
		t.Fatal("invalid return URL accepted")
	}
}

func TestAdminYooMoneyDoesNotExposeSecretsOrEnableIncomplete(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{YooMoney: model.YooMoneyConfig{NotifySecret: "private", ClientSecret: "secret"}}
	data, _ := json.Marshal(a.AdminWebYooMoney())
	if strings.Contains(string(data), "private") || strings.Contains(string(data), "secret\"") {
		t.Fatalf("secret exposed: %s", data)
	}
	on := true
	if err := a.AdminWebSetYooMoney(context.Background(), model.AdminYooMoneyUpdate{Enabled: &on}); err == nil {
		t.Fatal("incomplete gateway enabled")
	}
	if a.AdminWebYooMoney().Enabled {
		t.Fatal("invalid settings published")
	}
	invalid := "javascript:bad"
	if err := a.AdminWebSetYooMoney(context.Background(), model.AdminYooMoneyUpdate{ReturnURL: &invalid}); err == nil {
		t.Fatal("invalid URL accepted")
	}
}

func TestAdminPlanTextUsesBotRules(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	ctx := context.Background()
	if err := a.AdminWebSetPlanText(ctx, "vip", "plan_name", "Новый тариф"); err != nil {
		t.Fatal(err)
	}
	p, err := store.GetPlan(ctx, "vip")
	if err != nil || p.Name != "Новый тариф" {
		t.Fatalf("plan=%+v err=%v", p, err)
	}
	if err := a.AdminWebSetPlanText(ctx, "vip", "plan_name", "-"); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := a.AdminWebSetPlanText(ctx, "vip", "plan_desc", "Описание"); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebSetPlanText(ctx, "vip", "plan_desc", "-"); err != nil {
		t.Fatal(err)
	}
	p, err = store.GetPlan(ctx, "vip")
	if err != nil || p.Description != "" {
		t.Fatalf("description=%q err=%v", p.Description, err)
	}
}

func TestAdminPlanPricingUsesSharedRules(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	ctx := context.Background()
	if err := a.AdminWebSetPlanPricing(ctx, "vip", "base", "250", 1); err != nil {
		t.Fatal(err)
	}
	p, err := store.GetPlan(ctx, "vip")
	if err != nil || p.Duration(1) == nil || p.Duration(1).Base != "250" {
		t.Fatalf("plan=%+v err=%v", p, err)
	}
	if err := a.AdminWebSetPlanPricing(ctx, "vip", "base", "bad", 1); err == nil {
		t.Fatal("invalid price accepted")
	}
	if err := a.AdminWebSetPlanPricing(ctx, "vip", "base", "200", 2); err == nil {
		t.Fatal("invalid period accepted")
	}
}

func TestAdminPlanCreateDuplicateAndDelete(t *testing.T) {
	_, srv := newGrantPanel(t, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
	a, _, store := grantApp(t, srv.URL)
	ctx := context.Background()
	code, err := a.AdminWebCreatePlan(ctx, "", "vip")
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.GetPlan(ctx, code)
	if err != nil || p == nil || p.Enabled || p.Code == "vip" {
		t.Fatalf("clone=%+v err=%v", p, err)
	}
	pre, err := a.AdminWebPlanDeletePreview(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.AdminWebDeletePlan(ctx, code, pre.Version); err != nil {
		t.Fatal(err)
	}
	p, err = store.GetPlan(ctx, code)
	if err != nil || p != nil {
		t.Fatalf("not deleted: %+v %v", p, err)
	}
	if err = a.AdminWebDeletePlan(ctx, model.PlanCodeBase, "x"); err == nil {
		t.Fatal("base plan deleted")
	}
}

func TestAdminContactsValidation(t *testing.T) {
	a, _, store := newTestApp(t)
	a.store = store
	a.botCfg = &model.BotConfig{}
	if err := a.AdminWebSetContacts(context.Background(), "@examplegroup", "@examplesupport"); err != nil {
		t.Fatal(err)
	}
	g, s := a.AdminWebContacts()
	if g != "https://t.me/examplegroup" || s != "https://t.me/examplesupport" {
		t.Fatalf("unexpected contacts %q %q", g, s)
	}
	if err := a.AdminWebSetContacts(context.Background(), "javascript:alert(1)", "@examplesupport"); err == nil {
		t.Fatal("invalid URL accepted")
	}
	g2, _ := a.AdminWebContacts()
	if g2 != g {
		t.Fatal("invalid URL was published")
	}
}

// После восстановления из старого архива чеки заявок, которых в базе больше
// нет, убираются; чеки живых заявок остаются.
func TestPruneP2PReceiptsRemovesOrphans(t *testing.T) {
	a, _, store := p2pTopUpApp(t, true)
	ctx := context.Background()
	var err error
	a.crypter, err = crypto.NewFromKeyMaterial([]byte("test key"))
	if err != nil {
		t.Fatal(err)
	}
	r := &model.P2PRequest{TelegramID: 555, Price: "500", Status: model.P2PSubmitted}
	if err = store.CreateP2PRequest(ctx, r); err != nil {
		t.Fatal(err)
	}
	const orphan int64 = 987654321
	for _, id := range []int64{r.ID, orphan} {
		if err = a.saveP2PReceipt(id, []byte("receipt")); err != nil {
			t.Fatal(err)
		}
	}
	a.pruneP2PReceipts(ctx)
	if _, err = os.Stat(a.p2pReceiptPath(r.ID)); err != nil {
		t.Fatalf("чек живой заявки удалён: %v", err)
	}
	if _, err = os.Stat(a.p2pReceiptPath(orphan)); !os.IsNotExist(err) {
		t.Fatalf("чек отсутствующей заявки остался: %v", err)
	}
}
