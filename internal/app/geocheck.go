package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// Геочек: раз в заданный период панель проверяет ноды, а пользователь видит,
// какую страну определяют сервисы на его серверах и работают ли они.
//
// Проверка идёт с самой ноды, мимо маршрутов Xray. Если трафик инбаунда
// выходит через другую ноду (мост, каскад), админ указывает её как выход, и
// показывается отчёт выходной ноды.

const (
	geoFirstDelay = time.Minute
	geoTick       = 5 * time.Minute
	// geoRetry — через сколько повторить неудачную проверку.
	geoRetry = time.Hour
	// geoParallel — сколько нод проверять сразу: панель берёт в работу до 10
	// задач и делит их с другими своими запросами к нодам.
	geoParallel = 3
	geoPoll     = 4 * time.Second
	// geoNodeBudget — сколько ждать одну ноду: сама проверка идёт до минуты,
	// остальное — запас на очередь панели.
	geoNodeBudget = 3 * time.Minute
	// geoTopoTTL — сколько держать сквады, хосты и ноды панели.
	geoTopoTTL = 10 * time.Minute
	// geoDNSBudget и geoDNSParallel — сколько ждать DNS и сколько имён
	// спрашивать сразу.
	geoDNSBudget   = 3 * time.Second
	geoDNSParallel = 8
	geoReportsTTL  = time.Minute
	geoErrMax      = 300
)

type geoState struct {
	mu        sync.Mutex
	topo      *geoTopo
	reports   map[string]model.GeoReport
	reportsAt time.Time
	// forced — админ попросил проверить сейчас; running/done/total — ход
	// идущей проверки.
	forced      bool
	running     bool
	done, total int
	kick        chan struct{}
	// lastErr — почему последний проход не начался (панель не ответила).
	lastErr string
	// poll и lookup — пауза между опросами результата и DNS (тесты ставят
	// свои).
	poll   time.Duration
	lookup func(ctx context.Context, host string) ([]string, error)
}

// geoTopo — как в панели связаны сквады, хосты и ноды.
type geoTopo struct {
	squads []remnawave.SquadFull
	hosts  []remnawave.Host
	nodes  []remnawave.Node
	// ips — IP доменов, по которым хосты сопоставляются с нодами.
	ips map[string][]string
	at  time.Time
	// panel — чьи это данные: после смены подключения они не годятся.
	panel *remnawave.Client
}

// geoStore — хранилище отчётов.
type geoStore interface {
	ListGeoReports(ctx context.Context) ([]model.GeoReport, error)
	SaveGeoReport(ctx context.Context, r *model.GeoReport, points ...model.GeoPoint) error
	SaveGeoFailure(ctx context.Context, nodeUUID, at, reason string) error
	GeoReportDetail(ctx context.Context, nodeUUID string) (json.RawMessage, error)
	DeleteGeoReport(ctx context.Context, nodeUUID string) error
	ListGeoWatch(ctx context.Context, tgID int64) ([]string, error)
	SetGeoWatch(ctx context.Context, tgID int64, source string, on bool, at string) error
	GeoWatchers(ctx context.Context) (map[int64]map[string]string, error)
	ListGeoPoints(ctx context.Context, limit int) (map[string][]model.GeoPoint, error)
	UnsentGeoPoints(ctx context.Context) ([]model.GeoPoint, error)
	MarkGeoSent(ctx context.Context, upTo string) error
	SetGeoSeen(ctx context.Context, tgID int64, upTo string) error
}

func (a *App) geoStore() (geoStore, bool) {
	st := a.storeRef()
	if st == nil {
		return nil, false
	}
	return storeAs[geoStore](st)
}

func (a *App) geoCfg() model.GeoCheckConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.GeoCheckConfig{}
	}
	return cloneGeoCfg(a.botCfg.GeoCheck)
}

