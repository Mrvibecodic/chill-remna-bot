package app

import (
	"context"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// infraCacheTTL bounds how long panel infrastructure (squads + hosts) is cached.
// Infrastructure changes rarely, so a long TTL avoids hitting the panel on every
// buy screen.
const infraCacheTTL = 12 * time.Hour

type infraCacheEntry struct {
	squads    []remnawave.SquadFull
	hosts     []remnawave.Host
	fetchedAt time.Time
}

// infra returns the panel's internal squads and hosts, cached for infraCacheTTL.
// On a panel error it serves the last good cache (if any) so the buy screen
// degrades gracefully rather than dropping the countries line.
func (a *App) infra(ctx context.Context) ([]remnawave.SquadFull, []remnawave.Host) {
	a.infraMu.Lock()
	ce := a.infraCache
	a.infraMu.Unlock()
	if ce != nil && time.Since(ce.fetchedAt) < infraCacheTTL {
		return ce.squads, ce.hosts
	}
	panel := a.panelClient()
	if panel == nil {
		if ce != nil {
			return ce.squads, ce.hosts
		}
		return nil, nil
	}
	squads, err1 := panel.ListSquadsFull(ctx)
	hosts, err2 := panel.ListHosts(ctx)
	if err1 != nil || err2 != nil {
		if ce != nil {
			return ce.squads, ce.hosts
		}
		return nil, nil
	}
	ne := &infraCacheEntry{squads: squads, hosts: hosts, fetchedAt: time.Now()}
	a.infraMu.Lock()
	a.infraCache = ne
	a.infraMu.Unlock()
	return squads, hosts
}

// planSquadUUIDs resolves the internal-squad UUIDs a plan provisions: the
// per-plan override (Pricing.SquadsInt[months]) else the global plan squads.
func (a *App) planSquadUUIDs(months int) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return nil
	}
	if sq := a.botCfg.Pricing.SquadsInt[months]; len(sq) > 0 {
		return append([]string(nil), sq...)
	}
	// Тот же порядок, что при выдаче подписки: без общего набора — одиночный
	// сквад P2P старых установок.
	if len(a.botCfg.Plan.ActiveInternalSquads) == 0 && a.botCfg.P2P.SquadUUID != "" {
		return []string{a.botCfg.P2P.SquadUUID}
	}
	return append([]string(nil), a.botCfg.Plan.ActiveInternalSquads...)
}

// country is one distinct destination available to a plan: the flag emoji, its
// ISO-3166-1 alpha-2 code (lowercase, for image rendering on platforms that do
// not draw flag emoji, e.g. Windows webviews), and the name from the host remark.
type country struct {
	Flag string
	Code string
	Name string
}

// label — название страны на языке бота: из словаря по флагу, а для флага,
// которого там нет, — из названия хоста.
func (c country) label(lang string) string {
	if n, ok := countryNames[c.Code]; ok {
		if lang == "en" {
			return n[1]
		}
		return n[0]
	}
	return c.Name
}

// planGeo — что достанется подписке тарифа: страны, конфиги и хосты.
type planGeo struct {
	countries []country
	inbounds  int
	// hosts — включённые и не скрытые хосты панели, которые получит подписка
	// (и с флагом страны в названии, и без).
	hosts int
}

// saleCountriesLine — строки стран и серверов для экрана способов оплаты.
func (a *App) saleCountriesLine(ctx context.Context, lang string, s *sale) string {
	if s == nil {
		return ""
	}
	if s.Plan == nil {
		return a.countriesLine(ctx, lang, s.Months)
	}
	g := a.squadGeo(ctx, s.Plan.IntSquadsFor(s.D))
	return geoText(lang, g.countries, g.hosts)
}

// squadGeo — страны, конфиги и хосты для явно заданного набора сквадов.
func (a *App) squadGeo(ctx context.Context, squadIDs []string) (g planGeo) {
	if len(squadIDs) == 0 {
		return g
	}
	squads, hosts := a.infra(ctx)
	for _, s := range squads {
		if slices.Contains(squadIDs, s.UUID) {
			g.inbounds += s.InboundsCount
		}
	}
	seen := map[string]bool{}
	for _, h := range servedHosts(squads, hosts, squadIDs) {
		g.hosts++
		flag, name := splitFlag(h.Remark)
		if flag == "" || seen[flag] {
			continue
		}
		seen[flag] = true
		g.countries = append(g.countries, country{Flag: flag, Code: flagToISO(flag), Name: name})
	}
	return g
}

// servedHosts — включённые и не скрытые хосты, которые получит подписка с
// этими сквадами.
//
// Инбаунды считаются ПО КАЖДОМУ скваду отдельно: панель отдаёт хост подписке,
// только если один и тот же сквад и содержит инбаунд хоста, и имеет к этому
// хосту доступ. Общий набор инбаундов всех сквадов тарифа давал бы страну,
// которой у человека на деле нет: инбаунд от одного сквада, разрешение — от
// другого.
func servedHosts(squads []remnawave.SquadFull, hosts []remnawave.Host, squadIDs []string) []remnawave.Host {
	var out []remnawave.Host
	for _, h := range hosts {
		if h.Disabled || h.Hidden {
			continue
		}
		for _, s := range squads {
			if slices.Contains(squadIDs, s.UUID) && slices.Contains(s.InboundUUIDs, h.InboundUUID) && h.ServesAny(map[string]bool{s.UUID: true}) {
				out = append(out, h)
				break
			}
		}
	}
	return out
}

