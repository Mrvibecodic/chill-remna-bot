package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func TestParseBlocklist(t *testing.T) {
	long := strings.Repeat("я", blocklistReasonMax+5)
	entries, skipped := parseBlocklist([]byte("\xef\xbb\xbf50688452 # Шаринг\r\n\r\n# заголовок\n  6 #Скам # повтор \n7\n8, 9;10\n11 без решётки\n" +
		"12#\xd8\xea\x00x\nимя\n12abc\n0\n99999999999999999999 # много\n13 # " + long))
	want := []model.BlocklistEntry{{TelegramID: 50688452, Reason: "Шаринг"}, {TelegramID: 6, Reason: "Скам # повтор"}, {TelegramID: 7}, {TelegramID: 8}, {TelegramID: 9}, {TelegramID: 10},
		{TelegramID: 11, Reason: "без решётки"}, {TelegramID: 12, Reason: "x"}, {TelegramID: 13, Reason: strings.Repeat("я", blocklistReasonMax) + "…"}}
	if len(entries) != len(want) {
		t.Fatalf("разобрано %d: %+v", len(entries), entries)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("строка %d: %+v, ожидалось %+v", i, entries[i], want[i])
		}
	}
	if skipped != 4 {
		t.Errorf("пропущено %d", skipped)
	}
}

