package remnawave

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"remnabot/internal/model"
)

const LocalBaseURL = "http://remnawave:3000"

type APIEvent struct {
	Time       time.Time
	Method     string
	Path       string
	Status     int
	DurationMs int64
	Err        string
	ErrorKind  APIErrorKind
}

type APIErrorKind string

const (
	APIErrorCanceled APIErrorKind = "canceled"
	APIErrorTimeout  APIErrorKind = "timeout"
	APIErrorDNS      APIErrorKind = "dns"
	APIErrorTLS      APIErrorKind = "tls"
	APIErrorRefused  APIErrorKind = "refused"
	APIErrorNetwork  APIErrorKind = "network"
	APIErrorOther    APIErrorKind = "other"
)

const apiLogCap = 200

type Client struct {
	base   string
	token  string
	cookie string
	apiKey string
	local  bool
	http   *http.Client

	// HWID delete-all retry tuning (0 = use defaults). Overridable in tests.
	hwidRetryBase time.Duration
	hwidRetryMax  time.Duration

	// gen caches which API dialect this panel speaks (see panelGen).
	gen       atomic.Int32
	probeMu   sync.Mutex
	lastProbe time.Time

	logMu sync.Mutex
	logs  []APIEvent

	// squads — последний список сквадов панели для выдачи (см. liveLimits).
	squads squadCache

	// emailFor — подтверждённая почта аккаунта кабинета ("" — искать по почте
	// нельзя). Задаётся один раз при создании клиента.
	emailFor func(ctx context.Context, telegramID int64) string
	// accountEmail — подтверждённая почта аккаунта для поля email учётки, в том
	// числе после привязки Telegram ("" — писать нечего). Отдельно от emailFor:
	// искать по почте можно только аккаунты без Telegram, а вписывать — всем.
	accountEmail func(ctx context.Context, telegramID int64) string
}

// SetEmailResolver подключает поиск учётки по почте для аккаунтов кабинета.
// Вызывать до первого запроса.
func (c *Client) SetEmailResolver(f func(ctx context.Context, telegramID int64) string) {
	c.emailFor = f
}

// SetAccountEmail подключает почту, которую бот вписывает в учётку аккаунта
// кабинета. Вызывать до первого запроса.
func (c *Client) SetAccountEmail(f func(ctx context.Context, telegramID int64) string) {
	c.accountEmail = f
}

// emailToWrite — почта для поля email учётки ("" — не писать). Панель
// проверяет формат строже бота (контракт: z.email()), и адрес, который она не
// примет, сорвал бы вместе с собой создание учётки и продление.
func (c *Client) emailToWrite(ctx context.Context, telegramID int64) string {
	if c.accountEmail == nil {
		return ""
	}
	if e := c.accountEmail(ctx, telegramID); PanelEmailOK(e) {
		return e
	}
	return ""
}

// panelEmailRe — проверка почты из контракта панели (zod 4, z.email()).
var panelEmailRe = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)

// PanelEmailOK — примет ли панель этот адрес в поле email.
func PanelEmailOK(email string) bool {
	return email != "" && panelEmailRe.MatchString(email)
}

// hwidSyncAttempts is how many times ResetDevicesByTelegramID tries the HWID
// delete-all synchronously (with backoff) before giving up and letting the
// caller continue in the background. Kept small so the user isn't kept waiting.
const hwidSyncAttempts = 3

func New(cfg model.PanelConfig) *Client {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Mode == model.ModeLocal {
		base = LocalBaseURL
	}
	return &Client{
		base:   base,
		token:  cfg.APIToken,
		cookie: strings.TrimSpace(cfg.Cookie),
		apiKey: strings.TrimSpace(cfg.APIKey),
		local:  cfg.Mode == model.ModeLocal,
		http: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: followCanonicalOnly,
		},
	}
}

// maxRedirects — свой предел вместо стандартного: с собственным CheckRedirect
// Go больше не считает переходы сам. Держим ровно как у него (десятый прыжок
// обрывается), чтобы у стойки из нескольких прокси ничего не отвалилось.
const maxRedirects = 10

// followCanonicalOnly пропускает только канонизирующие редиректы фронта — те,
// что не меняют путь: http→https от Caddy, www→apex, слэш в конце. Такие
// адреса панели встречаются у живых установок, и ходить по ним надо.
//
// А вот аддон «Caddy with security» на запрос без X-Api-Key отвечает 302 на
// страницу входа портала — другой путь (/r, /restricted). Идти туда нельзя:
// портал вернёт 200 со страницей логина, и Health решит, что панель на связи.
// Такой переход обрываем, и 3xx разбирает classifyHTTP.
//
// Всё сравнивается с исходным запросом via[0], а не с предыдущим прыжком:
// заголовки Go на каждом прыжке копирует заново из первого запроса, так что
// снятый один раз X-Api-Key сам собой вернётся на следующем.
func followCanonicalOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return http.ErrUseLastResponse
	}
	orig := via[0]
	if !sameEndpoint(req.URL.Path, orig.URL.Path) {
		return http.ErrUseLastResponse
	}
	// 301/302/303 превращают любой метод в GET и теряют тело: PATCH «прошёл
	// бы» как чтение списка, вернув 200. Небезопасные методы переигрываем
	// только по 307/308, которые метод и тело сохраняют.
	if m := orig.Method; m != http.MethodGet && m != http.MethodHead {
		code := 0
		if req.Response != nil {
			code = req.Response.StatusCode
		}
		if code != http.StatusTemporaryRedirect && code != http.StatusPermanentRedirect {
			return http.ErrUseLastResponse
		}
	}
	// Понижение до открытого http не принимаем: Bearer панели Go снимает
	// только при смене хоста, то есть токен ушёл бы открытым текстом.
	if orig.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return http.ErrUseLastResponse
	}
	// Уход на чужой хост — не канонизация. Идти туда нельзя вдвойне: Go унёс бы
	// следом X-Api-Key (чувствительными он считает только Authorization и
	// Cookie), а любой ответ оттуда бот принял бы за ответ панели.
	if !sameSite(req.URL.Host, orig.URL.Host) {
		req.Header.Del("X-Api-Key")
		return http.ErrUseLastResponse
	}
	return nil
}

// sameEndpoint — редирект ведёт на тот же эндпоинт панели, просто записанный
// иначе: слэш в конце или снятый/добавленный префикс пути (фронт с
// `handle_path /panel*` уводит /panel/api/... на /api/...).
//
// Обе стороны обязаны остаться путём API панели (/api/...) — иначе портал
// caddy-security с кастомным маршрутом вроде /health совпал бы как «хвост»
// /api/system/health, и бот принял бы форму входа за панель.
func sameEndpoint(a, b string) bool {
	a, b = strings.TrimRight(a, "/"), strings.TrimRight(b, "/")
	if !isAPIPath(a) || !isAPIPath(b) {
		return false
	}
	if a == b {
		return true
	}
	long, short := a, b
	if len(long) < len(short) {
		long, short = short, long
	}
	// Отрезаемая часть должна быть целым сегментом, а не хвостом чужого слова:
	// /xapi/... не считается вариантом /api/....
	return strings.HasSuffix(long, short) && strings.HasPrefix(long[:len(long)-len(short)], "/")
}

// isAPIPath — путь ведёт в API панели. Все запросы клиента идут в /api/..., так
// что и цель редиректа обязана туда же.
func isAPIPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/") || strings.Contains(p, "/api/")
}

// sameSite — тот же адрес или его www-псевдоним (www.panel.example ↔
// panel.example). Шире не берём: панель на апексе иначе роднилась бы с любым
// поддоменом — включая клиентские и чужие на общем суффиксе вроде duckdns.org.
func sameSite(a, b string) bool {
	a, b = normHost(a), normHost(b)
	if a == "" || b == "" {
		return false
	}
	return a == b || a == "www."+b || b == "www."+a
}

// normHost приводит host[:port] к сравнимому виду: нижний регистр, без корневой
// точки в конце имени (panel.example.com. == panel.example.com) и без порта.
// Порт отбрасываем намеренно: смена порта на том же имени — это тот же сервер
// оператора (фронт на :80 уводит на :8443), а не чужой хост.
func normHost(hostport string) string {
	s := strings.ToLower(strings.TrimSpace(hostport))
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = s
	}
	return strings.TrimSuffix(host, ".")
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	if c.local {

		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	if c.apiKey != "" {
		req.Header.Set("X-API-Key", c.apiKey)
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	resp, ev, err := c.send(ctx, method, path, body)
	if ev != nil {
		c.appendLog(*ev)
	}
	return resp, err
}

// send — запрос к панели и его строка для журнала; nil — запрос не ушёл.
func (c *Client) send(ctx context.Context, method, path string, body any) (*http.Response, *APIEvent, error) {
	var r io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		r = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, nil, err
	}
	c.setHeaders(req)

	start := time.Now()
	resp, err := c.http.Do(req)
	ev := &APIEvent{Time: start, Method: method, Path: path, DurationMs: time.Since(start).Milliseconds()}
	if err != nil {
		ev.Err = err.Error()
		ev.ErrorKind = apiTransportErrorKind(err)
	} else {
		ev.Status = resp.StatusCode
	}
	return resp, ev, err
}

func apiTransportErrorKind(err error) APIErrorKind {
	var networkError net.Error
	var dnsError *net.DNSError
	var certificateError *tls.CertificateVerificationError
	var tlsHeader tls.RecordHeaderError
	var tlsAlert tls.AlertError
	var connectionError *net.OpError
	switch {
	case errors.Is(err, context.Canceled):
		return APIErrorCanceled
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout():
		return APIErrorTimeout
	case errors.As(err, &dnsError):
		return APIErrorDNS
	case errors.As(err, &certificateError), errors.As(err, &tlsHeader), errors.As(err, &tlsAlert):
		return APIErrorTLS
	case errors.Is(err, syscall.ECONNREFUSED):
		return APIErrorRefused
	case errors.As(err, &connectionError):
		return APIErrorNetwork
	default:
		return APIErrorOther
	}
}

func (c *Client) appendLog(ev APIEvent) {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	c.logs = append(c.logs, ev)
	if len(c.logs) > apiLogCap {
		c.logs = c.logs[len(c.logs)-apiLogCap:]
	}
}

func (c *Client) Logs() []APIEvent {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	out := make([]APIEvent, len(c.logs))
	copy(out, c.logs)
	return out
}

// ImportLogs переносит историю запросов из прежнего клиента: при смене секрета
// доступа клиент пересобирается, а лог API — это то, ради чего админ туда и
// смотрит, терять его на ровном месте нельзя.
func (c *Client) ImportLogs(ev []APIEvent) {
	if len(ev) == 0 {
		return
	}
	c.logMu.Lock()
	defer c.logMu.Unlock()
	c.logs = append(ev, c.logs...)
	if len(c.logs) > apiLogCap {
		c.logs = c.logs[len(c.logs)-apiLogCap:]
	}
}

func (c *Client) ClearLogs() {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	c.logs = nil
}

func (c *Client) Health(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, "/api/system/health", nil)
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return classifyHTTP(resp)
	}
	// 200 — ещё не значит «панель». Прокси установщика eGames в сборке
	// «панель+нода» отдаёт неавторизованным запросам сайт-заглушку с кодом 200,
	// и без этой проверки мастер отрапортовал бы об успехе. API панели отвечает
	// только JSON.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if isHTMLPage(resp, string(body)) {
		return notPanelErr(resp.StatusCode)
	}
	return nil
}

