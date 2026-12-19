package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"remnabot/internal/model"
)

// planHoldStore задерживает первое чтение тарифа, пока тест не отпустит.
type planHoldStore struct {
	*fakeStore
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (s *planHoldStore) GetPlan(ctx context.Context, code string) (*model.Plan, error) {
	p, err := s.fakeStore.GetPlan(ctx, code)
	s.once.Do(func() {
		close(s.entered)
		<-s.release
	})
	return p, err
}

// Удаление тарифа ждёт правку, начатую раньше: иначе правка записала бы
// удалённый тариф обратно.
func TestPlanDeleteWaitsForEdit(t *testing.T) {
	a, _, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailAll)
	st := &planHoldStore{fakeStore: fs, entered: make(chan struct{}), release: make(chan struct{})}
	a.store = st
	ctx := context.Background()

	edited := make(chan error, 1)
	go func() {
		_, err := a.editPlan(ctx, p.Code, func(pl *model.Plan) error { pl.Name = "VIP+"; return nil })
		edited <- err
	}()
	<-st.entered
	deleted := make(chan error, 1)
	go func() { deleted <- a.deletePlanCore(ctx, p.Code, "") }()
	select {
	case <-deleted:
		t.Error("удаление прошло посреди правки тарифа")
	case <-time.After(100 * time.Millisecond):
	}
	close(st.release)
	if err := <-edited; err != nil {
		t.Fatalf("правка: %v", err)
	}
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatalf("удаление: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("удаление не завершилось")
	}
	if got, _ := fs.GetPlan(ctx, p.Code); got != nil {
		t.Fatalf("удалённый тариф восстановлен правкой: %+v", got.Name)
	}
}

// Подтверждение удаления относится к тарифу из предпросмотра: тариф, который
// импорт заменил под тем же кодом, старое подтверждение не удаляет.
func TestPlanDeleteRejectsReplacedPlan(t *testing.T) {
	a, _, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailAll)
	ctx := context.Background()
	pre, err := a.AdminWebPlanDeletePreview(ctx, p.Code)
	if err != nil || pre.Version == "" {
		t.Fatalf("предпросмотр: %+v, %v", pre, err)
	}
	// Импорт под тем же кодом.
	repl := *p
	repl.Name = "VIP из файла"
	repl.Durations = []model.PlanDuration{{Months: 1, Base: "500"}}
	if err := fs.SavePlan(ctx, &repl); err != nil {
		t.Fatal(err)
	}
	if err := a.AdminWebDeletePlan(ctx, p.Code, pre.Version); !errors.Is(err, model.ErrPlanChanged) {
		t.Fatalf("старое подтверждение: %v", err)
	}
	if got, _ := fs.GetPlan(ctx, p.Code); got == nil {
		t.Fatal("заменённый тариф удалён по старому подтверждению")
	}
	pre, _ = a.AdminWebPlanDeletePreview(ctx, p.Code)
	if err := a.AdminWebDeletePlan(ctx, p.Code, pre.Version); err != nil {
		t.Fatalf("свежее подтверждение: %v", err)
	}
	if got, _ := fs.GetPlan(ctx, p.Code); got != nil {
		t.Fatal("тариф не удалён")
	}
}

// clearAccessFailStore — очистка списка допущенных падает, пока fail.
type clearAccessFailStore struct {
	*fakeStore
	fail bool
}

func (s *clearAccessFailStore) ClearPlanAccess(ctx context.Context, code string) error {
	if s.fail {
		return errors.New("база недоступна")
	}
	return s.fakeStore.ClearPlanAccess(ctx, code)
}

// Уход с режима «по списку»: не очистили список — режим прежний, и повтор
// доводит очистку, а не пропускает её как «режим уже тот».
func TestPlanAvailabilityRetryClearsList(t *testing.T) {
	a, _, fs := planAdminApp(t)
	p := vipPlan(t, fs, model.PlanAvailList)
	ctx := context.Background()
	if err := fs.GrantPlanAccess(ctx, p.Code, 555, ""); err != nil {
		t.Fatal(err)
	}
	st := &clearAccessFailStore{fakeStore: fs, fail: true}
	a.store = st

	if _, err := a.changePlanAvailability(ctx, p.Code, model.PlanAvailAll, true); err == nil {
		t.Fatal("сбой очистки списка не дошёл до ответа")
	}
	if got, _ := fs.GetPlan(ctx, p.Code); got == nil || model.NormalizeAvailability(got.Availability) != model.PlanAvailList {
		t.Fatal("режим сменён при неочищенном списке")
	}
	st.fail = false
	if _, err := a.changePlanAvailability(ctx, p.Code, model.PlanAvailAll, true); err != nil {
		t.Fatalf("повтор: %v", err)
	}
	if list, _ := fs.ListPlanAccess(ctx, p.Code); len(list) != 0 {
		t.Fatalf("после повтора в списке остались записи: %v", list)
	}
	if got, _ := fs.GetPlan(ctx, p.Code); model.NormalizeAvailability(got.Availability) != model.PlanAvailAll {
		t.Fatal("режим не сменён повтором")
	}
}
