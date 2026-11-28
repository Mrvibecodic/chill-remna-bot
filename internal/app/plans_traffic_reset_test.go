package app

import (
	"context"
	"strings"
	"testing"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// Экран «Трафик и сброс»: старая кнопка сброса ведёт на него, период и трафик
// тарифа пишутся в тариф и в сетку «Базового», итог по срокам считается.
func TestPlanTrafficScreen_PeriodAndPlanGB(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := planAdminApp(t)
	if err := a.syncBasePlan(ctx); err != nil {
		t.Fatal(err)
	}
	plan := func() *model.Plan {
		p, _ := fs.GetPlan(ctx, model.PlanCodeBase)
		return p
	}

	planTap(t, a, "pln:pr:"+model.PlanCodeBase)
	if !hasCB(fm.allCallbackData(), "pln:str:"+model.PlanCodeBase) {
		t.Fatalf("на экране цен нет кнопки «Трафик и сброс»: %v", fm.allCallbackData())
	}

	planTap(t, a, "pln:str:"+model.PlanCodeBase)
	scr := fm.last()
	for _, want := range []string{"трафик и сброс", "Сброс: 1-го числа каждого месяца", "12 мес — 500 ГБ в месяц → 6000 ГБ за срок (свой)", "1 мес — безлимит"} {
		if !strings.Contains(scr, want) {
			t.Fatalf("на экране нет %q: %q", want, scr)
		}
	}

	planTap(t, a, "pln:sts:WEEK:"+model.PlanCodeBase)
	if p := plan(); p.Strategy != "WEEK" {
		t.Fatalf("период не сохранён: %q", p.Strategy)
	}
	if !strings.Contains(fm.last(), "трафик и сброс") {
		t.Fatalf("после выбора периода экран не вернулся: %q", fm.last())
	}

	planTap(t, a, "pln:tgb:"+model.PlanCodeBase)
	a.handleMessage(ctx, msgText(planAdmin, "100"))
	p := plan()
	if p.TrafficGB != 100 || p.FromConfig {
		t.Fatalf("трафик тарифа не сохранён или «Базовый» остался ведомым: gb=%d from_config=%v", p.TrafficGB, p.FromConfig)
	}
	if !strings.Contains(fm.last(), "3 мес — 100 ГБ в неделю → ≈1300 ГБ за срок") {
		t.Fatalf("нет итога за срок по трафику тарифа: %q", fm.last())
	}
	pr := a.pricing()
	if pr.Traffic[1] != 100 || pr.Traffic[3] != 100 || pr.Traffic[12] != 500 || pr.TrafficStrategy != "WEEK" {
		t.Fatalf("сетка «Базового» не получила трафик тарифа: %v %q", pr.Traffic, pr.TrafficStrategy)
	}

	// Срок из одного периода итога не повторяет — как на витрине.
	planTap(t, a, "pln:sts:MONTH:"+model.PlanCodeBase)
	scr = fm.last()
	if !strings.Contains(scr, "3 мес — 100 ГБ в месяц → 300 ГБ за срок") {
		t.Fatalf("нет итога у срока из нескольких периодов: %q", scr)
	}
	if !strings.Contains(scr, "1 мес — 100 ГБ в месяц") || strings.Contains(scr, "1 мес — 100 ГБ в месяц →") {
		t.Fatalf("у срока из одного периода итог повторяет лимит: %q", scr)
	}

	planTap(t, a, "pln:tgb:"+model.PlanCodeBase)
	a.handleMessage(ctx, msgText(planAdmin, "много"))
	if plan().TrafficGB != 100 || !strings.Contains(fm.last(), "целое число GB") {
		t.Fatalf("неверный ввод изменил трафик или отказ не показан: %d %q", plan().TrafficGB, fm.last())
	}
}

// Трафик срока: 0 — явный безлимит, его не перекрывает трафик тарифа; «-» и
// кнопка — как у тарифа. Пустой срок ради безлимита не заводится.
func TestPlanTermTraffic_ZeroAndInherit(t *testing.T) {
	ctx := context.Background()
	a, _, fs := planAdminApp(t)
	if err := a.syncBasePlan(ctx); err != nil {
		t.Fatal(err)
	}
	base := model.PlanCodeBase
	term := func(mo int) *model.PlanDuration {
		p, _ := fs.GetPlan(ctx, base)
		return p.Duration(mo)
	}
	setTerm := func(mo, text string) {
		planTap(t, a, "pln:in:t:"+mo+":"+base)
		a.handleMessage(ctx, msgText(planAdmin, text))
	}

	setTerm("1", "0")
	if d := term(1); d == nil || d.TrafficGB == nil || *d.TrafficGB != 0 {
		t.Fatalf("ноль на сроке при безлимитном тарифе должен остаться явным безлимитом: %+v", d)
	}
	setTerm("6", "0")
	if term(6) != nil {
		t.Fatal("ноль завёл пустой срок")
	}

	// Трафик тарифа, заданный позже, не должен лечь на срок с явным безлимитом.
	planTap(t, a, "pln:tgb:"+base)
	a.handleMessage(ctx, msgText(planAdmin, "100"))
	if d := term(1); d == nil || d.TrafficGB == nil || *d.TrafficGB != 0 {
		t.Fatalf("трафик тарифа перекрыл безлимит срока: %+v", d)
	}
	if _, ok := a.pricing().Traffic[1]; ok {
		t.Fatalf("безлимит срока попал в сетку лимитом: %v", a.pricing().Traffic)
	}

	setTerm("1", "0")
	if d := term(1); d == nil || d.TrafficGB == nil || *d.TrafficGB != 0 {
		t.Fatalf("ноль при трафике тарифа должен быть безлимитом срока: %+v", d)
	}

	fm2 := &fakeMsg{}
	a.msg = fm2
	planTap(t, a, "pln:prm:1:"+base)
	if !hasCB(fm2.allCallbackData(), "pln:tcl:1:"+base) {
		t.Fatalf("у срока со своим трафиком нет кнопки «как у тарифа»: %v", fm2.allCallbackData())
	}
	planTap(t, a, "pln:tcl:1:"+base)
	if d := term(1); d.TrafficGB != nil {
		t.Fatalf("кнопка не вернула трафик тарифа: %v", *d.TrafficGB)
	}
	if a.pricing().Traffic[1] != 100 {
		t.Fatalf("сетка не получила трафик тарифа: %v", a.pricing().Traffic)
	}
	fm3 := &fakeMsg{}
	a.msg = fm3
	planTap(t, a, "pln:prm:1:"+base)
	if hasCB(fm3.allCallbackData(), "pln:tcl:1:"+base) {
		t.Fatal("кнопка «как у тарифа» у срока без своего трафика")
	}
	if !strings.Contains(fm3.last(), "как у тарифа — 100 ГБ в месяц") {
		t.Fatalf("срок не показывает трафик тарифа: %q", fm3.last())
	}

	setTerm("12", "-")
	if d := term(12); d.TrafficGB != nil {
		t.Fatalf("прочерк не вернул трафик тарифа: %v", *d.TrafficGB)
	}
}

// Итог за срок в карточке: только когда в срок входит больше одного периода,
// с «≈» для недели и дня, без строки у «без сброса» и когда текст убран.
func TestPlanTermsText_TermTotals(t *testing.T) {
	t.Cleanup(i18n.ResetOverrides)
	gb := func(n int) *int { return &n }
	plan := func(strategy string, d ...model.PlanDuration) *model.Plan {
		return &model.Plan{Strategy: strategy, TrafficGB: 100, Durations: d}
	}
	one := model.PlanDuration{Months: 1, Base: "100"}
	three := model.PlanDuration{Months: 3, Base: "250"}

	if got := planTermsText("ru", plan("MONTH", one, three), nil); !strings.Contains(got, "📊 Трафик: 100 ГБ в месяц\n📦 За весь срок: 1 мес — 100 ГБ · 3 мес — 300 ГБ") {
		t.Fatalf("месяц: %q", got)
	}
	if got := planTermsText("ru", plan("MONTH", one), nil); strings.Contains(got, "За весь срок") {
		t.Fatalf("один месяц — итог повторяет строку трафика: %q", got)
	}
	if got := planTermsText("ru", plan("WEEK", three), nil); !strings.Contains(got, "3 мес — ≈1300 ГБ") {
		t.Fatalf("неделя: %q", got)
	}
	if got := planTermsText("ru", plan("NO_RESET", one, three), nil); strings.Contains(got, "За весь срок") {
		t.Fatalf("без сброса итог лишний: %q", got)
	}
	unl := model.PlanDuration{Months: 1, Base: "100", TrafficGB: gb(0)}
	if got := planTermsText("ru", plan("MONTH", unl, three), nil); !strings.Contains(got, "За весь срок: 1 мес — безлимит · 3 мес — 300 ГБ") {
		t.Fatalf("безлимитный срок: %q", got)
	}
	if rej := i18n.SetOverrides(map[string]map[string]string{"ru": {"buy.traffic_terms": ""}}); rej != nil {
		t.Fatal(rej)
	}
	if got := planTermsText("ru", plan("MONTH", one, three), nil); strings.Contains(got, "📦") || strings.Contains(got, "\n\n") {
		t.Fatalf("убранная строка осталась: %q", got)
	}
}

// Мини-апп и кабинет получают лимит с периодом и итог за срок готовыми
// строками; безлимит и один период итога не дают.
func TestMiniPlans_TrafficTexts(t *testing.T) {
	ctx := context.Background()
	a, fs := planApp(t)
	vip := vipPlan(t, fs, model.PlanAvailAll)
	vip.TrafficGB = 100
	vip.Durations = append(vip.Durations, model.PlanDuration{Months: 3, Base: "2500", TrafficGB: func() *int { v := 0; return &v }()})
	if err := fs.SavePlan(ctx, vip); err != nil {
		t.Fatal(err)
	}
	var got *web.MiniPlanDTO
	dto := a.MiniPlans(ctx, 555)
	for i := range dto.Plans {
		if dto.Plans[i].Code == vip.Code {
			got = &dto.Plans[i]
		}
	}
	if got == nil {
		t.Fatalf("VIP не попал в витрину: %+v", dto.Plans)
	}
	by := map[int]web.MiniDurationDTO{}
	for _, d := range got.Durations {
		by[d.Months] = d
	}
	if d := by[1]; d.TrafficText != "100 ГБ в месяц" || d.TrafficTerm != "" {
		t.Fatalf("месяц: %+v", d)
	}
	if d := by[12]; d.TrafficText != "100 ГБ в месяц" || d.TrafficTerm != "1200 ГБ" {
		t.Fatalf("год: %+v", d)
	}
	if d := by[3]; d.TrafficGB != 0 || d.TrafficText != "" || d.TrafficTerm != "" {
		t.Fatalf("безлимитный срок: %+v", d)
	}
}

// Условия сделки для администратора — с периодом сброса; без известной
// стратегии и у трафик-тарифа — просто объём.
func TestSnapTermsLines_TrafficPeriod(t *testing.T) {
	a, _ := planApp(t)
	ctx := context.Background()
	cases := []struct {
		snap model.PlanSnapshot
		want string
	}{
		{model.PlanSnapshot{TrafficGB: 100, Strategy: "WEEK"}, "📊 Трафик: 100 ГБ в неделю"},
		{model.PlanSnapshot{TrafficGB: 100}, "📊 Трафик: 100 ГБ"},
		{model.PlanSnapshot{TrafficGB: 100, Strategy: "NO_RESET", Kind: model.PlanKindTraffic}, "📊 Трафик: 100 ГБ"},
	}
	for _, c := range cases {
		lines := a.snapTermsLines(ctx, "ru", &c.snap)
		if len(lines) == 0 || lines[0] != c.want {
			t.Fatalf("%+v: %q", c.snap, lines)
		}
	}
}