func (c *Client) SystemStats(ctx context.Context) (int, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/system/stats", nil)
	if err != nil {
		return 0, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, classifyHTTP(resp)
	}
	var out struct {
		Response struct {
			Users struct {
				TotalUsers int `json:"totalUsers"`
			} `json:"users"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, fmt.Errorf("разбор ответа панели: %w", err)
	}
	return out.Response.Users.TotalUsers, nil
}

// Remnawave 3.0.0 removed the user uuid from the API entirely (users are keyed
// by a numeric id) and dropped GET /api/users/by-telegram-id in favour of
// GET /api/users/stream?telegramId=. This client speaks both dialects and works
// out which one the panel in front of it uses, so one build keeps running
// against 2.7.4+ and 3.x alike.
type panelGen int32

const (
	genUnknown panelGen = iota
	genLegacy           // before 3.0.0: user addressed by uuid
	genV3               // 3.0.0+: user addressed by numeric id
)

// genRecheckEvery bounds how often an empty lookup may re-probe the panel, so a
// panel upgraded under a running bot is picked up without a restart while an
// unknown user doesn't double every request.
const genRecheckEvery = 10 * time.Minute

// UserRef identifies a panel user in whichever dialect the panel speaks. It is
// opaque to callers: they carry it around (a background retry, a log line) and
// hand it back to the client.
type UserRef struct {
	uuid string
	id   int64
}

func (r UserRef) Empty() bool { return r.uuid == "" && r.id <= 0 }

// Key is a stable string for dedup maps and log lines.
func (r UserRef) Key() string {
	if r.uuid != "" {
		return r.uuid
	}
	if r.id > 0 {
		return strconv.FormatInt(r.id, 10)
	}
	return ""
}

// path is the identifier as it goes into a URL path segment.
func (r UserRef) path() string { return url.PathEscape(r.Key()) }

// apply points a request body at this user the way the panel expects it.
func (r UserRef) apply(body map[string]any) map[string]any {
	if r.uuid != "" {
		body["uuid"] = r.uuid
	} else {
		body["id"] = r.id
	}
	return body
}

// hwidBody is the /api/hwid/devices body naming this user.
func (r UserRef) hwidBody() map[string]any {
	if r.uuid != "" {
		return map[string]any{"userUuid": r.uuid}
	}
	return map[string]any{"userId": r.id}
}

func (c *Client) generation() panelGen { return panelGen(c.gen.Load()) }

func (c *Client) noteGen(g panelGen) {
	if g != genUnknown {
		c.gen.Store(int32(g))
	}
}

// noteUser learns the dialect for free from any user payload that came back.
func (c *Client) noteUser(u *panelUser) {
	switch {
	case u == nil:
	case u.Uuid != "":
		c.noteGen(genLegacy)
	case u.ID > 0:
		c.noteGen(genV3)
	}
}

// probeGen asks the panel which dialect it speaks via /api/users/stream.
// Deliberately careful — a wrong answer here sends every lookup to a route the
// panel doesn't have:
//   - 200 counts only when the body really is a stream envelope (a proxy or a
//     catch-all answering 200 to anything proves nothing). The route exists
//     since 2.8.0 too, but there it ignores telegramId and its users still
//     carry a uuid — such a page means the pre-3.0.0 dialect;
//   - any other client-side refusal means a pre-3.0.0 panel. Not just 404: on
//     2.x the request matches GET /api/users/:uuid, whose uuid validation
//     answers 400;
//   - auth errors, rate limiting, 5xx and transport failures decide nothing —
//     the caller must treat that as "don't know", never as "no such user".
//
// Attempts are rate-limited by genRecheckEvery (including the fruitless ones),
// so a flaky panel can't turn every lookup into two requests, and the HTTP call
// is made outside the lock so concurrent lookups don't queue up behind it.
func (c *Client) probeGen(ctx context.Context) panelGen {
	c.probeMu.Lock()
	if g := c.generation(); !c.lastProbe.IsZero() && time.Since(c.lastProbe) < genRecheckEvery {
		c.probeMu.Unlock()
		return g
	}
	c.lastProbe = time.Now()
	c.probeMu.Unlock()

	resp, err := c.do(ctx, http.MethodGet, "/api/users/stream?size=1", nil)
	if err != nil {
		return c.generation()
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return c.generation()
		}
		var env struct {
			Response *struct {
				Users *[]struct {
					Uuid string `json:"uuid"`
				} `json:"users"`
			} `json:"response"`
		}
		if json.Unmarshal(body, &env) == nil && env.Response != nil && env.Response.Users != nil {
			g := genV3
			for _, u := range *env.Response.Users {
				if u.Uuid != "" {
					g = genLegacy
					break
				}
			}
			c.noteGen(g)
		}
	case undecidedStatus(resp.StatusCode):
		// auth / rate limit / server trouble — proves nothing
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		c.noteGen(genLegacy)
	}
	return c.generation()
}

// undecidedStatus marks answers that say nothing about the panel's API version.
func undecidedStatus(code int) bool {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusProxyAuthRequired,
		http.StatusRequestTimeout, http.StatusTooManyRequests:
		return true
	}
	return code >= 500
}

// resetGen forgets the cached dialect, so the next lookup probes again. Used
// when a route that must exist in that dialect answers "no such route" — e.g.
// the panel was rolled back from 3.x while the bot kept running.
func (c *Client) resetGen() {
	c.gen.Store(int32(genUnknown))
	c.probeMu.Lock()
	c.lastProbe = time.Time{}
	c.probeMu.Unlock()
}

// routeGone recognises the framework's "no such route here" 404 — the shape a
// panel answers with once an endpoint has been removed (3.0.0 dropped
// by-telegram-id): a message like "Cannot GET /api/...". The panel's own
// "no such user" 404 looks different (typed error, its own message), and a
// body that says neither is treated as the ordinary not-found so a panel that
// answers tersely keeps behaving exactly as before.
func routeGone(body []byte) bool {
	var env struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &env) != nil {
		return false
	}
	return strings.HasPrefix(env.Message, "Cannot ")
}

type panelUser struct {
	Uuid            string `json:"uuid"`
	ID              int64  `json:"id"`
	ShortUuid       string `json:"shortUuid"`
	ExpireAt        string `json:"expireAt"`
	SubscriptionURL string `json:"subscriptionUrl"`
	Tag             string `json:"tag"`
	Username        string `json:"username"`
	TelegramID      int64  `json:"telegramId"`
	Email           string `json:"email"`
	Status          string `json:"status"`

	// byEmail — учётка найдена по подтверждённой почте аккаунта кабинета
	// (см. findByAccountEmail): владение тогда доказано самим поиском.
	byEmail bool

	TrafficLimitStrategy string `json:"trafficLimitStrategy"`
	// HwidDeviceLimit: null — действует лимит по умолчанию панели, 0 —
	// устройства не ограничены, N — свой лимит.
	HwidDeviceLimit      *int            `json:"hwidDeviceLimit"`
	ExternalSquadRaw     json.RawMessage `json:"externalSquadUuid"`
	ActiveInternalSquads json.RawMessage `json:"activeInternalSquads"`

	TrafficLimitBytes int64 `json:"trafficLimitBytes"`
	// Used traffic moved into the nested userTraffic object in the panel
	// contract; the flat field is still read as a fallback for older payloads.
	UsedTrafficBytes int64 `json:"usedTrafficBytes"`
	// LifetimeUsedTrafficBytes — счётчик, который панель НЕ обнуляет на
	// границе периода. Плоское поле — фолбэк для старых полезных нагрузок,
	// как и у usedTrafficBytes.
	LifetimeUsedTrafficBytes int64 `json:"lifetimeUsedTrafficBytes"`
	UserTraffic              struct {
		UsedTrafficBytes         int64  `json:"usedTrafficBytes"`
		LifetimeUsedTrafficBytes int64  `json:"lifetimeUsedTrafficBytes"`
		OnlineAt                 string `json:"onlineAt"`
		FirstConnectedAt         string `json:"firstConnectedAt"`
		LastConnectedNodeUUID    string `json:"lastConnectedNodeUuid"`
	} `json:"userTraffic"`
	// Плоские поля активности — у панелей до появления userTraffic.
	OnlineAt         string `json:"onlineAt"`
	FirstConnectedAt string `json:"firstConnectedAt"`
	SubLastOpenedAt  string `json:"subLastOpenedAt"`
	SubLastUserAgent string `json:"subLastUserAgent"`
	// LastTrafficResetAt — момент, когда панель в последний раз обнулила
	// счётчик периода. Единственный ТОЧНЫЙ признак того, что период
	// сменился: сравнивать сам счётчик бесполезно, он и так бывает нулём.
	LastTrafficResetAt string `json:"lastTrafficResetAt"`
	// CreatedAt — от этого дня панель отсчитывает сброс MONTH_ROLLING.
	CreatedAt string `json:"createdAt"`
}

func (u *panelUser) externalSquad() (string, bool) {
	raw := bytes.TrimSpace(u.ExternalSquadRaw)
	if bytes.Equal(raw, []byte("null")) {
		return "", true
	}
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

// hwidLimit — свой лимит устройств; 0 — своего нет или он снят.
func (u *panelUser) hwidLimit() int {
	if u.HwidDeviceLimit == nil || *u.HwidDeviceLimit < 0 {
		return 0
	}
	return *u.HwidDeviceLimit
}

// ref is how this user is addressed by this panel: uuid before 3.0.0, numeric
// id from 3.0.0 on.
func (u *panelUser) ref() UserRef {
	if u == nil {
		return UserRef{}
	}
	return UserRef{uuid: u.Uuid, id: u.ID}
}

// usedBytes returns the user's used traffic regardless of where the panel put
// it in the payload (nested userTraffic, or the flat legacy field).
func (u *panelUser) usedBytes() int64 {
	if u == nil {
		return 0
	}
	if u.UserTraffic.UsedTrafficBytes > 0 {
		return u.UserTraffic.UsedTrafficBytes
	}
	return u.UsedTrafficBytes
}

// lifetimeBytes — израсходованное за всё время, без обнулений по периодам.
func (u *panelUser) lifetimeBytes() int64 {
	if u == nil {
		return 0
	}
	if u.UserTraffic.LifetimeUsedTrafficBytes > 0 {
		return u.UserTraffic.LifetimeUsedTrafficBytes
	}
	return u.LifetimeUsedTrafficBytes
}

type PanelUser struct {
	UUID                string
	Username            string
	TelegramID          int64
	Email               string
	ExpireAt            string
	SubscriptionURL     string
	Tag                 string
	Strategy            string
	DeviceLimit         int
	DeviceLimitRaw      *int
	InternalSquads      []string
	InternalSquadsKnown bool
	ExternalSquad       *string
	Status              string
	TrafficLimit        int64
	TrafficUsed         int64
	// TrafficLifetime — израсходованное за всё время: панель не обнуляет его
	// на границе периода, в отличие от TrafficUsed.
	TrafficLifetime int64
	// TrafficResetAt — когда панель в последний раз обнулила счётчик периода.
	TrafficResetAt string
	// ShortUUID identifies the user's subscription page.
	ShortUUID string
	// Активность: когда клиент был в сети, первое подключение, последняя
	// нода; у старых панелей — когда и каким клиентом открывалась подписка.
	// Пусто — панель не знает или не отдаёт.
	OnlineAt         string
	FirstConnectedAt string
	LastNodeUUID     string
	SubOpenedAt      string
	SubUserAgent     string
	// ID is the numeric identifier (panel 3.0.0+); UUID is the pre-3.0.0 one.
	// Ref is whichever of them this panel actually understands.
	ID  int64
	Ref UserRef
}

func toPanelUser(u *panelUser) *PanelUser {
	if u == nil || u.ref().Empty() {
		return nil
	}
	var squads []string
	var squadObjects []struct {
		UUID string `json:"uuid"`
	}
	rawSquads := bytes.TrimSpace(u.ActiveInternalSquads)
	known := len(rawSquads) > 0 && !bytes.Equal(rawSquads, []byte("null")) && json.Unmarshal(rawSquads, &squadObjects) == nil
	if known {
		squads = make([]string, 0, len(squadObjects))
		for _, squad := range squadObjects {
			if squad.UUID == "" {
				known = false
				break
			}
			squads = append(squads, squad.UUID)
		}
	}
	p := &PanelUser{
		UUID:                u.Uuid,
		ShortUUID:           u.ShortUuid,
		ID:                  u.ID,
		Ref:                 u.ref(),
		Username:            u.Username,
		TelegramID:          u.TelegramID,
		Email:               u.Email,
		ExpireAt:            u.ExpireAt,
		SubscriptionURL:     u.SubscriptionURL,
		Tag:                 u.Tag,
		Strategy:            u.TrafficLimitStrategy,
		DeviceLimit:         u.hwidLimit(),
		DeviceLimitRaw:      u.HwidDeviceLimit,
		InternalSquads:      squads,
		InternalSquadsKnown: known,
		Status:              u.Status,
		TrafficLimit:        u.TrafficLimitBytes,
		TrafficUsed:         u.usedBytes(),
		TrafficLifetime:     u.lifetimeBytes(),
		TrafficResetAt:      u.LastTrafficResetAt,
		OnlineAt:            firstNonEmpty(u.UserTraffic.OnlineAt, u.OnlineAt),
		FirstConnectedAt:    firstNonEmpty(u.UserTraffic.FirstConnectedAt, u.FirstConnectedAt),
		LastNodeUUID:        u.UserTraffic.LastConnectedNodeUUID,
		SubOpenedAt:         u.SubLastOpenedAt,
		SubUserAgent:        u.SubLastUserAgent,
	}
	if external, known := u.externalSquad(); known {
		p.ExternalSquad = &external
	}
	return p
}

const BotTag = "CHILLBOT"

// botUsername — имя, под которым бот заводит пользователя в панели.
func botUsername(telegramID int64) string {
	return fmt.Sprintf("tg_%d", telegramID)
}

// newUserBody — тело создания аккаунта в панели.
//
// telegramId уходит только у настоящих telegram-аккаунтов. Синтетический
// отрицательный идентификатор кабинетного аккаунта туда слать нельзя: панель
// разбирает JSON числом с плавающей точкой, а такие значения выходят за
// пределы точного диапазона и сохраняются округлёнными — обратно приходит уже
// другое число. Владение аккаунтом и так определяется по имени.
func newUserBody(telegramID int64, expire string) map[string]any {
	body := map[string]any{
		"username": botUsername(telegramID),
		"expireAt": expire,
		"tag":      BotTag,
	}
	if telegramID > 0 {
		body["telegramId"] = telegramID
	}
	return body
}

func ownedByBot(u *panelUser, telegramID int64) bool {
	if u == nil || telegramID == 0 {
		return false
	}
	if u.byEmail {
		return true
	}
	return u.TelegramID == telegramID || u.Username == botUsername(telegramID)
}

const BotTagAdd = "CHILLBOT_ADD"

const DefaultAddSubSuffix = "_addsub"

// addSubSuffixRe keeps the configured suffix inside what the panel accepts in a
// username; anything else would make every derived name invalid, silently
// disabling auto-discovery for everyone, so it falls back to the default.
var addSubSuffixRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,20}$`)

func normalizeAddSubSuffix(suffix string) string {
	if !addSubSuffixRe.MatchString(suffix) {
		return DefaultAddSubSuffix
	}
	return suffix
}

// addSubUsername builds B's panel username from A's ACTUAL username, which is
// exactly what the subscription middleware's auto-discovery looks up ("имя B =
// полное имя A + суффикс"). For bot-created accounts A is tg_<id>, so the name
// is unchanged; for accounts adopted from the panel (linked by telegramId, any
// username) this is what makes the merge discoverable at all.
func addSubUsername(mainUsername, suffix string) string {
	return mainUsername + normalizeAddSubSuffix(suffix)
}

// legacyAddSubUsername is the name older bot builds always used, regardless of
// A's real username. Still looked up, so an existing add-on user is recognised
// as the bot's own instead of being treated as someone else's account.
func legacyAddSubUsername(telegramID int64, suffix string) string {
	return fmt.Sprintf("tg_%d%s", telegramID, normalizeAddSubSuffix(suffix))
}

// panelUsernameRe mirrors the panel's own rule for usernames (3-36 chars of
// letters, digits, underscore and dash).
var panelUsernameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,36}$`)

// addSubNames returns the name B should live under, followed by the legacy name
// to fall back on (deduped). mainUsername may be empty when A is already gone —
// then only the legacy name is known. A derived name the panel would refuse
// (A's username is long enough that the suffix pushes it over 36 chars) falls
// back to the short legacy name, so syncing keeps working instead of failing on
// every call — the merge for that user then needs a manual binding.
func addSubNames(mainUsername string, telegramID int64, suffix string) []string {
	legacy := legacyAddSubUsername(telegramID, suffix)
	if mainUsername == "" {
		return []string{legacy}
	}
	want := addSubUsername(mainUsername, suffix)
	if want == legacy || !panelUsernameRe.MatchString(want) {
		return []string{legacy}
	}
	return []string{want, legacy}
}

// findAddSub returns the bot-owned add-on user B (nil when there is none) and
// the username B should live under. A user sitting on the wanted name that is
// NOT the bot's is an error; on the legacy name it is simply ignored, since
// that name is only consulted for migration.
func (c *Client) findAddSub(ctx context.Context, mainUsername string, telegramID int64, suffix string) (*PanelUser, string, error) {
	names := addSubNames(mainUsername, telegramID, suffix)
	want := names[0]
	for i, name := range names {
		u, err := c.FindByUsername(ctx, name)
		if err != nil {
			return nil, want, err
		}
		if u == nil || u.Ref.Empty() {
			continue
		}
		if u.Tag != BotTagAdd {
			if i == 0 {
				return nil, want, fmt.Errorf("addsub: пользователь %s принадлежит не боту", name)
			}
			continue
		}
		return u, want, nil
	}
	return nil, want, nil
}

// expired reports whether an RFC3339 expiry is in the past. Unparsable values
// are treated as not expired, so a panel quirk never silently skips a user.
func expired(expireAt string) bool {
	t, err := time.Parse(time.RFC3339, expireAt)
	if err != nil {
		return false
	}
	return !t.After(time.Now().UTC())
}

// AddSubOptions carries everything the bot decides about the add-on user B.
type AddSubOptions struct {
	// Suffix appended to A's username to build B's ("" = "_addsub").
	Suffix string
	// TrafficBytes is B's own traffic allowance; 0 = unlimited.
	TrafficBytes int64
	// InternalSquads are B's squads (B's servers are what gets merged in).
	InternalSquads []string
	// ResetTraffic zeroes B's counters. Must be set exactly when A's traffic
	// was reset too (paid renewal), so both subscriptions stay in step.
	ResetTraffic bool
	// MigrateLegacyName recreates an add-on that still lives under the old
	// tg_<id>+suffix name under the discoverable one. The panel has no rename,
	// so this DELETES the old user — which would break a manual binding wired
	// to its subscription URL in the middleware. Therefore it never runs on the
	// automatic paths: only from the explicit admin "sync everyone" action.
	MigrateLegacyName bool
	// OnlyExisting leaves users without an add-on alone: the pass rewrites the
	// add-ons that already exist and creates none.
	OnlyExisting bool
	Strategy     string
}

// AddSubUpsert reports what an upsert actually did.
type AddSubUpsert struct {
	// Done is true when B was created or updated (false = the user was skipped:
	// expired, no expiry, an add-on itself, or nothing to update under
	// OnlyExisting — not an error).
	Done bool
	// Legacy carries the username of an add-on found under the old naming
	// scheme. Outside migration it keeps being managed exactly as before and is
	// only reported, so an admin can decide when to move it.
	Legacy string
	// Migrated is true when that legacy user was replaced by a correctly named
	// one during this call.
	Migrated bool
}

// UpsertAddSub creates/updates the add-on user B for telegramID. B inherits
// expireAt, traffic-reset strategy and device limit from the main user A; only
// squads and traffic are overridden. B carries NO telegramId and tag
// CHILLBOT_ADD, so it never appears in by-telegram-id lookups.
func (c *Client) UpsertAddSub(ctx context.Context, telegramID int64, opt AddSubOptions) (AddSubUpsert, error) {
	a, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return AddSubUpsert{}, err
	}
	main := toPanelUser(a)
	if main == nil {
		return AddSubUpsert{}, nil
	}
	if main.TelegramID == 0 {
		main.TelegramID = telegramID
	}
	return c.UpsertAddSubForUser(ctx, *main, opt)
}

// UpsertAddSubForUser is UpsertAddSub for an already-fetched main user, so the
// admin backfill can walk the panel's user list without re-reading each user.
func (c *Client) UpsertAddSubForUser(ctx context.Context, main PanelUser, opt AddSubOptions) (res AddSubUpsert, err error) {
	if main.Ref.Empty() || main.ExpireAt == "" || expired(main.ExpireAt) {
		return res, nil
	}
	// Never build an add-on of an add-on.
	if main.Tag == BotTagAdd || strings.HasSuffix(main.Username, normalizeAddSubSuffix(opt.Suffix)) {
		return res, nil
	}
	limits := UserLimits{
		TrafficBytes:   opt.TrafficBytes,
		DeviceLimit:    main.DeviceLimit,
		Strategy:       main.Strategy,
		InternalSquads: opt.InternalSquads,
	}
	if opt.Strategy != "" {
		limits.Strategy = opt.Strategy
	}
	existing, want, err := c.findAddSub(ctx, main.Username, main.TelegramID, opt.Suffix)
	if err != nil {
		return res, err
	}
	if existing == nil && opt.OnlyExisting {
		return res, nil
	}
	mainDisabled := strings.EqualFold(main.Status, StatusDisabled)

	// An add-on still living under the legacy name can't be auto-discovered by
	// the middleware. It is NOT touched by default: an admin may have wired its
	// subscription URL into the middleware as a manual binding, and both
	// deleting it and letting it go stale would break a merge that works today.
	// So it keeps being managed exactly as before, and the move to the
	// discoverable name happens only on the explicit admin action.
	if existing != nil && existing.Username != want {
		res.Legacy = existing.Username
		if opt.MigrateLegacyName {
			// New user first, old one only after it exists — a failure in
			// between must never leave the subscriber without an add-on.
			if err := c.createAddSub(ctx, want, main, limits, opt.TrafficBytes, mainDisabled); err != nil {
				return res, err
			}
			res.Done = true
			if err := c.deleteUser(ctx, existing.Ref); err != nil {
				return res, err
			}
			res.Migrated = true
			return res, nil
		}
	}
	// A previous migration may have created the new B and then failed to delete
	// the old one. Once the new name resolves first, that leftover would never
	// be looked at again, so the migrating pass probes the legacy name too.
	if existing != nil && existing.Username == want && opt.MigrateLegacyName {
		if legacy := legacyAddSubUsername(main.TelegramID, opt.Suffix); legacy != want {
			if old, lerr := c.FindByUsername(ctx, legacy); lerr == nil && old != nil && old.Tag == BotTagAdd {
				res.Legacy = old.Username
				if err := c.deleteUser(ctx, old.Ref); err != nil {
					return res, err
				}
				res.Migrated = true
			}
		}
	}

	if existing != nil {
		patch := existing.Ref.apply(map[string]any{"expireAt": main.ExpireAt})
		// Status is only touched when the two are out of step: mirroring A's
		// block, or lifting a leftover block on B. Writing ACTIVE otherwise
		// would un-limit a B whose traffic the panel had just capped.
		switch {
		case mainDisabled:
			patch["status"] = StatusDisabled
		case strings.EqualFold(existing.Status, StatusDisabled):
			patch["status"] = "ACTIVE"
		}
		lim, err := c.liveLimits(ctx, limits, false)
		if err != nil {
			return res, err
		}
		applyLimits(patch, lim)
		// Unlike A, B's traffic allowance is fully bot-owned, so "unlimited"
		// (0) must be written explicitly instead of being left as-is.
		patch["trafficLimitBytes"] = opt.TrafficBytes
		if addSubEmail(main.Email) != "" && existing.Email == "" {
			patch["email"] = main.Email
		}
		if _, _, err := c.upsertCall(ctx, http.MethodPatch, "/api/users", patch); err != nil {
			return res, err
		}
		res.Done = true
		if opt.ResetTraffic {
			return res, c.ResetTraffic(ctx, existing.Ref)
		}
		return res, nil
	}

	if err := c.createAddSub(ctx, want, main, limits, opt.TrafficBytes, mainDisabled); err != nil {
		return res, err
	}
	res.Done = true
	return res, nil
}

// addSubEmail — почта, которую доп-подписка берёт у основной учётки ("" —
// никакой). Поиск по почте доп-подписки пропускает (тег CHILLBOT_ADD), так что
// общая почта двух учёток одного человека его не путает.
func addSubEmail(mainEmail string) string {
	if PanelEmailOK(mainEmail) {
		return mainEmail
	}
	return ""
}

func (c *Client) createAddSub(ctx context.Context, username string, main PanelUser, limits UserLimits, trafficBytes int64, disabled bool) error {
	body := map[string]any{
		"username": username,
		"expireAt": main.ExpireAt,
		"tag":      BotTagAdd,
	}
	if disabled {
		body["status"] = StatusDisabled
	}
	if e := addSubEmail(main.Email); e != "" {
		body["email"] = e
	}
	lim, err := c.liveLimits(ctx, limits, true)
	if err != nil {
		return err
	}
	applyLimits(body, lim)
	body["trafficLimitBytes"] = trafficBytes
	_, _, err = c.upsertCall(ctx, http.MethodPost, "/api/users", body)
	return err
}

// mainUsernameFor returns A's panel username, or "" when A is genuinely gone
// (deleted). A lookup FAILURE is returned as an error and never degraded to "":
// that would narrow the search to the legacy name and quietly skip a B living
// under the derived one — leaving a blocked user served or an orphan behind.
func (c *Client) mainUsernameFor(ctx context.Context, telegramID int64) (string, error) {
	a, err := c.findByTelegramOnce(ctx, telegramID)
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", nil
	}
	return a.Username, nil
}

// findAddSubFor resolves B for a telegram id, going through A's username.
func (c *Client) findAddSubFor(ctx context.Context, telegramID int64, suffix string) (*PanelUser, error) {
	main, err := c.mainUsernameFor(ctx, telegramID)
	if err != nil {
		return nil, err
	}
	u, _, err := c.findAddSub(ctx, main, telegramID, suffix)
	return u, err
}

func (c *Client) deleteUser(ctx context.Context, ref UserRef) error {
	resp, err := c.do(ctx, http.MethodDelete, "/api/users/"+ref.path(), nil)
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

// DeleteAddSub removes the add-on user B. Call it BEFORE deleting A, so B can
// still be resolved from A's username.
func (c *Client) DeleteAddSub(ctx context.Context, telegramID int64, suffix string) error {
	u, err := c.findAddSubFor(ctx, telegramID, suffix)
	if err != nil || u == nil || u.Ref.Empty() {
		return err
	}
	return c.deleteUser(ctx, u.Ref)
}

func (c *Client) SetAddSubEnabled(ctx context.Context, telegramID int64, suffix string, enable bool) error {
	u, err := c.findAddSubFor(ctx, telegramID, suffix)
	if err != nil || u == nil || u.Ref.Empty() {
		return err
	}
	status := StatusDisabled
	if enable {
		status = "ACTIVE"
	}
	resp, err := c.do(ctx, http.MethodPatch, "/api/users", u.Ref.apply(map[string]any{"status": status}))
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

// AddSubInfo is a read-only snapshot of the add-on subscription B, for the
// user-facing screens. Limit 0 means unlimited.
type AddSubInfo struct {
	Ref       UserRef
	Username  string
	Status    string
	Limit     int64
	Used      int64
	Exhausted bool
	// ExpireAt и URL — срок и ссылка доп-подписки (для карточки в веб-админке).
	ExpireAt string
	URL      string
	// InternalSquads — внутренние сквады доп-подписки.
	InternalSquads []string
}

// AddSubStatus returns B's traffic/status snapshot. ok=false when the user has
// no add-on subscription (or the panel can't be read) — callers then show
// nothing, so the screen degrades gracefully.
func (c *Client) AddSubStatus(ctx context.Context, telegramID int64, suffix string) (AddSubInfo, bool) {
	u, err := c.findAddSubFor(ctx, telegramID, suffix)
	if err != nil || u == nil || u.Ref.Empty() {
		return AddSubInfo{}, false
	}
	info := AddSubInfo{
		Ref:      u.Ref,
		Username: u.Username,
		Status:   u.Status,
		Limit:    u.TrafficLimit,
		Used:     u.TrafficUsed,
		ExpireAt: u.ExpireAt,
		URL:      u.SubscriptionURL,

		InternalSquads: u.InternalSquads,
	}
	info.Exhausted = info.Limit > 0 && info.Used >= info.Limit
	return info, true
}

// ResetAddSubDevices mirrors ResetDevicesByTelegramID onto the add-on user B:
// the middleware forwards the client's HWID headers to B as well, so B's device
// slots fill up with the same devices and must be freed by the same reset.
// found=false when the user has no add-on subscription.
func (c *Client) ResetAddSubDevices(ctx context.Context, telegramID int64, suffix string) (res DeviceResetResult, found bool, err error) {
	u, err := c.findAddSubFor(ctx, telegramID, suffix)
	if err != nil {
		return DeviceResetResult{}, false, err
	}
	if u == nil || u.Ref.Empty() {
		return DeviceResetResult{}, false, nil
	}
	res.Ref = u.Ref
	pre := c.hwidCount(ctx, u.Ref)
	if err := c.revokeUser(ctx, u.Ref); err != nil {
		return res, true, err
	}
	res.KeysRotated = true
	if derr := c.deleteAllHwidRetry(ctx, u.Ref, hwidSyncAttempts); derr != nil {
		res.HwidErr = derr
	} else {
		res.HwidCleared = true
		if pre > 0 {
			res.Removed = pre
		}
	}
	return res, true, nil
}

type UserLimits struct {
	TrafficBytes int64
	// TrafficSet — лимит трафика задан осознанно. Без этого признака ноль
	// неотличим от «не трогать», и «безлимит» (0 байт — панель снимает
	// ограничение) до панели не доезжал: купивший безлимит после триала
	// оставался с триальным лимитом. Пустой набор лимитов при этом обязан
	// по-прежнему ничего не менять — на нём держатся бонусные дни.
	TrafficSet     bool
	DeviceLimit    int
	InternalSquads []string
	ExternalSquad  string
	Strategy       string
	FromNow        bool
	// FromToday — срок отсчитывается от сегодня, а не от конца срока в
	// панели: у человека в грейсе там конец грейса, а не оплаченного срока.
	FromToday bool
}

func termBase(existing *panelUser, fromNow bool) *panelUser {
	if !fromNow || existing == nil || !IsEternal(existing.ExpireAt) {
		return existing
	}
	cp := *existing
	cp.ExpireAt = ""
	return &cp
}

// grantBase — от чего считать новый срок: termBase, а при FromToday — от
// сегодня.
func grantBase(existing *panelUser, l UserLimits) *panelUser {
	if !l.FromToday || existing == nil {
		return termBase(existing, l.FromNow)
	}
	cp := *existing
	cp.ExpireAt = ""
	return &cp
}

// CreateOrUpdateUser продлевает (или создаёт) подписку на months календарных
// месяцев от текущего конца. extraDays — поправка зачёта при смене тарифа:
// остаток старого тарифа конвертируется в дни нового по соотношению цен, и
// поправка (обычно отрицательная при апгрейде) сдвигает конец срока; ноль —
// обычное продление.
func (c *Client) CreateOrUpdateUser(ctx context.Context, telegramID int64, months, extraDays int, limits UserLimits) (string, string, error) {
	return c.grant(ctx, telegramID, limits, true, func(existing *panelUser) string {
		return nextExpire(grantBase(existing, limits), months, extraDays)
	})
}

const EternalExpire = "2099-07-01T00:00:00Z"

func IsEternal(raw string) bool {
	t, err := time.Parse(time.RFC3339, raw)
	return err == nil && t.UTC().Year() >= 2099
}

func (c *Client) GrantTraffic(ctx context.Context, telegramID int64, limits UserLimits) (GrantResult, error) {
	return c.grantCore(ctx, telegramID, limits, true, func(*panelUser) string { return EternalExpire })
}

type GrantResult struct {
	Link, ExpireAt string
	ResetErr       error
}

func (c *Client) CreateOrUpdateUserDays(ctx context.Context, telegramID int64, days int, limits UserLimits) (string, string, error) {
	return c.grant(ctx, telegramID, limits, false, func(existing *panelUser) string {
		return nextExpireDays(grantBase(existing, UserLimits{FromToday: limits.FromToday}), days, 0)
	})
}

// ExtendUserDays — покупка срока в днях (недельная подписка Tribute). Поправка
// зачёта extraDays сдвигает конец срока, но не раньше «сейчас + days» — как у
// CreateOrUpdateUser. Трафик сбрасывается только при reset: лимит в снимке —
// месячного срока тарифа, и сброс на каждом недельном продлении выдавал бы
// месячный объём каждую неделю. Когда сбрасывать, решает вызывающий.
func (c *Client) ExtendUserDays(ctx context.Context, telegramID int64, days, extraDays int, limits UserLimits, reset bool) (string, string, error) {
	return c.grant(ctx, telegramID, limits, reset, func(existing *panelUser) string {
		return nextExpireDays(grantBase(existing, limits), days, extraDays)
	})
}

// grant — общая выдача срока: учётке бота сдвигает конец срока и применяет
// лимиты, а если человека в панели нет — заводит его. Новый конец срока
// считает expire от найденной учётки (nil — её нет). reset — сбросить ли
// трафик продлённой учётке.
func (c *Client) grant(ctx context.Context, telegramID int64, limits UserLimits, reset bool, expire func(existing *panelUser) string) (string, string, error) {
	r, err := c.grantCore(ctx, telegramID, limits, reset, expire)
	return r.Link, r.ExpireAt, err
}

func (c *Client) grantCore(ctx context.Context, telegramID int64, limits UserLimits, reset bool, expire func(existing *panelUser) string) (GrantResult, error) {
	existing, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return GrantResult{}, err
	}
	until := expire(existing)
	email := c.emailToWrite(ctx, telegramID)

	if existing != nil && !existing.ref().Empty() {
		if !ownedByBot(existing, telegramID) {
			return GrantResult{}, fmt.Errorf("аккаунт этого пользователя создан НЕ через бота — изменять его запрещено")
		}
		patch := existing.ref().apply(map[string]any{"expireAt": until})
		// Учётке, заведённой до того, как бот стал вписывать почту, — при
		// продлении. Чужую почту в поле не трогаем.
		if email != "" && existing.Email == "" {
			patch["email"] = email
		}
		lim, err := c.liveLimits(ctx, limits, false)
		if err != nil {
			return GrantResult{}, err
		}
		applyLimits(patch, lim)
		link, expireAt, err := c.upsertCall(ctx, http.MethodPatch, "/api/users", patch)
		r := GrantResult{Link: link, ExpireAt: expireAt}
		if err == nil && reset {
			r.ResetErr = c.ResetTraffic(ctx, existing.ref())
		}
		return r, err
	}

	lim, err := c.liveLimits(ctx, limits, true)
	if err != nil {
		return GrantResult{}, err
	}
	body := newUserBody(telegramID, until)
	if email != "" {
		body["email"] = email
	}
	applyLimits(body, lim)
	link, expireAt, err := c.upsertCall(ctx, http.MethodPost, "/api/users", body)
	return GrantResult{Link: link, ExpireAt: expireAt}, err
}

func applyLimits(body map[string]any, l UserLimits) {
	if l.TrafficSet || l.TrafficBytes > 0 {
		body["trafficLimitBytes"] = l.TrafficBytes
	}
	if l.Strategy != "" {
		body["trafficLimitStrategy"] = l.Strategy
	}
	if l.DeviceLimit > 0 {
		body["hwidDeviceLimit"] = l.DeviceLimit
	}
	if len(l.InternalSquads) > 0 {
		body["activeInternalSquads"] = l.InternalSquads
	}
	if l.ExternalSquad != "" {
		body["externalSquadUuid"] = l.ExternalSquad
	}
}

type Squad struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

func (c *Client) ListSquads(ctx context.Context) ([]Squad, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/internal-squads", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response json.RawMessage `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}

	var obj struct {
		InternalSquads []Squad `json:"internalSquads"`
	}
	if json.Unmarshal(env.Response, &obj) == nil && len(obj.InternalSquads) > 0 {
		return obj.InternalSquads, nil
	}

	var arr []Squad
	if json.Unmarshal(env.Response, &arr) == nil {
		return arr, nil
	}
	return nil, nil
}

