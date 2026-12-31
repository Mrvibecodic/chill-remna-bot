package remnawave

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"remnabot/internal/model"
)

// Геочек нод (панель и нода 3.3.0+): панель ставит проверку в очередь, нода
// выполняет её до минуты, результат забирается по номеру задачи.

var (
	// ErrGeoCheckUnsupported — у панели нет геочека.
	ErrGeoCheckUnsupported = errors.New("геочек появился в панели Remnawave 3.3.0, эта панель старее")
	// ErrGeoCheckNodeOld — геочека нет у самой ноды.
	ErrGeoCheckNodeOld = errors.New("нода не умеет геочек: нужна Remnawave Node 3.3.0 или новее")
	// ErrGeoCheckScope — токену не выдано право на геочек.
	ErrGeoCheckScope = errors.New("API-токену панели не хватает права на геочек (connections:geocheck и connections:geocheck-result)")
)

// StartGeoCheck ставит проверку ноды в очередь и возвращает номер задачи.
func (c *Client) StartGeoCheck(ctx context.Context, nodeUUID string) (string, error) {
	resp, err := c.do(ctx, http.MethodPost, "/api/connections/geocheck/"+url.PathEscape(nodeUUID), map[string]any{})
	if err != nil {
		return "", fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if err := geoCheckHTTP(resp); err != nil {
		return "", err
	}
	var env struct {
		Response struct {
			JobID string `json:"jobId"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return "", fmt.Errorf("разбор ответа панели: %w", err)
	}
	if env.Response.JobID == "" {
		return "", errors.New("панель не вернула номер проверки")
	}
	return env.Response.JobID, nil
}

// GeoCheckResult — итог проверки. done=false — нода ещё проверяет. Опрос идёт
// раз в несколько секунд, поэтому в журнал запросов попадают только сбои.
func (c *Client) GeoCheckResult(ctx context.Context, jobID string) (report *model.GeoReport, done bool, err error) {
	resp, ev, err := c.send(ctx, http.MethodGet, "/api/connections/geocheck/"+url.PathEscape(jobID), nil)
	if ev != nil && (err != nil || resp.StatusCode != http.StatusOK) {
		c.appendLog(*ev)
	}
	if err != nil {
		return nil, false, fmt.Errorf("нет связи с панелью: %w", err)
	}
	defer resp.Body.Close()
	if err := geoCheckHTTP(resp); err != nil {
		// Панель или прокси перед ней могли моргнуть — проверка при этом идёт.
		retry := resp.StatusCode >= http.StatusInternalServerError || resp.StatusCode == http.StatusTooManyRequests
		return nil, !retry, err
	}
	var env struct {
		Response struct {
			IsCompleted bool `json:"isCompleted"`
			IsFailed    bool `json:"isFailed"`
			Result      *struct {
				Success bool            `json:"success"`
				Message string          `json:"message"`
				Report  json.RawMessage `json:"rawReport"`
			} `json:"result"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		// Оборванный ответ стоит запросить снова, отчёт незнакомого вида — нет.
		var typeErr *json.UnmarshalTypeError
		return nil, errors.As(err, &typeErr), fmt.Errorf("разбор ответа панели: %w", err)
	}
	r := env.Response
	switch {
	case r.IsFailed:
		return nil, true, errors.New("панель не смогла выполнить проверку")
	case !r.IsCompleted:
		return nil, false, nil
	case r.Result == nil:
		return nil, true, errors.New("панель вернула пустой результат")
	case !r.Result.Success || len(r.Result.Report) == 0 || string(r.Result.Report) == "null":
		msg := strings.TrimSpace(r.Result.Message)
		// Нода старее 3.3.0 отвечает панели «404»: маршрута у неё нет.
		if msg == "" || strings.Contains(msg, "404") {
			return nil, true, ErrGeoCheckNodeOld
		}
		return nil, true, errors.New(msg)
	}
	var full geoReport
	if err := json.Unmarshal(r.Result.Report, &full); err != nil {
		return nil, true, fmt.Errorf("разбор ответа панели: %w", err)
	}
	blocks := full.blocks()
	if !geoConclusive(blocks) {
		return nil, true, errors.New("нода не смогла проверить ни одного сервиса")
	}
	return &model.GeoReport{Blocks: blocks, IP: full.ip(), Detail: geoDetail(r.Result.Report)}, true, nil
}

// geoDetailMax — предел полного отчёта; обычный — около 40 КБ.
const geoDetailMax = 1 << 20

// geoDetail — отчёт для хранения; nil — слишком велик, тогда у администратора
// остаются только строки пользователя.
func geoDetail(raw json.RawMessage) json.RawMessage {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil || b.Len() > geoDetailMax {
		return nil
	}
	return bytes.ToValidUTF8(b.Bytes(), []byte("?"))
}

// geoConclusive — отчёт что-то говорит о сервисах. Нода без сети присылает
// отчёт из одних ошибок: он не должен заменить прежний.
func geoConclusive(blocks map[string][]model.GeoItem) bool {
	if len(blocks[model.GeoBlockCountry])+len(blocks[model.GeoBlockServices]) > 0 {
		return true
	}
	known := func(it model.GeoItem) bool { return it.State != model.GeoStateUnknown }
	return slices.ContainsFunc(blocks[model.GeoBlockAI], known) || slices.ContainsFunc(blocks[model.GeoBlockAccess], known)
}

func geoCheckHTTP(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		return nil
	case http.StatusNotFound:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if routeGone(body) {
			return ErrGeoCheckUnsupported
		}
		return errors.New("панель не нашла ноду или результат проверки (HTTP 404)")
	case http.StatusForbidden:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if looksJSON(string(body)) {
			return ErrGeoCheckScope
		}
		return proxyGateErr(resp.StatusCode, "")
	}
	return classifyHTTP(resp)
}

// geoReport — нужное из отчёта утилиты geocheck (schema 1).
type geoReport struct {
	Identity struct {
		IPv4 string `json:"ipv4"`
		IPv6 string `json:"ipv6"`
	} `json:"identity"`
	Consensus map[string][]struct {
		Code    string  `json:"code"`
		Percent float64 `json:"percent"`
	} `json:"consensus"`
	Geo        map[string][]geoCheck `json:"geo"`
	Reputation *struct {
		Type        string `json:"type"`
		Risk        int    `json:"risk"`
		Proxy       bool   `json:"proxy"`
		VPN         bool   `json:"vpn"`
		Tor         bool   `json:"tor"`
		Scraper     bool   `json:"scraper"`
		Compromised bool   `json:"compromised"`
		Error       string `json:"error"`
	} `json:"reputation"`
	Access []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		State  string `json:"state"`
		Region string `json:"region"`
	} `json:"stash_checks"`
	AI []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"ai_endpoints"`
	Path *struct {
		Targets []struct {
			ID      string  `json:"id"`
			Name    string  `json:"name"`
			Verdict string  `json:"verdict"`
			RTT     float64 `json:"rtt_ms"`
		} `json:"targets"`
	} `json:"connectivity"`
}

// ip — внешний адрес ноды.
func (r *geoReport) ip() string { return cmp.Or(r.Identity.IPv4, r.Identity.IPv6) }

type geoCheck struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Kind string         `json:"kind"`
	IPv4 *geoCheckValue `json:"ipv4"`
	IPv6 *geoCheckValue `json:"ipv6"`
}

type geoCheckValue struct {
	Value string `json:"value"`
}

// value — ответ проверки: по IPv4, а если по нему ответа нет — по IPv6.
func (c geoCheck) value() string {
	for _, v := range []*geoCheckValue{c.IPv4, c.IPv6} {
		if v != nil && v.Value != "" {
			return v.Value
		}
	}
	return ""
}

// geoAIAccess — проверки доступа к самим ИИ-сервисам, остальные проверки
// доступа — прочие сервисы.
var geoAIAccess = []string{"chatgpt_web", "chatgpt_app", "claude_access", "gemini_access", "notebooklm_access"}

// blocks раскладывает отчёт по блокам экрана пользователя.
func (r *geoReport) blocks() map[string][]model.GeoItem {
	out := map[string][]model.GeoItem{}
	add := func(block string, it model.GeoItem) {
		if it.ID != "" {
			out[block] = append(out[block], it)
		}
	}
	for _, family := range []string{"ipv4", "ipv6"} {
		if rows := r.Consensus[family]; len(rows) > 0 {
			if code := geoCode(rows[0].Code); code != "" {
				add(model.GeoBlockCountry, model.GeoItem{ID: "consensus", Country: code, Percent: int(math.Round(rows[0].Percent))})
			}
			break
		}
	}
	for _, x := range r.Access {
		block := model.GeoBlockAccess
		if slices.Contains(geoAIAccess, x.ID) {
			block = model.GeoBlockAI
		}
		add(block, model.GeoItem{ID: x.ID, Name: x.Name, State: geoState(x.State), Country: geoCode(x.Region)})
	}
	for _, x := range r.AI {
		if x.ID != "" {
			add(model.GeoBlockAI, model.GeoItem{ID: "api_" + x.ID, Name: x.Name + " API", State: geoState(x.State)})
		}
	}
	for _, x := range r.Geo["services"] {
		// То же, что youtube_premium_access, другим способом: два ответа на
		// один вопрос могли бы разойтись.
		if x.ID == "youtube_premium" {
			continue
		}
		if x.Kind == "country" {
			if code := geoCode(x.value()); code != "" {
				add(model.GeoBlockServices, model.GeoItem{ID: x.ID, Name: x.Name, Country: code})
			}
			continue
		}
		state := geoState(x.value())
		// У проверки «blocked» ответ «yes» — плохой исход: сервис открывается,
		// но с капчей.
		if x.Kind == "blocked" {
			switch state {
			case model.GeoStateYes:
				state = model.GeoStatePartial
			case model.GeoStateNo:
				state = model.GeoStateYes
			}
		}
		add(model.GeoBlockAccess, model.GeoItem{ID: x.ID, Name: x.Name, State: state})
	}
	for _, x := range r.Geo["geoip"] {
		if code := geoCode(x.value()); code != "" {
			add(model.GeoBlockGeoIP, model.GeoItem{ID: x.ID, Name: x.Name, Country: code})
		}
	}
	if p := r.Reputation; p != nil && p.Error == "" {
		if p.Type != "" {
			add(model.GeoBlockReputation, model.GeoItem{ID: "type", Value: strings.ToLower(p.Type)})
		}
		add(model.GeoBlockReputation, model.GeoItem{ID: "risk", Percent: p.Risk})
		// «Хостинг» в признаки не идёт: это уже сказано типом адреса.
		var flags []string
		for _, f := range []struct {
			on   bool
			name string
		}{{p.Proxy, "proxy"}, {p.VPN, "vpn"}, {p.Tor, "tor"}, {p.Scraper, "scraper"}, {p.Compromised, "compromised"}} {
			if f.on {
				flags = append(flags, f.name)
			}
		}
		add(model.GeoBlockReputation, model.GeoItem{ID: "flags", Value: strings.Join(flags, ",")})
	}
	if r.Path != nil {
		for _, x := range r.Path.Targets {
			it := model.GeoItem{ID: x.ID, Name: x.Name, State: model.GeoStateYes, MS: int(math.Ceil(x.RTT))}
			if x.Verdict == "unreachable" || x.RTT <= 0 {
				it.State, it.MS = model.GeoStateNo, 0
			}
			add(model.GeoBlockPath, it)
		}
	}
	return out
}

func geoState(s string) string {
	switch strings.ToLower(s) {
	case "available", "reachable", "yes":
		return model.GeoStateYes
	case "restricted":
		return model.GeoStatePartial
	case "blocked", "no":
		return model.GeoStateNo
	}
	return model.GeoStateUnknown
}

// geoCode — код страны строчными буквами; "" — это не код страны.
func geoCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) != 2 || s[0] < 'a' || s[0] > 'z' || s[1] < 'a' || s[1] > 'z' {
		return ""
	}
	return s
}