// cloneGeoCfg — копия, которую можно читать и менять без замка конфига.
func cloneGeoCfg(g model.GeoCheckConfig) model.GeoCheckConfig {
	g.Blocks, g.Hidden = slices.Clone(g.Blocks), slices.Clone(g.Hidden)
	exits := make(map[string]string, len(g.Exits))
	maps.Copy(exits, g.Exits)
	g.Exits = exits
	v := &g.View
	v.Modes, v.Services, v.Names = slices.Clone(v.Modes), slices.Clone(v.Services), maps.Clone(v.Names)
	v.Sets = slices.Clone(v.Sets)
	for i := range v.Sets {
		v.Sets[i].Services = slices.Clone(v.Sets[i].Services)
	}
	v.Screens = slices.Clone(v.Screens)
	for i := range v.Screens {
		s := &v.Screens[i]
		s.Sources, s.Servers, s.Countries, s.Pick = slices.Clone(s.Sources), slices.Clone(s.Servers), slices.Clone(s.Countries), slices.Clone(s.Pick)
	}
	return g
}

// geoKick — канал «проверить сейчас».
func (a *App) geoKick() chan struct{} {
	a.geo.mu.Lock()
	defer a.geo.mu.Unlock()
	if a.geo.kick == nil {
		a.geo.kick = make(chan struct{}, 1)
	}
	return a.geo.kick
}

func (a *App) RunGeoCheck(ctx context.Context) {
	kick := a.geoKick()
	wait := time.NewTimer(geoFirstDelay)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		case <-kick:
		}
		a.geoOnce(ctx)
		wait.Reset(geoTick)
	}
}

// geoWake — пройти по нодам, не дожидаясь очередного прохода: раздел только
// что включили или поменяли, чьи отчёты нужны. Проверяются лишь те, чей срок
// подошёл.
func (a *App) geoWake() {
	select {
	case a.geoKick() <- struct{}{}:
	default:
	}
}

// geoCheckNow — «Проверить сейчас»: все нужные ноды, чей бы срок ни подошёл.
func (a *App) geoCheckNow() {
	a.geo.mu.Lock()
	if !a.geo.running {
		a.geo.forced = true
	}
	a.geo.mu.Unlock()
	a.geoWake()
}

// geoProgress — идёт ли проверка и сколько нод готово.
func (a *App) geoProgress() (running bool, done, total int) {
	a.geo.mu.Lock()
	defer a.geo.mu.Unlock()
	return a.geo.running || a.geo.forced, a.geo.done, a.geo.total
}

// geoNodesErr — почему ноды не проверяются: сбой этого запроса или последнего
// прохода.
func (a *App) geoNodesErr(err error) string {
	if err != nil {
		return err.Error()
	}
	a.geo.mu.Lock()
	defer a.geo.mu.Unlock()
	return a.geo.lastErr
}

// geoTopology — сквады, хосты и ноды панели. При сбое панели — последние
// известные вместе с ошибкой.
func (a *App) geoTopology(ctx context.Context, fresh bool) (*geoTopo, error) {
	panel := a.panelClient()
	if panel == nil {
		return nil, errors.New("панель не подключена")
	}
	a.geo.mu.Lock()
	cur := a.geo.topo
	a.geo.mu.Unlock()
	if cur != nil && cur.panel != panel {
		cur = nil
	}
	if cur != nil && !fresh && time.Since(cur.at) < geoTopoTTL {
		return cur, nil
	}
	squads, err1 := panel.ListSquadsFull(ctx)
	hosts, err2 := panel.ListHosts(ctx)
	nodes, err3 := panel.ListNodes(ctx)
	if err := errors.Join(err1, err2, err3); err != nil {
		return cur, err
	}
	t := &geoTopo{squads: squads, hosts: hosts, nodes: nodes, at: time.Now(), panel: panel}
	t.ips = a.geoResolve(ctx, t, cur)
	a.geo.mu.Lock()
	a.geo.topo = t
	a.geo.mu.Unlock()
	return t, nil
}