type ExternalSquad struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

func (c *Client) ListExternalSquads(ctx context.Context) ([]ExternalSquad, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/external-squads", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response struct {
			ExternalSquads []ExternalSquad `json:"externalSquads"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}
	return env.Response.ExternalSquads, nil
}

// SquadFull is an internal squad enriched with its inbound membership, used to
// map a plan's squad to the hosts (and thus countries) available to it.
type SquadFull struct {
	UUID          string
	Name          string
	InboundsCount int
	InboundUUIDs  []string
}

// ListSquadsFull returns internal squads with their inbound UUIDs and inbound
// count (GET /api/internal-squads).
func (c *Client) ListSquadsFull(ctx context.Context) ([]SquadFull, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/internal-squads", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response struct {
			InternalSquads []struct {
				UUID string `json:"uuid"`
				Name string `json:"name"`
				Info struct {
					InboundsCount int `json:"inboundsCount"`
				} `json:"info"`
				Inbounds []struct {
					UUID string `json:"uuid"`
				} `json:"inbounds"`
			} `json:"internalSquads"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}
	out := make([]SquadFull, 0, len(env.Response.InternalSquads))
	for _, sq := range env.Response.InternalSquads {
		sf := SquadFull{UUID: sq.UUID, Name: sq.Name, InboundsCount: sq.Info.InboundsCount}
		for _, ib := range sq.Inbounds {
			if ib.UUID != "" {
				sf.InboundUUIDs = append(sf.InboundUUIDs, ib.UUID)
			}
		}
		out = append(out, sf)
	}
	return out, nil
}

