package remnawave

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"remnabot/internal/model"
)

func geoClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
}

func geoItem(items []model.GeoItem, id string) model.GeoItem {
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	return model.GeoItem{}
}

// Отчёт testdata/geocheck.json — вывод `geocheck --demo --json` версии 0.3.0
// без трассировок.
func TestGeoCheckReportBlocks(t *testing.T) {
	report, err := os.ReadFile("testdata/geocheck.json")
	if err != nil {
		t.Fatal(err)
	}
	polls := 0
	c := geoClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/connections/geocheck/node-1":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"response":{"jobId":"7"}}`))
		case "GET /api/connections/geocheck/7":
			if polls++; polls == 1 {
				_, _ = w.Write([]byte(`{"response":{"isCompleted":false,"isFailed":false,"result":null}}`))
				return
			}
			_, _ = w.Write([]byte(`{"response":{"isCompleted":true,"isFailed":false,"result":{"success":true,"nodeUuid":"node-1","image":null,"message":null,"rawReport":` + string(report) + `}}}`))
		default:
			t.Errorf("лишний запрос %s %s", r.Method, r.URL.Path)
		}
	})
	ctx := context.Background()
	job, err := c.StartGeoCheck(ctx, "node-1")
	if err != nil || job != "7" {
		t.Fatalf("запуск: %q %v", job, err)
	}
	if _, done, err := c.GeoCheckResult(ctx, job); done || err != nil {
		t.Fatalf("идущая проверка: done=%v err=%v", done, err)
	}
	r, done, err := c.GeoCheckResult(ctx, job)
	if err != nil || !done {
		t.Fatalf("итог: done=%v err=%v", done, err)
	}
	b := r.Blocks
	if !json.Valid(r.Detail) || !strings.Contains(string(r.Detail), `"ipv4":"198.51.100.34"`) {
		t.Errorf("полный отчёт: %.200s", r.Detail)
	}
	if r.IP != "198.51.100.34" {
		t.Errorf("адрес: %q", r.IP)
	}
	for _, tc := range []struct {
		block string
		want  model.GeoItem
	}{
		{model.GeoBlockCountry, model.GeoItem{ID: "consensus", Country: "nl", Percent: 88}},
		{model.GeoBlockAI, model.GeoItem{ID: "claude_access", Name: "Claude", State: model.GeoStateNo}},
		{model.GeoBlockAI, model.GeoItem{ID: "gemini_access", Name: "Gemini", State: model.GeoStateYes, Country: "nl"}},
		{model.GeoBlockAI, model.GeoItem{ID: "api_deepseek", Name: "DeepSeek API", State: model.GeoStateNo}},
		{model.GeoBlockAccess, model.GeoItem{ID: "youtube_premium_access", Name: "YouTube Premium", State: model.GeoStatePartial}},
		// Капчи нет («blocked: no») — сервис работает.
		{model.GeoBlockAccess, model.GeoItem{ID: "google_captcha", Name: "Google Search captcha", State: model.GeoStateYes}},
		{model.GeoBlockServices, model.GeoItem{ID: "chatgpt", Name: "ChatGPT", Country: "de"}},
		{model.GeoBlockGeoIP, model.GeoItem{ID: "ipregistry", Name: "ipregistry.co", Country: "gb"}},
		{model.GeoBlockReputation, model.GeoItem{ID: "type", Value: "hosting"}},
		{model.GeoBlockReputation, model.GeoItem{ID: "risk", Percent: 13}},
		{model.GeoBlockReputation, model.GeoItem{ID: "flags"}},
		{model.GeoBlockPath, model.GeoItem{ID: "google", Name: "google.com", State: model.GeoStateYes, MS: 4}},
	} {
		if got := geoItem(b[tc.block], tc.want.ID); got != tc.want {
			t.Errorf("%s: %+v, ожидалось %+v", tc.block, got, tc.want)
		}
	}
	if it := geoItem(b[model.GeoBlockAccess], "youtube_premium"); it.ID != "" {
		t.Errorf("YouTube Premium попал в отчёт дважды: %+v", it)
	}
	// Опрос результата журнал запросов не засоряет.
	if n := len(c.Logs()); n != 1 {
		t.Errorf("в журнале %d запросов, ожидался один (запуск)", n)
	}
}

// Внешний адрес — IPv4, а у ноды без него — IPv6. Отчёт без адреса годится.
func TestGeoCheckIP(t *testing.T) {
	for identity, want := range map[string]string{
		`"identity":{"ipv4":"198.51.100.1","ipv6":"2001:db8::1"},`: "198.51.100.1",
		`"identity":{"ipv4":"","ipv6":"2001:db8::1"},`:             "2001:db8::1",
		`"identity":{"ipv4":null,"ipv6":"2001:db8::1"},`:           "2001:db8::1",
		`"identity":null,`: "", ``: "",
	} {
		c := geoClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"response":{"isCompleted":true,"result":{"success":true,"rawReport":{` + identity + `"stash_checks":[{"id":"claude_access","name":"Claude","state":"available"}]}}}}`))
		})
		if r, _, err := c.GeoCheckResult(context.Background(), "1"); err != nil || r.IP != want {
			t.Errorf("%s: %+v %v", identity, r, err)
		}
	}
}

func TestGeoCheckRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"старая панель", `{"message":"Cannot POST /api/connections/geocheck/n","error":"Not Found","statusCode":404}`, 404, ErrGeoCheckUnsupported},
		{"нет права", `{"message":"Forbidden","statusCode":403}`, 403, ErrGeoCheckScope},
	} {
		c := geoClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		})
		if _, err := c.StartGeoCheck(ctx, "n"); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	for _, tc := range []struct{ name, body, want string }{
		{"старая нода", `{"response":{"isCompleted":true,"isFailed":false,"result":{"success":false,"image":null,"rawReport":null,"message":"Request failed with status code 404"}}}`, "3.3.0"},
		{"уже идёт", `{"response":{"isCompleted":true,"isFailed":false,"result":{"success":false,"image":null,"rawReport":null,"message":"Geocheck: a run is already in progress."}}}`, "already in progress"},
		{"нода без сети", `{"response":{"isCompleted":true,"isFailed":false,"result":{"success":true,"rawReport":{"stash_checks":[{"id":"claude_access","name":"Claude","state":"error"}],"ai_endpoints":[{"id":"openai","name":"OpenAI","state":"error"}],"connectivity":{"targets":[{"id":"google","verdict":"unreachable"}]}}}}}`, "ни одного сервиса"},
		{"незнакомый отчёт", `{"response":{"isCompleted":true,"isFailed":false,"result":{"success":true,"rawReport":{"stash_checks":"нет"}}}}`, "разбор ответа"},
		{"задача упала", `{"response":{"isCompleted":false,"isFailed":true,"result":null}}`, "не смогла"},
	} {
		c := geoClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) })
		if _, done, err := c.GeoCheckResult(ctx, "1"); !done || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: done=%v err=%v", tc.name, done, err)
		}
	}
	// Сбой прокси и оборванный ответ опрос не прекращают.
	for name, h := range map[string]http.HandlerFunc{
		"502":                  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"оборван на полуслове": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"response":{"isComp`)) },
	} {
		if _, done, err := geoClient(t, h).GeoCheckResult(ctx, "1"); done || err == nil {
			t.Errorf("%s: done=%v err=%v", name, done, err)
		}
	}
}