// geoResolve узнаёт IP доменов хостов, чью ноду по отметке и адресу не
// определить, и доменов нод, из которых приходится выбирать. Домен, который
// DNS сейчас не отдал, остаётся с прежними IP.
func (a *App) geoResolve(ctx context.Context, t, prev *geoTopo) map[string][]string {
	names := map[string]bool{}
	for _, h := range t.hosts {
		nodes, ok := t.hostNodes(h)
		if ok || h.Disabled || h.Hidden {
			continue
		}
		for _, addr := range geoHostAddrs(h) {
			names[addr] = true
		}
		for _, n := range nodes {
			names[strings.ToLower(n.Address)] = true
		}
	}
	a.geo.mu.Lock()
	lookup := a.geo.lookup
	a.geo.mu.Unlock()
	if lookup == nil {
		lookup = net.DefaultResolver.LookupHost
	}
	ctx, cancel := context.WithTimeout(ctx, geoDNSBudget)
	defer cancel()
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  = map[string][]string{}
		slot = make(chan struct{}, geoDNSParallel)
	)
	for name := range names {
		if name == "" || net.ParseIP(name) != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slot <- struct{}{}
			defer func() { <-slot }()
			ips, err := lookup(ctx, name)
			if err != nil && prev != nil {
				ips = prev.ips[name]
			}
			mu.Lock()
			out[name] = ips
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// geoReports — последние отчёты по нодам.
func (a *App) geoReports(ctx context.Context) map[string]model.GeoReport {
	a.geo.mu.Lock()
	cur, at := a.geo.reports, a.geo.reportsAt
	a.geo.mu.Unlock()
	if cur != nil && time.Since(at) < geoReportsTTL {
		return cur
	}
	st, ok := a.geoStore()
	if !ok {
		return nil
	}
	list, err := st.ListGeoReports(ctx)
	if err != nil {
		a.log.Warn("геочек: отчёты не прочитаны", "err", err)
		return cur
	}
	m := make(map[string]model.GeoReport, len(list))
	for _, r := range list {
		m[r.NodeUUID] = r
	}
	a.geo.mu.Lock()
	a.geo.reports, a.geo.reportsAt = m, time.Now()
	a.geo.mu.Unlock()
	return m
}

func (a *App) geoDropReports() {
	a.geo.mu.Lock()
	a.geo.reports = nil
	a.geo.mu.Unlock()
}

// geoShown — раздел включён и показывать уже есть что.
func (a *App) geoShown(ctx context.Context) bool {
	if cfg := a.geoCfg(); !cfg.Enabled || len(cfg.ShownModes()) == 0 {
		return false
	}
	for _, r := range a.geoReports(ctx) {
		if r.CheckedAt != "" {
			return true
		}
	}
	return false
}

// geoNeeded — ноды, чьи отчёты кому-то показываются: сами по себе или как
// выход чужого инбаунда. Мост, вместо которого показывают выходную ноду,
// проверять незачем.
func geoNeeded(cfg model.GeoCheckConfig, nodes []remnawave.Node) map[string]bool {
	need := map[string]bool{}
	for _, n := range nodes {
		if n.Disabled {
			continue
		}
		for _, ib := range n.Inbounds {
			if exit := cfg.ExitOf(n.UUID, ib.UUID); exit != "" {
				need[exit] = true
			}
		}
	}
	return need
}

// geoDue — пора ли проверять ноду.
func geoDue(r model.GeoReport, days int, now time.Time) bool {
	since, wait := r.CheckedAt, time.Duration(days)*24*time.Hour
	if r.Error != "" || r.CheckedAt == "" {
		since, wait = r.TriedAt, geoRetry
	}
	at, err := time.Parse(time.RFC3339, since)
	return err != nil || !now.Before(at.Add(wait))
}

// geoOnce — один проход и сообщения тем, кого касаются изменения. Проверка к
// этому времени закончена: «Проверить сейчас» во время рассылки не теряется.
func (a *App) geoOnce(ctx context.Context) {
	a.geoPass(ctx)
	a.geoNotifyWatchers(ctx)
}

// geoPass проверяет ноды, чей срок подошёл.
func (a *App) geoPass(ctx context.Context) {
	a.geo.mu.Lock()
	if a.geo.running {
		a.geo.mu.Unlock()
		return
	}
	force := a.geo.forced
	a.geo.running, a.geo.done, a.geo.total = true, 0, 0
	a.geo.mu.Unlock()
	defer func() {
		a.geo.mu.Lock()
		a.geo.running, a.geo.forced = false, false
		a.geo.mu.Unlock()
	}()

	cfg := a.geoCfg()
	st, ok := a.geoStore()
	panel := a.panelClient()
	if !ok || panel == nil || a.paused() || (!cfg.Enabled && !force) {
		return
	}
	topo, err := a.geoTopology(ctx, true)
	a.geo.mu.Lock()
	a.geo.lastErr = ""
	if err != nil {
		a.geo.lastErr = err.Error()
	}
	a.geo.mu.Unlock()
	if err != nil {
		a.log.Warn("геочек: список нод", "err", err)
		return
	}
	reports := a.geoReports(ctx)
	if reports == nil {
		// Без прежних отчётов не понять, что изменилось.
		return
	}
	known := map[string]bool{}
	need := geoNeeded(cfg, topo.nodes)
	now := geoNow().UTC()
	var due []remnawave.Node
	for _, n := range topo.nodes {
		known[n.UUID] = true
		if need[n.UUID] && !n.Disabled && (force || geoDue(reports[n.UUID], cfg.Days, now)) {
			due = append(due, n)
		}
	}
	for id := range reports {
		if !known[id] {
			a.geoWrite(func() error { return st.DeleteGeoReport(ctx, id) })
			a.geoDropReports()
		}
	}
	if len(due) == 0 {
		return
	}
	a.geo.mu.Lock()
	a.geo.total = len(due)
	a.geo.mu.Unlock()

	var (
		wg   sync.WaitGroup
		slot = make(chan struct{}, geoParallel)
		mu   sync.Mutex
		// refused — отказ, общий для всех нод: старая панель или нет прав.
		refused error
	)
	for _, n := range due {
		slot <- struct{}{}
		if ctx.Err() != nil || a.paused() {
			break
		}
		wg.Add(1)
		go func() {
			defer func() { <-slot; wg.Done() }()
			mu.Lock()
			err := refused
			mu.Unlock()
			var report *model.GeoReport
			if err == nil {
				report, err = a.geoCheckNode(ctx, panel, n)
			}
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, remnawave.ErrGeoCheckUnsupported) || errors.Is(err, remnawave.ErrGeoCheckScope) {
				mu.Lock()
				refused = err
				mu.Unlock()
			}
			a.geoSave(ctx, st, n, reports[n.UUID], report, err)
		}()
	}
	wg.Wait()
}