// Host is the subset of a panel host needed to derive available countries: its
// human-readable remark (the flag emoji plus the country name), the inbound it
// exposes, and which internal squads the panel serves it to.
type Host struct {
	UUID        string
	Remark      string
	InboundUUID string
	// ExcludedSquads — список исключённых сквадов панелей до 3.4.0.
	ExcludedSquads []string
	// SquadsMode и Squads — как то же самое устроено с 3.4.0: панель отдаёт
	// режим (EXCLUDE — сквады из списка хост не получают, ALLOW_ONLY — хост
	// получают ТОЛЬКО они) и сам список. Пустой режим = панель старее 3.4.0.
	SquadsMode string
	Squads     []string
	Disabled   bool
	Hidden     bool
	// Address — адрес, по которому подключается клиент; Nodes — ноды, на
	// которые хост указывает (админ отмечает их в панели сам, бывает пусто).
	Address string
	Nodes   []string
}

// Режимы доступа хоста к внутренним сквадам (панель 3.4.0+).
const (
	SquadsModeExclude   = "EXCLUDE"
	SquadsModeAllowOnly = "ALLOW_ONLY"
)

// ServesAny сообщает, достанется ли хост подписке с этими сквадами. Достаточно
// одного подходящего сквада: пользователю выдаются все сквады тарифа сразу, и
// хост, доступный хотя бы через один из них, у пользователя будет.
func (h Host) ServesAny(squads map[string]bool) bool {
	if len(squads) == 0 {
		return false
	}
	switch h.SquadsMode {
	case SquadsModeAllowOnly:
		for _, s := range h.Squads {
			if squads[s] {
				return true
			}
		}
		return false
	case "":
		// Панель до 3.4.0: плоский список исключений, смысл тот же, что у
		// EXCLUDE.
		return notAllListed(h.ExcludedSquads, squads)
	}
	// EXCLUDE и любой режим, которого мы ещё не знаем: считаем по списку так
	// же, как EXCLUDE — этот режим панель ставит по умолчанию, а молча
	// раздавать хост всем на незнакомом режиме опаснее.
	return notAllListed(h.Squads, squads)
}