// Загрузка файла в чате: чужого из списка не пускают ни чат, ни мини-апп, ни
// кабинет, ни приглашение; действующего клиента загрузка не трогает.
func TestBlocklistUpload(t *testing.T) {
	a, fm, st := bkTestApp(t)
	ctx := context.Background()
	admin := a.cfg.AdminID
	if err := st.UpsertUser(ctx, 700); err != nil {
		t.Fatal(err)
	}
	send := func(uid int64, body string) {
		fm.downloads = map[string][]byte{"f": []byte(body)}
		a.handleDocument(ctx, &models.Message{Chat: models.Chat{ID: uid, Type: models.ChatTypePrivate}, From: &models.User{ID: uid}, Document: &models.Document{FileID: "f"}})
	}
	count := func() int {
		n, err := st.CountBlocklist(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	list := "701 # Скам <b>\n702\n700 # Шаринг\n703\n" + itoa(int(admin)) + " # админ\n"
	send(admin, list)
	a.handleCallback(ctx, cb(admin, "acc:bl"))
	a.handleCallback(ctx, cb(admin, "menu:access"))
	send(admin, list)
	if n := count(); n != 0 {
		t.Fatalf("файл принят без открытого экрана: %d", n)
	}
	for _, leave := range []func(){
		func() { a.handleCallback(ctx, cb(admin, "menu:home")) },
		func() { a.handleCallback(ctx, cb(admin, "acc:list")) },
		func() { a.handleMessage(ctx, msgText(admin, "/start")) },
	} {
		a.handleCallback(ctx, cb(admin, "acc:bl"))
		leave()
		send(admin, list)
		if n := count(); n != 0 {
			t.Fatalf("файл принят после ухода с экрана: %d", n)
		}
	}
	a.handleCallback(ctx, cb(701, "acc:bl"))
	send(701, list)
	if n := count(); n != 0 {
		t.Fatalf("список загрузил не админ: %d", n)
	}
	a.handleCallback(ctx, cb(admin, "acc:bl"))
	a.handleCallback(ctx, cb(admin, cbClose+":close"))
	send(admin, list)
	if n := count(); n != 3 {
		t.Fatalf("в списке %d, ожидалось 3", n)
	}
	if a.userBlocked(ctx, 700) || a.userBlocked(ctx, admin) || a.MiniBlocked(ctx, admin) {
		t.Fatal("загрузка заблокировала действующего клиента или админа")
	}

	// Чат: блокируется и виден в списке пользователей с именем и причиной.
	a.handleMessage(ctx, &models.Message{Text: "/start", From: &models.User{ID: 701, FirstName: "Иван"}, Chat: models.Chat{ID: 701, Type: models.ChatTypePrivate}})
	u, _ := st.GetUser(ctx, 701)
	if u == nil || !u.Blocked || u.FirstName != "Иван" {
		t.Fatalf("после входа: %+v", u)
	}
	if got := a.userBlockReasonLine(ctx, "ru", u); !strings.Contains(got, "Скам &lt;b&gt;") {
		t.Fatalf("причина в карточке: %q", got)
	}
	if d, err := a.AdminWebUserDetail(ctx, 701); err != nil || d.BlockReason != "Скам <b>" || !d.User.Blocked {
		t.Fatalf("карточка в кабинете: %+v, %v", d, err)
	}

	// Кабинет с одобрением: заявка от человека из списка админу не уходит.
	a.botCfg.Cabinet = model.CabinetConfig{Enabled: true, Approval: model.CabinetApprovalAll}
	if err := a.CabinetGate(ctx, 703, false); err == nil || errors.Is(err, errCabinetPending) {
		t.Fatalf("вход человека из списка: %v", err)
	}
	if _, n, err := st.ListAccessRequests(ctx, model.AdminAccessRequestCabinet, 10, 0); err != nil || n != 0 {
		t.Fatalf("заявок от человека из списка: %d, %v", n, err)
	}

	// Кабинет: вход сам заводит строку пользователя, список действует и тогда.
	a.CabinetEnsureUser(ctx, 702)
	if !a.MiniBlocked(ctx, 702) {
		t.Fatal("человек из списка вошёл в кабинет или мини-апп")
	}

	// Приглашение не тратится и доступа не даёт.
	a.setAccessMode(ctx, model.AccessInvite, false)
	if err := st.CreateInvite(ctx, &model.Invite{Code: "abc123", MaxUses: 1}); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.redeemInvite(ctx, 703, "abc123"); ok {
		t.Fatal("приглашение пустило человека из списка")
	}
	if inv, _ := st.GetInvite(ctx, "abc123"); inv.Used != 0 {
		t.Fatal("приглашение потрачено")
	}

	// Разблокировка в карточке действует и дальше.
	if _, err := a.setUserAccessCore(ctx, 701, "unblockbot", false); err != nil {
		t.Fatal(err)
	}
	if a.userBlocked(ctx, 701) {
		t.Fatal("разблокированный снова заблокирован списком")
	}
	a.handleCallback(ctx, cb(admin, "acc:blclearok"))
	if n := count(); n != 0 {
		t.Fatalf("список не очищен: %d", n)
	}
	if !a.userBlocked(ctx, 702) {
		t.Fatal("очистка списка сняла блокировку")
	}
}

// По реферальной ссылке человек из списка в закрытый бот не входит.
func TestBlocklistRefAccess(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	a.botCfg.Referral.Enabled = true
	a.setAccessMode(ctx, model.AccessInvite, false)
	if err := a.setRefAccess(ctx, true); err != nil {
		t.Fatal(err)
	}
	_ = fs.UpsertUser(ctx, 500)
	_ = fs.SetWhitelisted(ctx, 500, true)
	if _, err := a.importBlocklist(ctx, []byte("501 # Скам")); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.redeemRefAccess(ctx, 501, "ref_500"); ok {
		t.Fatal("человек из списка вошёл по реферальной ссылке")
	}
	if _, ok := a.redeemRefAccess(ctx, 502, "ref_500"); !ok {
		t.Fatal("обычный новичок не вошёл по реферальной ссылке")
	}
}

// Клиент с действующей подпиской в панели не блокируется, даже если в боте его
// ещё не было: админ узнаёт о нём один раз. Без подписки, с истёкшей или
// отключённой — блокируется. Молчание панели никого не блокирует.
func TestBlocklistSparesActiveClient(t *testing.T) {
	var down atomic.Bool
	const users = `{"uuid":"u-1","username":"tg_801","telegramId":801,"status":"ACTIVE","expireAt":"2090-01-01T00:00:00Z","subscriptionUrl":"https://s/1"},` +
		`{"uuid":"u-2","username":"ivan_802","status":"LIMITED","expireAt":"2099-07-01T00:00:00Z","subscriptionUrl":"https://s/2"},` +
		`{"uuid":"u-3","username":"old_803","status":"EXPIRED","expireAt":"2020-01-01T00:00:00Z","subscriptionUrl":"https://s/3"},` +
		`{"uuid":"u-4","username":"off_804","status":"DISABLED","expireAt":"2090-01-01T00:00:00Z","subscriptionUrl":"https://s/4"}`
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down.Load():
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/by-telegram-id/"):
			_, _ = w.Write([]byte(`{"response":[]}`))
		case r.URL.Path == "/api/users":
			_, _ = w.Write([]byte(`{"response":{"users":[` + users + `],"total":4}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(panel.Close)
	a, fm, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: panel.URL, APIToken: "t"})
	ctx := context.Background()
	if err := st.SetBlocked(ctx, 802, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.importBlocklist(ctx, []byte("801 # Скам <i>\n802 # Шаринг\n803\n804\n805")); err != nil {
		t.Fatal(err)
	}
	listed := func(id int64) bool {
		_, ok, err := st.BlocklistReason(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	down.Store(true)
	if a.userBlocked(ctx, 801) || !listed(801) {
		t.Fatal("при молчащей панели клиент заблокирован или убран из списка")
	}
	down.Store(false)

	// Заблокированного вручную список не освобождает и при живой подписке.
	if err := a.CabinetGate(ctx, 802, false); !errors.Is(err, errCabinetBlocked) || !listed(802) {
		t.Fatalf("заблокированный вручную: %v", err)
	}
	if strings.Contains(fm.joined(), "из списка блокировок") {
		t.Fatal("лишнее сообщение админу")
	}

	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if a.MiniBlocked(ctx, 801) {
				t.Error("клиент с подпиской заблокирован")
			}
		})
	}
	wg.Wait()
	if listed(801) || a.userBlocked(ctx, 801) {
		t.Fatal("клиент с подпиской остался в списке")
	}
	got := fm.joined()
	if strings.Count(got, "Пришёл человек из списка блокировок") != 1 || !strings.Contains(got, "801") || !strings.Contains(got, "Скам &lt;i&gt;") || !strings.Contains(got, "2090") {
		t.Fatalf("сообщение админу: %s", got)
	}
	for _, id := range []int64{803, 804, 805} {
		if !a.userBlocked(ctx, id) {
			t.Errorf("%d без действующей подписки не заблокирован", id)
		}
	}

	// Учётка без Telegram ID находится по имени, бессрочная подписка — тоже действующая.
	if err := st.SetBlocked(ctx, 802, false); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, 802); err != nil {
		t.Fatal(err)
	}
	if _, err := a.importBlocklist(ctx, []byte("802")); err != nil {
		t.Fatal(err)
	}
	if a.userBlocked(withTGName(ctx, "ivan", "Иван"), 802) || !strings.Contains(fm.joined(), "@ivan (802)") || !strings.Contains(fm.joined(), "бессрочно") {
		t.Fatalf("клиент, найденный по имени учётки: %s", fm.joined())
	}
}