// geoCheckNode проверяет одну ноду и ждёт отчёта.
func (a *App) geoCheckNode(ctx context.Context, panel *remnawave.Client, n remnawave.Node) (*model.GeoReport, error) {
	if !n.Connected {
		return nil, errors.New("нода не на связи с панелью")
	}
	ctx, cancel := context.WithTimeout(ctx, geoNodeBudget)
	defer cancel()
	job, err := panel.StartGeoCheck(ctx, n.UUID)
	if err != nil {
		return nil, err
	}
	a.geo.mu.Lock()
	poll := a.geo.poll
	a.geo.mu.Unlock()
	if poll <= 0 {
		poll = geoPoll
	}
	for {
		select {
		case <-ctx.Done():
			return nil, errors.New("нода не ответила за отведённое время")
		case <-time.After(poll):
		}
		// Сбой одного опроса проверку не отменяет: она идёт в панели.
		if report, done, err := panel.GeoCheckResult(ctx, job); done {
			return report, err
		}
	}
}

// geoSave записывает итог проверки ноды; prev — её прошлый отчёт.
func (a *App) geoSave(ctx context.Context, st geoStore, n remnawave.Node, prev model.GeoReport, report *model.GeoReport, cause error) {
	now := geoNow().UTC().Format(time.RFC3339)
	a.geoWrite(func() error {
		if cause != nil {
			a.log.Warn("геочек: нода не проверена", "node", n.Name, "err", cause)
			return st.SaveGeoFailure(ctx, n.UUID, now, truncRunes(strings.TrimSpace(cause.Error()), geoErrMax))
		}
		report.NodeUUID, report.CheckedAt = n.UUID, now
		changes := geoRemember(prev, report)
		return st.SaveGeoReport(ctx, report, geoPoints(prev, *report, changes)...)
	})
	a.geoDropReports()
	a.geo.mu.Lock()
	a.geo.done++
	a.geo.mu.Unlock()
}

// geoWrite — запись в базу, которая не пересекается с восстановлением: на
// время ожидания ноды работа не держится, иначе восстановление ждало бы её.
func (a *App) geoWrite(write func() error) (ok bool) {
	if !a.enterWork() {
		return false
	}
	defer a.leaveWork()
	if err := write(); err != nil {
		a.log.Warn("геочек: запись", "err", err)
		return false
	}
	return true
}