// notAllListed — есть ли в наборе сквад, которого нет в списке.
func notAllListed(list []string, squads map[string]bool) bool {
	listed := make(map[string]bool, len(list))
	for _, x := range list {
		listed[x] = true
	}
	for s := range squads {
		if !listed[s] {
			return true
		}
	}
	return false
}

// ListHosts returns all panel hosts (GET /api/hosts).
func (c *Client) ListHosts(ctx context.Context) ([]Host, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/hosts", nil)
	if err != nil {
		return nil, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyHTTP(resp)
	}
	var env struct {
		Response []struct {
			UUID    string `json:"uuid"`
			Remark  string `json:"remark"`
			Inbound struct {
				ConfigProfileInboundUUID string `json:"configProfileInboundUuid"`
			} `json:"inbound"`
			// До 3.4.0 — плоский список исключений.
			ExcludedInternalSquads []string `json:"excludedInternalSquads"`
			// С 3.4.0 список заменён объектом с режимом; старое поле панель
			// больше не отдаёт, поэтому читаем оба вида.
			InternalSquads struct {
				Mode   string   `json:"mode"`
				Squads []string `json:"squads"`
			} `json:"internalSquads"`
			IsDisabled bool     `json:"isDisabled"`
			IsHidden   bool     `json:"isHidden"`
			Address    string   `json:"address"`
			Nodes      []string `json:"nodes"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("разбор ответа панели: %w", err)
	}
	out := make([]Host, 0, len(env.Response))
	for _, h := range env.Response {
		out = append(out, Host{
			UUID:           h.UUID,
			Remark:         h.Remark,
			InboundUUID:    h.Inbound.ConfigProfileInboundUUID,
			ExcludedSquads: h.ExcludedInternalSquads,
			SquadsMode:     h.InternalSquads.Mode,
			Squads:         h.InternalSquads.Squads,
			Disabled:       h.IsDisabled,
			Hidden:         h.IsHidden,
			Address:        h.Address,
			Nodes:          h.Nodes,
		})
	}
	return out, nil
}

func (c *Client) ResetTraffic(ctx context.Context, ref UserRef) error {
	resp, err := c.do(ctx, http.MethodPost, "/api/users/"+ref.path()+"/actions/reset-traffic", nil)
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

// SetTrafficLimit переписывает ТОЛЬКО потолок трафика, не трогая срок.
//
// Отдельный метод, а не CreateOrUpdateUserDays с нулём дней: тот всегда шлёт
// expireAt, и бонусный трафик двигал бы дату окончания подписки на «сейчас+0»
// у всех, чей срок в панели уже истёк.
func (c *Client) SetTrafficLimit(ctx context.Context, ref UserRef, bytes int64) error {
	if ref.Empty() {
		return errors.New("пустая ссылка на пользователя панели")
	}
	patch := ref.apply(map[string]any{"trafficLimitBytes": bytes})
	_, _, err := c.upsertCall(ctx, http.MethodPatch, "/api/users", patch)
	return err
}

// SetDeviceLimit changes only the hardware limit; nil uses the panel default.
func (c *Client) SetDeviceLimit(ctx context.Context, ref UserRef, limit *int) error {
	if ref.Empty() || (limit != nil && *limit < 0) {
		return errors.New("invalid device limit")
	}
	patch := ref.apply(map[string]any{"hwidDeviceLimit": limit})
	_, _, err := c.upsertCall(ctx, http.MethodPatch, "/api/users", patch)
	return err
}

func (c *Client) SetInternalSquads(ctx context.Context, ref UserRef, squads []string) error {
	if ref.Empty() {
		return errors.New("empty user reference")
	}
	if squads == nil {
		squads = []string{}
	}
	patch := ref.apply(map[string]any{"activeInternalSquads": squads})
	response, err := c.upsertUser(ctx, http.MethodPatch, "/api/users", patch)
	if err != nil {
		return err
	}
	user := toPanelUser(&response)
	if user == nil || !user.InternalSquadsKnown {
		user, err = c.FindByRef(ctx, ref.Key())
		if err != nil {
			return err
		}
	}
	if user == nil || user.Ref.Key() != ref.Key() || !user.InternalSquadsKnown ||
		!slices.Equal(slices.Sorted(slices.Values(user.InternalSquads)), slices.Sorted(slices.Values(squads))) {
		return errors.New("panel did not confirm internal squads")
	}
	return nil
}

func (c *Client) SetExternalSquad(ctx context.Context, ref UserRef, squad string) error {
	if ref.Empty() {
		return errors.New("empty user reference")
	}
	var value any
	if squad != "" {
		value = squad
	}
	patch := ref.apply(map[string]any{"externalSquadUuid": value})
	user, err := c.upsertUser(ctx, http.MethodPatch, "/api/users", patch)
	if err != nil {
		return err
	}
	actual, known := user.externalSquad()
	if !known || actual != squad {
		return errors.New("panel did not confirm external squad")
	}
	return nil
}

// SetUserExpiry updates the deadline without replacing the plan terms.
func (c *Client) SetUserExpiry(ctx context.Context, ref UserRef, deadline time.Time) error {
	if ref.Empty() || deadline.IsZero() {
		return errors.New("invalid user or expiry")
	}
	patch := ref.apply(map[string]any{"expireAt": deadline.UTC().Format(time.RFC3339Nano)})
	_, rawExpiry, err := c.upsertCall(ctx, http.MethodPatch, "/api/users", patch)
	if err != nil {
		return err
	}
	actual, err := time.Parse(time.RFC3339, rawExpiry)
	if err != nil || !actual.Equal(deadline) {
		return errors.New("panel did not confirm expiry")
	}
	return nil
}

// ClampAddSubExpiry shortens an existing add-on without creating it or
// changing its status. A previously shorter deadline stays in place.
func (c *Client) ClampAddSubExpiry(ctx context.Context, main *PanelUser, telegramID int64, suffix string, deadline time.Time) error {
	addon, _, err := c.findAddSub(ctx, main.Username, telegramID, suffix)
	if err != nil || addon == nil {
		return err
	}
	expiry, err := time.Parse(time.RFC3339, addon.ExpireAt)
	if err != nil {
		return err
	}
	if expiry.After(deadline) {
		return c.SetUserExpiry(ctx, addon.Ref, deadline)
	}
	return nil
}

func (c *Client) DeleteByTelegramID(ctx context.Context, telegramID int64) (bool, error) {
	u, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return false, err
	}
	if u == nil || u.ref().Empty() {
		return false, nil
	}
	if !ownedByBot(u, telegramID) {
		return false, fmt.Errorf("аккаунт <code>%d</code> создан НЕ через бота — удалять его запрещено", telegramID)
	}
	if err := c.deleteUser(ctx, u.ref()); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) setSubEnabled(ctx context.Context, telegramID int64, enable bool) (bool, error) {
	u, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return false, err
	}
	if u == nil || u.ref().Empty() {
		return false, nil
	}
	if !ownedByBot(u, telegramID) {
		return false, fmt.Errorf("аккаунт <code>%d</code> создан НЕ через бота — управлять им запрещено", telegramID)
	}
	status := "DISABLED"
	if enable {
		status = "ACTIVE"
	}
	body := u.ref().apply(map[string]any{"status": status})
	resp, err := c.do(ctx, http.MethodPatch, "/api/users", body)
	if err != nil {
		return false, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return false, classifyHTTP(resp)
	}
	return true, nil
}

func (c *Client) DisableByTelegramID(ctx context.Context, telegramID int64) (bool, error) {
	return c.setSubEnabled(ctx, telegramID, false)
}

func (c *Client) EnableByTelegramID(ctx context.Context, telegramID int64) (bool, error) {
	return c.setSubEnabled(ctx, telegramID, true)
}

// DeviceResetResult reports what ResetDevicesByTelegramID actually did on the
// panel, so callers can warn on a partial result.
type DeviceResetResult struct {
	Ref         UserRef // panel user reference (set once found); lets the caller keep retrying delete-all
	KeysRotated bool    // proxy credentials rotated (all connected devices dropped)
	HwidCleared bool    // all HWID device registrations deleted (slots freed)
	Removed     int     // HWID devices removed (best-effort, from the pre-count)
	HwidErr     error   // delete-all still failing after the synchronous retries (keys were still rotated)
}

// ResetDevicesByTelegramID fully resets a user's devices: it rotates the proxy
// credentials — dropping every currently connected client while keeping the same
// subscription URL — AND deletes all of the user's HWID device registrations,
// freeing the per-user device slots. Both endpoints exist on every supported
// panel (minimum 2.7.4). The credential rotation hard-fails the reset; the HWID
// delete-all is retried a few times synchronously and, if it still fails, is
// reported via HwidErr so the caller can keep retrying it in the background
// (res.UUID carries the panel uuid for that). The reset itself is not failed by
// a delete-all miss, since the rotation has already applied.
// found=false when the user is unknown to the panel.
func (c *Client) ResetDevicesByTelegramID(ctx context.Context, telegramID int64) (res DeviceResetResult, found bool, err error) {
	u, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return DeviceResetResult{}, false, err
	}
	if u == nil || u.ref().Empty() {
		return DeviceResetResult{}, false, nil
	}
	if !ownedByBot(u, telegramID) {
		return DeviceResetResult{}, false, fmt.Errorf("аккаунт <code>%d</code> создан НЕ через бота — управлять им запрещено", telegramID)
	}
	res.Ref = u.ref()

	// Count devices first so we can report how many slots were freed (best-effort).
	pre := c.hwidCount(ctx, u.ref())

	// 1) Rotate credentials — drops every connected device. Hard-fails the reset.
	if err := c.revokeUser(ctx, u.ref()); err != nil {
		return res, true, err
	}
	res.KeysRotated = true

	// 2) Delete all HWID registrations so the device-limit slots are freed.
	//    Retried synchronously a few times; a persistent failure is handed back
	//    via HwidErr for the caller to finish in the background (until success).
	if derr := c.deleteAllHwidRetry(ctx, u.ref(), hwidSyncAttempts); derr != nil {
		res.HwidErr = derr
	} else {
		res.HwidCleared = true
		if pre > 0 {
			res.Removed = pre
		}
	}
	return res, true, nil
}

// deleteAllHwidRetry calls deleteAllHwid until it succeeds, ctx is done, or (when
// maxAttempts > 0) maxAttempts have been made, backing off exponentially between
// tries. maxAttempts <= 0 means "keep going until ctx is done". Returns the last
// error seen (nil on success).
func (c *Client) deleteAllHwidRetry(ctx context.Context, ref UserRef, maxAttempts int) error {
	base := c.hwidRetryBase
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	maxb := c.hwidRetryMax
	if maxb <= 0 {
		maxb = 30 * time.Second
	}
	backoff := base
	var last error
	for attempt := 1; ; attempt++ {
		if last = c.deleteAllHwid(ctx, ref); last == nil {
			return nil
		}
		if ctx.Err() != nil {
			return last
		}
		if maxAttempts > 0 && attempt >= maxAttempts {
			return last
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return last
		case <-t.C:
		}
		if backoff < maxb {
			if backoff *= 2; backoff > maxb {
				backoff = maxb
			}
		}
	}
}

// DeleteAllHwidUntil keeps retrying the HWID delete-all (with backoff) until it
// succeeds or ctx is done. Used for the best-effort background cleanup after a
// device reset whose synchronous delete-all attempts didn't get through.
func (c *Client) DeleteAllHwidUntil(ctx context.Context, ref UserRef) error {
	return c.deleteAllHwidRetry(ctx, ref, 0)
}

// revokeUser rotates the user's proxy credentials
// (POST /api/users/{uuid}/actions/revoke with revokeOnlyPasswords=true), keeping
// the same subscription URL so clients only need to refresh to reconnect.
func (c *Client) revokeUser(ctx context.Context, ref UserRef) error {
	body := map[string]any{"revokeOnlyPasswords": true}
	resp, err := c.do(ctx, http.MethodPost, "/api/users/"+ref.path()+"/actions/revoke", body)
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

// deleteAllHwid removes every HWID device registered to the user
// (POST /api/hwid/devices/delete-all with {userUuid}).
func (c *Client) deleteAllHwid(ctx context.Context, ref UserRef) error {
	resp, err := c.do(ctx, http.MethodPost, "/api/hwid/devices/delete-all", ref.hwidBody())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

// hwidCount returns the number of HWID devices currently registered to the user,
// or -1 when it can't be determined. Best-effort; never fails the caller.
func (c *Client) hwidCount(ctx context.Context, ref UserRef) int {
	resp, err := c.do(ctx, http.MethodGet, "/api/hwid/devices/"+ref.path(), nil)
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return -1
	}
	var env struct {
		Response struct {
			Total   int               `json:"total"`
			Devices []json.RawMessage `json:"devices"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return -1
	}
	if env.Response.Total > 0 {
		return env.Response.Total
	}
	return len(env.Response.Devices)
}

// Статусы пользователя в панели. Раньше объявлен был только DISABLED, а
// EXPIRED и LIMITED не упоминались нигде — поэтому истёкшая подписка и
// исчерпанный трафик показывались как «активна».
const (
	StatusActive   = "ACTIVE"
	StatusDisabled = "DISABLED"
	StatusExpired  = "EXPIRED"
	StatusLimited  = "LIMITED"
)

func (c *Client) SubscriptionFull(ctx context.Context, telegramID int64) (url, expireAt, status string, ok bool) {
	url, expireAt, status, ok, _ = c.SubscriptionState(ctx, telegramID)
	return url, expireAt, status, ok
}

// SubscriptionState — как SubscriptionFull, но с ошибкой.
//
// Различать «панель ответила: такого пользователя нет» и «панель недоступна»
// обязательно: без этого авария панели выглядит для платящего клиента как
// «подписки у вас нет, купите заново». Внутри клиента различие есть и
// поддерживается аккуратно (sentinel-ошибки, routeGone, undecidedStatus) — и
// схлопывалось в один false ровно здесь, на последнем шаге.
func (c *Client) SubscriptionState(ctx context.Context, telegramID int64) (url, expireAt, status string, found bool, err error) {
	s, found, err := c.SubscriptionSnapshot(ctx, telegramID)
	return s.URL, s.ExpireAt, s.Status, found, err
}

// SubSnapshot — подписка пользователя одним ответом панели: ссылка, срок,
// статус и трафик текущего периода (TrafficLimit 0 — безлимит). NextReset —
// когда панель обнулит счётчик; нулевое — не обнулит (безлимит, NO_RESET,
// срок кончится раньше) или неизвестно.
type SubSnapshot struct {
	URL          string
	ExpireAt     string
	Status       string
	TrafficUsed  int64
	TrafficLimit int64
	NextReset    time.Time
	// InternalSquads — внутренние сквады учётки.
	InternalSquads []string
}

// SubscriptionSnapshot — как SubscriptionState, но с трафиком; запрос к
// панели тот же.
func (c *Client) SubscriptionSnapshot(ctx context.Context, telegramID int64) (SubSnapshot, bool, error) {
	u, err := c.findByTelegramOnce(ctx, telegramID)
	if err != nil {
		return SubSnapshot{}, false, err
	}
	if u == nil || u.SubscriptionURL == "" {
		return SubSnapshot{}, false, nil
	}
	snap := SubSnapshot{
		URL:          u.SubscriptionURL,
		ExpireAt:     u.ExpireAt,
		Status:       u.Status,
		TrafficUsed:  u.usedBytes(),
		TrafficLimit: u.TrafficLimitBytes,
	}
	if pu := toPanelUser(u); pu != nil {
		snap.InternalSquads = pu.InternalSquads
	}
	if u.TrafficLimitBytes > 0 {
		created, _ := time.Parse(time.RFC3339, u.CreatedAt)
		next := NextTrafficReset(u.TrafficLimitStrategy, created, time.Now())
		if exp, err := time.Parse(time.RFC3339, u.ExpireAt); err == nil && next.After(exp) {
			next = time.Time{}
		}
		snap.NextReset = next
	}
	return snap, true, nil
}

// DeviceInfo is a read-only snapshot of a user's HWID devices.
// Used is the number of devices currently registered on the subscription;
// Limit is the per-user device limit. HasLimit is false when no explicit
// positive limit is set: OwnLimit=false means the panel default applies (see
// HwidDefaults, ExtSquad picks the rule), OwnLimit=true with 0 — no limit.
type DeviceInfo struct {
	Used     int
	Limit    int
	HasLimit bool
	OwnLimit bool
	ExtSquad string
	// List — сами устройства, как их вернула панель. Пусто, если панель отдала
	// только счётчик: список — не обязательная часть ответа, и экран обязан
	// пережить его отсутствие.
	List []Device
}

// Device — одно устройство из HWID-регистраций пользователя. Поля, кроме
// самого отпечатка, у панели nullable: клиенты присылают заголовки как умеют,
// и половина полей приходит пустой. Время панель отдаёт в RFC3339; нулевое
// значение означает «панель не сказала», а не «сегодня».
type Device struct {
	HWID      string
	Platform  string
	OSVersion string
	Model     string
	// UserAgent — подпись клиентского приложения. Часто единственное, что
	// вообще приходит: модель присылают не все клиенты, а UA — почти всегда.
	UserAgent string
	FirstSeen time.Time
	LastSeen  time.Time
}

// panelDevice — тот же объект в терминах панели (контракт HwidUserDeviceSchema
// не менялся от 2.7.3 до 3.4.x).
type panelDevice struct {
	HWID        string  `json:"hwid"`
	Platform    *string `json:"platform"`
	OSVersion   *string `json:"osVersion"`
	DeviceModel *string `json:"deviceModel"`
	UserAgent   *string `json:"userAgent"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

func nullStr(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func devTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return t
}

// DevicesByTelegramID returns the connected/allowed device counts for a user.
// Read-only: it never registers or deletes devices. ok=false when the user
// is unknown to the panel or HWID data is unavailable.
func (c *Client) DevicesByTelegramID(ctx context.Context, telegramID int64) (DeviceInfo, bool) {
	u, err := c.findByTelegramOnce(ctx, telegramID)
	if err != nil || u == nil || u.ref().Empty() {
		return DeviceInfo{}, false
	}
	externalSquad, _ := u.externalSquad()
	info := DeviceInfo{
		Limit:    u.hwidLimit(),
		HasLimit: u.hwidLimit() > 0,
		OwnLimit: u.HwidDeviceLimit != nil,
		ExtSquad: externalSquad,
	}

	resp, err := c.do(ctx, http.MethodGet, "/api/hwid/devices/"+u.ref().path(), nil)
	if err != nil {
		return DeviceInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DeviceInfo{}, false
	}
	var env struct {
		Response struct {
			Total   int           `json:"total"`
			Devices []panelDevice `json:"devices"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return DeviceInfo{}, false
	}
	info.Used = env.Response.Total
	if info.Used == 0 && len(env.Response.Devices) > 0 {
		info.Used = len(env.Response.Devices)
	}
	for _, d := range env.Response.Devices {
		if strings.TrimSpace(d.HWID) == "" {
			// Без отпечатка устройство неотличимо от соседнего и показывать
			// его нечем: в счётчике оно уже учтено панелью.
			continue
		}
		info.List = append(info.List, Device{
			HWID:      strings.TrimSpace(d.HWID),
			Platform:  nullStr(d.Platform),
			OSVersion: nullStr(d.OSVersion),
			Model:     nullStr(d.DeviceModel),
			UserAgent: nullStr(d.UserAgent),
			FirstSeen: devTime(d.CreatedAt),
			LastSeen:  devTime(d.UpdatedAt),
		})
	}
	// Сверху — то, что подключалось последним: на экране с ограничением по
	// длине обрезается хвост, и обрезать надо самое старое.
	sort.SliceStable(info.List, func(i, j int) bool {
		return info.List[i].LastSeen.After(info.List[j].LastSeen)
	})
	return info, true
}

