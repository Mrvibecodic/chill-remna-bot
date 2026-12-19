package app

import (
	"context"
	"errors"
	"testing"

	"remnabot/internal/model"
)

// whitelistFailStore — хранилище, у которого выдача доступа всем падает.
type whitelistFailStore struct {
	*fakeStore
	fail bool
}

func (s *whitelistFailStore) WhitelistAllUsers(ctx context.Context) (int64, error) {
	if s.fail {
		return 0, errors.New("база недоступна")
	}
	return s.fakeStore.WhitelistAllUsers(ctx)
}

// Закрытие бота с сохранением доступа: не выдали допуски — бот остаётся
// открытым, и повтор выдаёт их и закрывает.
func TestCloseBotGrantsBeforeClosing(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	_ = fs.UpsertUser(ctx, 500)
	st := &whitelistFailStore{fakeStore: fs, fail: true}
	a.store = st

	if _, err := a.AdminWebSetAccessMode(ctx, model.AccessInvite, true); err == nil {
		t.Fatal("сбой выдачи допусков не дошёл до ответа")
	}
	if a.accessMode() != model.AccessPublic {
		t.Fatal("бот закрыт без выданных допусков — прежние пользователи заперты")
	}
	if a.denyAccess(ctx, 500, false) {
		t.Fatal("прежний пользователь не пускается после неудачного закрытия")
	}

	st.fail = false
	n, err := a.AdminWebSetAccessMode(ctx, model.AccessInvite, true)
	if err != nil || n != 1 {
		t.Fatalf("повтор: выдано %d, %v", n, err)
	}
	if a.accessMode() != model.AccessInvite || a.denyAccess(ctx, 500, false) {
		t.Fatal("после повтора бот не закрыт или прежний пользователь без доступа")
	}
}

// Заявка на вход в кабинет не записалась — следующий вход ставит её снова, а
// не упирается в отметку «админ уже уведомлён».
func TestCabinetAccessRequestRetriedAfterStoreError(t *testing.T) {
	a, fs := refTestApp(t)
	ctx := context.Background()
	const uid int64 = 777001
	_ = fs.UpsertUser(ctx, uid)
	a.botCfg.Cabinet.Approval = model.CabinetApprovalAll
	t.Cleanup(func() {
		cabNotifyMu.Lock()
		delete(cabNotified, uid)
		cabNotifyMu.Unlock()
	})
	notified := func() bool {
		cabNotifyMu.Lock()
		defer cabNotifyMu.Unlock()
		return cabNotified[uid]
	}

	fs.accessReqErr = errors.New("db down")
	if err := a.CabinetApproval(ctx, uid, false); !errors.Is(err, errCabinetPending) {
		t.Fatalf("вход без одобрения: %v", err)
	}
	if notified() {
		t.Fatal("незаписанная заявка отмечена как поданная — повтор её не поставит")
	}
	fs.accessReqErr = nil
	_ = a.CabinetApproval(ctx, uid, false)
	if !notified() {
		t.Fatal("записанная заявка не отмечена")
	}
}