// flagToISO converts a flag emoji (two regional-indicator runes) to its
// ISO-3166-1 alpha-2 code in lowercase (🇩🇪 -> "de"), or "" if not a flag.
func flagToISO(flag string) string {
	rs := []rune(flag)
	if len(rs) != 2 || !isRegionalIndicator(rs[0]) || !isRegionalIndicator(rs[1]) {
		return ""
	}
	return string([]byte{byte('a' + (rs[0] - 0x1F1E6)), byte('a' + (rs[1] - 0x1F1E6))}) //#nosec G115 -- regional-indicator runes are guarded, offset maps to a..z
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// splitFlag extracts the first country flag (a pair of regional-indicator runes)
// from a host remark and returns the flag plus the cleaned country name (trailing
// "#1", "-2", "(3)" host numbering removed). Returns "", "" if no flag present.
func splitFlag(remark string) (flag, name string) {
	rs := []rune(strings.TrimSpace(remark))
	for i := 0; i+1 < len(rs); i++ {
		if isRegionalIndicator(rs[i]) && isRegionalIndicator(rs[i+1]) {
			flag = string(rs[i : i+2])
			rest := strings.TrimSpace(string(rs[:i]) + " " + string(rs[i+2:]))
			return flag, cleanCountryName(rest)
		}
	}
	return "", ""
}

var trailingNum = regexp.MustCompile(`[\s\-#]*\(?\d+\)?$`)

// cleanCountryName trims separators and trailing host numbering ("#1", "-2",
// "(3)") from a remark fragment, leaving just the country label.
func cleanCountryName(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "-–—|·•:#@ ")
	s = trailingNum.ReplaceAllString(strings.TrimSpace(s), "")
	return strings.Join(strings.Fields(s), " ")
}

// countriesLine renders the localized "countries available" block for the chat
// buy screen, or "" when the plan has no detectable countries.
func (a *App) countriesLine(ctx context.Context, lang string, months int) string {
	g := a.squadGeo(ctx, a.planSquadUUIDs(months))
	return geoText(lang, g.countries, g.hosts)
}

// geoText — строка стран и под ней число серверов (хостов панели) для одного
// срока. Строку серверов админ может убрать в «Текстах бота». "" — показывать
// нечего.
func geoText(lang string, cs []country, hosts int) string {
	servers := ""
	if hosts > 0 {
		servers = strconv.Itoa(hosts)
	}
	return geoLines(lang, cs, servers, "")
}

// geoLines — то же с готовым значением строки серверов и строкой о сервисах
// ("" — строки нет).
func geoLines(lang string, cs []country, servers, works string) string {
	var lines []string
	if line := countriesText(lang, cs); line != "" {
		lines = append(lines, line)
	}
	if servers != "" {
		if line := i18n.T(lang, "buy.servers", servers); line != "" {
			lines = append(lines, line)
		}
	}
	if works != "" {
		lines = append(lines, works)
	}
	return strings.Join(lines, "\n")
}

// planGeoText — страны и серверы для карточки тарифа. Сквады бывают заданы
// для отдельного срока, поэтому считается каждый продаваемый срок: одинаковые
// значения — одной строкой, разное число серверов — списком по срокам. Если
// различаются страны, на карточке их нет: точный список покажет экран оплаты
// выбранного срока.
func (a *App) planGeoText(ctx context.Context, lang string, p *model.Plan) string {
	type term struct {
		months int
		squads []string
		g      planGeo
	}
	var terms []term
	for i := range p.Durations {
		d := &p.Durations[i]
		if d.Months <= 0 || d.Base == "" {
			continue
		}
		squads := p.IntSquadsFor(d)
		terms = append(terms, term{d.Months, squads, a.squadGeo(ctx, squads)})
	}
	if len(terms) == 0 {
		return ""
	}
	squads := make([][]string, 0, len(terms))
	first := terms[0].g
	sameCountries, sameHosts, anyHosts := true, true, false
	for _, t := range terms {
		squads = append(squads, t.squads)
		if !sameFlags(t.g.countries, first.countries) {
			sameCountries = false
		}
		if t.g.hosts != first.hosts {
			sameHosts = false
		}
		if t.g.hosts > 0 {
			anyHosts = true
		}
	}
	var cs []country
	if sameCountries {
		cs = first.countries
	}
	servers := ""
	switch {
	case !anyHosts:
	case sameHosts:
		servers = strconv.Itoa(first.hosts)
	default:
		parts := make([]string, 0, len(terms))
		for _, t := range terms {
			parts = append(parts, i18n.T(lang, "buy.per_months", t.months, strconv.Itoa(t.g.hosts)))
		}
		servers = strings.Join(parts, " · ")
	}
	return geoLines(lang, cs, servers, a.geoPlanLine(ctx, lang, squads...))
}

func sameFlags(a, b []country) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Flag != b[i].Flag {
			return false
		}
	}
	return true
}

// countriesText — общий рендер списка стран ("" — стран нет).
func countriesText(lang string, cs []country) string {
	if len(cs) == 0 {
		return ""
	}
	return i18n.T(lang, "buy.countries", len(cs), countryListHTML(lang, cs))
}

// countryListHTML — страны через запятую: флаг и название (без названия —
// один флаг). Название может прийти из имени хоста панели, поэтому экранируется.
func countryListHTML(lang string, cs []country) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		if name := c.label(lang); name != "" {
			parts = append(parts, c.Flag+" "+name)
		} else {
			parts = append(parts, c.Flag)
		}
	}
	return html.EscapeString(strings.Join(parts, ", "))
}