// errPanelDialect is returned when the panel can't be asked which API version
// it speaks. Callers must surface it: silently reporting "no such user" would
// turn a temporary panel outage into "your subscription is gone", and a renewal
// into creating a second account.
var errPanelDialect = errors.New("не удалось определить версию API панели")

type lookupMemoKey struct{}

// lookupMemo — найденные в панели пользователи в пределах одного показа экрана.
// nil в карте значит «в панели такого нет».
type lookupMemo struct {
	mu   sync.Mutex
	seen map[int64]*panelUser
}

// WithLookupMemo делает так, что в пределах этого ctx читающие вызовы
// (подписка, устройства, доп-подписка) ищут пользователя в панели один раз, а
// не каждый заново. Только для показа экрана: вызовы, меняющие пользователя,
// памятью не пользуются и всегда спрашивают панель.
func WithLookupMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(lookupMemoKey{}).(*lookupMemo); ok {
		return ctx
	}
	return context.WithValue(ctx, lookupMemoKey{}, &lookupMemo{seen: map[int64]*panelUser{}})
}

// findByTelegramOnce — findByTelegram с памятью показа (см. WithLookupMemo).
// Без памяти в ctx это обычный поиск. Ошибка не запоминается.
func (c *Client) findByTelegramOnce(ctx context.Context, telegramID int64) (*panelUser, error) {
	m, _ := ctx.Value(lookupMemoKey{}).(*lookupMemo)
	if m == nil {
		return c.findByTelegram(ctx, telegramID)
	}
	m.mu.Lock()
	u, ok := m.seen[telegramID]
	m.mu.Unlock()
	if !ok {
		var err error
		if u, err = c.findByTelegram(ctx, telegramID); err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.seen[telegramID] = u
		m.mu.Unlock()
	}
	if u == nil {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}

// findByTelegram resolves a user by telegram id in whichever dialect the panel
// speaks (see panelGen).
func (c *Client) findByTelegram(ctx context.Context, telegramID int64) (*panelUser, error) {
	if telegramID < 0 {
		// Синтетическая личность аккаунта веб-кабинета, заведённого по почте.
		// Фильтр панели принимает только неотрицательный telegramId
		// (в контракте z.number().nonnegative(), проверка глобальная), поэтому
		// отрицательное значение — это HTTP 400, а не «никого не нашли», и
		// поиск по нему обрывает всю выдачу. Такие аккаунты ищем по имени:
		// маршрут by-username есть и до 3.0.0, и после.
		u, err := c.findByBotUsername(ctx, telegramID)
		if err != nil || u != nil {
			return u, err
		}
		return c.findByAccountEmail(ctx, telegramID)
	}
	if c.generation() == genV3 {
		u, gone, err := c.findByTelegramStream(ctx, telegramID)
		if err != nil {
			return nil, err
		}
		if !gone {
			return u, nil
		}
		// The route that must exist on 3.x is gone: the panel was rolled back.
		c.resetGen()
	}
	// Legacy route first while the dialect is unknown: on a pre-3.0.0 panel a
	// found user answers the question by itself, at no extra cost.
	u, gone, err := c.findByTelegramLegacy(ctx, telegramID)
	if err != nil {
		return nil, err
	}
	if u != nil {
		return u, nil
	}
	if !gone && c.generation() == genLegacy {
		// Known pre-3.0.0 panel answering its own "no such user".
		return nil, nil
	}
	// Either the route is gone (3.x), or the dialect isn't settled yet: ask
	// once (the answer is cached) instead of guessing.
	switch c.probeGen(ctx) {
	case genV3:
		u2, gone2, err2 := c.findByTelegramStream(ctx, telegramID)
		if err2 != nil {
			return nil, err2
		}
		if gone2 {
			return nil, errPanelDialect
		}
		return u2, nil
	case genLegacy:
		if gone {
			// The legacy route JUST answered "gone" while the cached probe still
			// says legacy (the panel was upgraded moments ago and the probe is
			// inside its recheck window). Trusting the stale cache here would
			// report "no such user" and let a renewal create a second account —
			// fail loudly instead; the cache expires within minutes.
			return nil, errPanelDialect
		}
		return nil, nil
	}
	if gone {
		// The old route is definitely gone and we could not find out what
		// replaced it — reporting "no such user" here would look like a lost
		// subscription and make a renewal create a second account.
		return nil, errPanelDialect
	}
	return nil, nil
}

// findByTelegramStream is the 3.0.0+ lookup: GET /api/users/stream?telegramId=.
// gone=true means the route can't answer this (not there — wrong base URL, or
// a panel older than 2.8.0 — or there without the telegramId filter, as on 2.8.x).
func (c *Client) findByTelegramStream(ctx context.Context, telegramID int64) (u *panelUser, gone bool, err error) {
	path := "/api/users/stream?size=1&telegramId=" + strconv.FormatInt(telegramID, 10)
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, classifyHTTP(resp)
	}
	var env struct {
		Response struct {
			Users []panelUser `json:"users"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, false, err
	}
	// Never trust the filter blindly: a panel (or anything in front of it) that
	// ignores telegramId would otherwise hand out another subscriber's account.
	for i := range env.Response.Users {
		if env.Response.Users[i].TelegramID != telegramID {
			continue
		}
		c.noteUser(&env.Response.Users[i])
		return &env.Response.Users[i], false, nil
	}
	if len(env.Response.Users) > 0 {
		// Someone else came back, so the filter was not applied (2.8.x has this
		// route without it). Treat it like a missing route: "no such user" here
		// would let a renewal create a second account.
		return nil, true, nil
	}
	return nil, false, nil
}

// findByTelegramLegacy is the pre-3.0.0 lookup, removed by the panel in 3.0.0.
// gone=true means the route itself no longer exists, as opposed to the panel
// answering that it has no such user.
func (c *Client) findByTelegramLegacy(ctx context.Context, telegramID int64) (u *panelUser, gone bool, err error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/users/by-telegram-id/"+strconv.FormatInt(telegramID, 10), nil)
	if err != nil {
		return nil, false, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, routeGone(body), nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, classifyHTTP(resp)
	}
	var env struct {
		Response json.RawMessage `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, false, err
	}
	var arr []panelUser
	if json.Unmarshal(env.Response, &arr) == nil {
		if len(arr) > 0 {
			c.noteUser(&arr[0])
			return &arr[0], false, nil
		}
		if env.Response != nil && string(env.Response) != "null" {
			// The route answered with its own (empty) list, and it exists only
			// before 3.0.0: the dialect is settled without asking /users/stream,
			// which on 2.8.x answers too but ignores telegramId.
			c.noteGen(genLegacy)
		}
	}
	var one panelUser
	if json.Unmarshal(env.Response, &one) == nil && !one.ref().Empty() {
		c.noteUser(&one)
		return &one, false, nil
	}
	return nil, false, nil
}

func (c *Client) FindByTelegramID(ctx context.Context, telegramID int64) (*PanelUser, error) {
	u, err := c.findByTelegram(ctx, telegramID)
	if err != nil {
		return nil, err
	}
	return toPanelUser(u), nil
}

// OwnedUser — основная учётка человека, которую бот вправе менять: та же, что
// находит и продлевает выдача срока. nil — учётки нет или она не бота.
func (c *Client) OwnedUser(ctx context.Context, telegramID int64) (*PanelUser, error) {
	u, err := c.findByTelegram(ctx, telegramID)
	if err != nil || u == nil {
		return nil, err
	}
	if !ownedByBot(u, telegramID) {
		return nil, nil
	}
	return toPanelUser(u), nil
}

// PatchUser меняет поля учётки одним запросом и возвращает её из ответа панели.
func (c *Client) PatchUser(ctx context.Context, ref UserRef, fields map[string]any) (*PanelUser, error) {
	if ref.Empty() {
		return nil, errors.New("empty user reference")
	}
	u, err := c.upsertUser(ctx, http.MethodPatch, "/api/users", ref.apply(fields))
	if err != nil {
		return nil, err
	}
	return toPanelUser(&u), nil
}

func (c *Client) FindByUsername(ctx context.Context, username string) (*PanelUser, error) {
	return c.fetchOne(ctx, "/api/users/by-username/"+url.PathEscape(username))
}

// FindByRef looks a user up by whatever identifier this panel uses in paths:
// the uuid before 3.0.0, the numeric id from 3.0.0 on.
func (c *Client) FindByRef(ctx context.Context, ref string) (*PanelUser, error) {
	return c.fetchOne(ctx, "/api/users/"+url.PathEscape(ref))
}

func (c *Client) fetchOne(ctx context.Context, path string) (*PanelUser, error) {
	u, err := c.fetchOneRaw(ctx, path)
	if err != nil || u == nil {
		return nil, err
	}
	return toPanelUser(u), nil
}

// fetchOneRaw — тот же одиночный запрос, но во внутреннем виде: он нужен там,
// где ответ идёт дальше по внутренним путям (поиск по имени вместо telegramId).
func (c *Client) fetchOneRaw(ctx context.Context, path string) (*panelUser, error) {
	u, _, err := c.fetchOneRawGone(ctx, path)
	return u, err
}

// fetchOneRawGone дополнительно отличает «нет такого маршрута» от «нет такого
// пользователя»: обе беды панель отдаёт кодом 404, а различаются они телом.
func (c *Client) fetchOneRawGone(ctx context.Context, path string) (*panelUser, bool, error) {
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, routeGone(body), nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, classifyHTTP(resp)
	}
	var env struct {
		Response panelUser `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, false, fmt.Errorf("разбор ответа панели: %w", err)
	}
	c.noteUser(&env.Response)
	return &env.Response, false, nil
}

// findByBotUsername ищет аккаунт по имени, которое бот сам ему дал. Нужен для
// личностей без Telegram (см. findByTelegram), где фильтр по telegramId
// неприменим.
func (c *Client) findByBotUsername(ctx context.Context, telegramID int64) (*panelUser, error) {
	u, gone, err := c.fetchOneRawGone(ctx, "/api/users/by-username/"+url.PathEscape(botUsername(telegramID)))
	if err != nil {
		return nil, err
	}
	if gone {
		// Отвечает не панель, а что-то перед ней: маршрут by-username есть во
		// всех поддерживаемых версиях. Принять это за «нет пользователя»
		// значило бы завести человеку второй аккаунт и потерять оплаченную
		// подписку — ровно то, от чего бережётся поиск по telegramId.
		return nil, errPanelDialect
	}
	// Пустой конверт равнозначен «нет такого пользователя» — так же, как в
	// поиске по telegramId: иначе продление ушло бы патчить пустую ссылку.
	if u == nil || u.ref().Empty() {
		return nil, nil
	}
	return u, nil
}

func (c *Client) ListUsersPage(ctx context.Context, start, size int) ([]PanelUser, int, error) {
	resp, err := c.do(ctx, http.MethodGet, "/api/users?start="+strconv.Itoa(start)+"&size="+strconv.Itoa(size), nil)
	if err != nil {
		return nil, 0, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, classifyHTTP(resp)
	}
	var env struct {
		Response struct {
			Users []panelUser `json:"users"`
			Total int         `json:"total"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, 0, fmt.Errorf("разбор ответа панели: %w", err)
	}
	out := make([]PanelUser, 0, len(env.Response.Users))
	for i := range env.Response.Users {
		c.noteUser(&env.Response.Users[i])
		if pu := toPanelUser(&env.Response.Users[i]); pu != nil {
			out = append(out, *pu)
		}
	}
	return out, env.Response.Total, nil
}

func (c *Client) LinkTelegramID(ctx context.Context, ref UserRef, telegramID int64, setTag bool) error {
	body := ref.apply(map[string]any{"telegramId": telegramID})
	if setTag {
		body["tag"] = BotTag
	}
	resp, err := c.do(ctx, http.MethodPatch, "/api/users", body)
	if err != nil {
		return fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if !writeOK(resp.StatusCode) {
		return classifyHTTP(resp)
	}
	return nil
}

func (c *Client) upsertCall(ctx context.Context, method, path string, body any) (string, string, error) {
	user, err := c.upsertUser(ctx, method, path, body)
	return user.SubscriptionURL, user.ExpireAt, err
}

func (c *Client) upsertUser(ctx context.Context, method, path string, body any) (panelUser, error) {
	resp, err := c.do(ctx, method, path, body)
	if err != nil {
		return panelUser{}, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return panelUser{}, classifyHTTP(resp)
	}
	var env struct {
		Response panelUser `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return panelUser{}, err
	}
	c.noteUser(&env.Response)
	return env.Response, nil
}

func nextExpire(existing *panelUser, months, extraDays int) string {
	now := time.Now().UTC()
	base := now
	if existing != nil && existing.ExpireAt != "" {
		if t, err := time.Parse(time.RFC3339, existing.ExpireAt); err == nil && t.After(base) {
			base = t
		}
	}
	next := base.AddDate(0, months, 0).AddDate(0, 0, extraDays)
	// Поправка зачёта не может съесть купленные месяцы: как бы ни был мал
	// остаток, оплаченный срок отсчитывается минимум от «сейчас».
	if floor := now.AddDate(0, months, 0); next.Before(floor) {
		next = floor
	}
	return next.Format(time.RFC3339)
}

// nextExpireDays — nextExpire для срока в днях.
func nextExpireDays(existing *panelUser, days, extraDays int) string {
	now := time.Now().UTC()
	base := now
	if existing != nil && existing.ExpireAt != "" {
		if t, err := time.Parse(time.RFC3339, existing.ExpireAt); err == nil && t.After(base) {
			base = t
		}
	}
	next := base.AddDate(0, 0, days+extraDays)
	if floor := now.AddDate(0, 0, days); next.Before(floor) {
		next = floor
	}
	return next.Format(time.RFC3339)
}

// writeOK covers every success code a write may answer with across panel
// generations: 3.0.0 turned several 200s into 201 (create) and 204/202
// (delete and background work), so a fixed 200 check would break on it.
func writeOK(code int) bool {
	switch code {
	case http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent:
		return true
	}
	return false
}

// looksJSON отличает ответ API панели (всегда JSON) от HTML/текста, который
// подсовывает реверс-прокси: страница входа портала, заглушка, «401
// Unauthorized» плейн-текстом от caddy-security.
func looksJSON(body string) bool {
	s := strings.TrimSpace(body)
	return strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")
}

// looksHTML — тело ответа является веб-страницей: заглушка прокси или форма
// входа портала. API панели HTML не отдаёт никогда.
func looksHTML(body string) bool {
	s := strings.ToLower(strings.TrimSpace(body))
	s = strings.TrimPrefix(s, "\ufeff")
	return strings.HasPrefix(s, "<!doctype") || strings.HasPrefix(s, "<html") ||
		(strings.HasPrefix(s, "<") && strings.Contains(s, "<html"))
}

// isHTMLPage — ответ отдан как веб-страница. Content-Type надёжнее тела:
// заглушка может начинаться с комментария или пролога, а начало <html> —
// оказаться за пределами прочитанного куска.
func isHTMLPage(resp *http.Response, body string) bool {
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return true
	}
	return looksHTML(body)
}

// proxyGateErr — общая подсказка на случай, когда запрос не дошёл до панели:
// его завернул реверс-прокси перед ней. Отдельная формулировка нужна потому,
// что «проверьте API-token» тут уводит не туда — токен ни при чём.
func proxyGateErr(status int, where string) error {
	if where != "" {
		where = " → " + where
	}
	return fmt.Errorf("запрос не дошёл до API панели (HTTP %d%s) — его увёл в сторону прокси перед ней. "+
		"Если панель закрыта аддоном «Caddy with security» — задайте ключ в переменной CADDY_AUTH_API_TOKEN; "+
		"если прокси установщика eGames — укажите куку ИМЯ=ЗНАЧЕНИЕ в «Система → Подключение к панели»; "+
		"если панель ничем не закрыта — проверьте адрес панели, по нему отвечает не она", status, where)
}

// notPanelErr — по адресу панели ответила веб-страница. Так выглядит и
// сайт-заглушка сборки eGames «панель+нода» (200), и форма входа портала
// caddy-security, и просто чужой сайт по опечатке в адресе.
func notPanelErr(status int) error {
	return fmt.Errorf("по адресу панели отвечает веб-страница, а не API (HTTP %d). "+
		"Если панель закрыта аддоном «Caddy with security» — задайте ключ в переменной CADDY_AUTH_API_TOKEN; "+
		"если прокси установщика eGames — укажите куку ИМЯ=ЗНАЧЕНИЕ в «Система → Подключение к панели»; "+
		"иначе проверьте адрес панели", status)
}

// httpsUpgrade — редирект просто переводит тот же адрес с http на https.
// Клиент по нему не пошёл только потому, что метод небезопасный: 301/302/303
// потеряли бы тело запроса.
func httpsUpgrade(req *http.Request, location string) bool {
	if req == nil || req.URL == nil || req.URL.Scheme != "http" || location == "" {
		return false
	}
	u, err := req.URL.Parse(location)
	if err != nil || u.Scheme != "https" {
		return false
	}
	return sameSite(u.Host, req.URL.Host) || normHost(u.Host) == normHost(req.URL.Host)
}

func classifyHTTP(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	snippet := strings.TrimSpace(string(body))
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		// Редирект на /api бывает только от прокси: caddy-security уводит
		// запрос без ключа на страницу входа портала. Но самый частый случай
		// проще и к защите отношения не имеет — адрес панели записан как http,
		// а прокси перекидывает на https; про него и говорим отдельно, иначе
		// человек пойдёт искать несуществующий у него аддон.
		loc := resp.Header.Get("Location")
		if httpsUpgrade(resp.Request, loc) {
			return fmt.Errorf("панель отвечает только по https (HTTP %d → %s): "+
				"адрес панели записан через http. Исправьте его на https:// — "+
				"«Система → Подключение к панели»", resp.StatusCode, loc)
		}
		return proxyGateErr(resp.StatusCode, loc)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		// caddy-security на неверный X-Api-Key отвечает плейн-текстом
		// «401 Unauthorized», панель — JSON. По телу и различаем, кому
		// адресовать претензию. Пустое тело не улика: так отвечает и панель с
		// протухшим API-token — тогда оставляем прежнюю формулировку.
		if snippet != "" && !looksJSON(snippet) {
			return proxyGateErr(resp.StatusCode, "")
		}
		return fmt.Errorf("панель отклонила доступ (HTTP %d): проверьте API-token. %s", resp.StatusCode, snippet)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("эндпоинт не найден (HTTP 404): проверьте URL панели")
	default:
		return fmt.Errorf("панель вернула HTTP %d: %s", resp.StatusCode, snippet)
	}
}
