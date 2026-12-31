package app

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// История проверок: что было с адресом ноды и как менялись ответы источников.
// По ней администратор видит репутацию, а бот — о чём написать людям.

// geoPointsShown — сколько последних проверок ноды показывать администратору.
const geoPointsShown = 60

// geoKnown — известные ответы отчёта: строка (GeoItemKey) → доступ и страна.
func geoKnown(r model.GeoReport) map[string]model.GeoAnswer {
	out := map[string]model.GeoAnswer{}
	for _, block := range []string{model.GeoBlockCountry, model.GeoBlockAI, model.GeoBlockAccess, model.GeoBlockServices, model.GeoBlockGeoIP} {
		for _, it := range r.Blocks[block] {
			known := model.GeoAnswer{State: it.State, Country: it.Country}
			if known.State == model.GeoStateUnknown {
				known.State = ""
			}
			if known != (model.GeoAnswer{}) {
				out[model.GeoItemKey(block, it.ID)] = known
			}
		}
	}
	return out
}

// geoRemember переносит в новый отчёт последние известные ответы и возвращает
// то, что изменилось с прошлого раза.
func geoRemember(prev model.GeoReport, report *model.GeoReport) []model.GeoChange {
	report.Known = maps.Clone(prev.Known)
	if report.Known == nil {
		report.Known = geoKnown(prev)
	}
	var changes []model.GeoChange
	now := geoKnown(*report)
	for _, key := range slices.Sorted(maps.Keys(now)) {
		was, is := report.Known[key], now[key]
		if c, ok := geoDiff(model.GeoChange{Item: key, Was: was, Now: is}); ok {
			changes = append(changes, c)
		}
		report.Known[key] = model.GeoAnswer{State: cmp.Or(is.State, was.State), Country: cmp.Or(is.Country, was.Country)}
	}
	return changes
}

// geoPatch — отчёт, в котором изменившимся строкам возвращён ответ pick: прежний
// или последний известный, если сейчас строку проверить не удалось.
func geoPatch(r model.GeoReport, changed map[string]model.GeoChange, pick func(model.GeoChange) model.GeoAnswer) model.GeoReport {
	blocks := map[string][]model.GeoItem{}
	for block, items := range r.Blocks {
		blocks[block] = slices.Clone(items)
		for i := range items {
			it := &blocks[block][i]
			own := pick(changed[model.GeoItemKey(block, it.ID)])
			it.State, it.Country = cmp.Or(own.State, it.State), cmp.Or(own.Country, it.Country)
		}
	}
	r.Blocks = blocks
	return r
}

// geoDiff оставляет в изменении только изменившееся; ok=false — ничего.
// Неизвестное до или после — не изменение.
func geoDiff(c model.GeoChange) (out model.GeoChange, ok bool) {
	if c.Was.State == "" || c.Now.State == "" || c.Was.State == c.Now.State {
		c.Was.State, c.Now.State = "", ""
	}
	if c.Was.Country == "" || c.Now.Country == "" || c.Was.Country == c.Now.Country {
		c.Was.Country, c.Now.Country = "", ""
	}
	return c, c.Was != c.Now
}

// geoPoints — точки истории для записи вместе с отчётом report. Прошлый отчёт
// тоже становится точкой, если её ещё нет: иначе новую не с чем сравнить.
func geoPoints(prev, report model.GeoReport, changes []model.GeoChange) []model.GeoPoint {
	point := geoPoint(report)
	point.Changes = changes
	if prev.CheckedAt == "" {
		return []model.GeoPoint{point}
	}
	return []model.GeoPoint{geoPoint(prev), point}
}

// geoPoint — точка истории по отчёту, без изменений.
func geoPoint(r model.GeoReport) model.GeoPoint {
	p := model.GeoPoint{NodeUUID: r.NodeUUID, CheckedAt: r.CheckedAt, IP: r.IP}
	for _, it := range r.Blocks[model.GeoBlockReputation] {
		switch it.ID {
		case "type":
			p.Type = it.Value
		case "risk":
			p.Risk = &it.Percent
		case "flags":
			if it.Value != "" {
				p.Flags = strings.Split(it.Value, ",")
			}
		}
	}
	return p
}

// geoChanges — изменения за несколько проверок: нода → строка отчёта → что было
// и что стало.
type geoChanges map[string]map[string]model.GeoChange

// touch — у источника что-то изменилось хотя бы на одной ноде.
func (c geoChanges) touch(source string) bool {
	for _, items := range c {
		for key := range items {
			if block, item, _ := strings.Cut(key, ":"); geoSourceID(block, item) == source {
				return true
			}
		}
	}
	return false
}

// geoFold складывает изменения источников, за которыми следит человек: seen —
// источник → до какой проверки о нём уже сообщили; points — от старых к новым.
// Вернувшееся к прежнему изменением не считается.
func geoFold(points []model.GeoPoint, seen map[string]string) geoChanges {
	out := geoChanges{}
	for _, p := range points {
		for _, c := range p.Changes {
			block, item, _ := strings.Cut(c.Item, ":")
			if at, ok := seen[geoSourceID(block, item)]; !ok || p.CheckedAt <= at {
				continue
			}
			if out[p.NodeUUID] == nil {
				out[p.NodeUUID] = map[string]model.GeoChange{}
			}
			if sum, ok := out[p.NodeUUID][c.Item]; ok {
				c.Was = model.GeoAnswer{State: cmp.Or(sum.Was.State, c.Was.State), Country: cmp.Or(sum.Was.Country, c.Was.Country)}
				c.Now = model.GeoAnswer{State: cmp.Or(c.Now.State, sum.Now.State), Country: cmp.Or(c.Now.Country, sum.Now.Country)}
			}
			out[p.NodeUUID][c.Item] = c
		}
	}
	for node, items := range out {
		for key, c := range items {
			if c, ok := geoDiff(c); ok {
				items[key] = c
			} else {
				delete(items, key)
			}
		}
		if len(items) == 0 {
			delete(out, node)
		}
	}
	return out
}

func geoCountryLabel(lang, code string) string {
	c := geoCountry(lang, code)
	if c == nil {
		return code
	}
	return c.Flag + " " + c.Name
}

// geoAnswerWords — ответ источника словами.
func geoAnswerWords(lang string, a model.GeoAnswer) string {
	var words []string
	if text, _ := geoStateWord(lang, a.State); text != "" {
		words = append(words, text)
	}
	if a.Country != "" {
		words = append(words, geoCountryLabel(lang, a.Country))
	}
	return strings.Join(words, ", ")
}

// geoRiskLevel — ступень риска для веб-админки; "" — риск неизвестен.
func geoRiskLevel(risk *int) string {
	if risk == nil {
		return ""
	}
	return []string{model.GeoRiskLow, model.GeoRiskMedium, model.GeoRiskHigh}[geoRiskStep(*risk)]
}

// AdminWebGeoReputation — репутация адресов включённых нод и её история.
func (a *App) AdminWebGeoReputation(ctx context.Context) (model.AdminGeoReputation, error) {
	out := model.AdminGeoReputation{Nodes: []model.AdminGeoReputationNode{}}
	st, ok := a.geoStore()
	if !ok {
		return out, errStorageUnavailable
	}
	topo, err := a.geoTopology(ctx, false)
	if topo == nil {
		return out, err
	}
	// Лишняя точка — чтобы и у самой старой из показанных было с чем сравнить.
	history, err := st.ListGeoPoints(ctx, geoPointsShown+1)
	if err != nil {
		return out, err
	}
	lang, reports := i18n.ContextLanguage(ctx, a.botLang()), a.geoReports(ctx)
	names := map[string]string{}
	for _, block := range geoCatalog(lang, reports) {
		for _, it := range block.Items {
			names[model.GeoItemKey(block.ID, it.ID)] = it.Name
		}
	}
	for _, n := range topo.nodes {
		points := history[n.UUID]
		if r := reports[n.UUID]; len(points) == 0 && r.CheckedAt != "" {
			points = []model.GeoPoint{geoPoint(r)}
		}
		if n.Disabled || len(points) == 0 {
			continue
		}
		list := geoReputation(lang, names, points)
		out.Nodes = append(out.Nodes, model.AdminGeoReputationNode{UUID: n.UUID, Name: n.Name, Points: list[:min(len(list), geoPointsShown)]})
	}
	return out, nil
}

// geoReputation — точки истории словами; points и ответ — от новых к старым,
// names — названия строк отчёта.
func geoReputation(lang string, names map[string]string, points []model.GeoPoint) []model.AdminGeoPoint {
	without := func(flags, other []string) []string {
		return geoFlagWords(lang, slices.DeleteFunc(slices.Clone(flags), func(f string) bool { return slices.Contains(other, f) }))
	}
	out := make([]model.AdminGeoPoint, len(points))
	// last — последнее известное к этой проверке.
	var last model.GeoPoint
	for i, p := range slices.Backward(points) {
		dto := model.AdminGeoPoint{CheckedAt: p.CheckedAt, IP: p.IP, Type: geoValue(lang, p.Type), Level: geoRiskLevel(p.Risk), Flags: geoFlagWords(lang, p.Flags), Changes: []model.AdminGeoChange{}}
		if p.Risk != nil {
			dto.Risk = *p.Risk
		}
		for _, c := range p.Changes {
			dto.Changes = append(dto.Changes, model.AdminGeoChange{Source: cmp.Or(names[c.Item], c.Item), Was: geoAnswerWords(lang, c.Was), Now: geoAnswerWords(lang, c.Now)})
		}
		// Чего не знали прежде или не узнали сейчас, то не изменилось.
		was := model.AdminGeoPointWas{IP: dto.IP, Type: dto.Type, Risk: dto.Risk, Level: dto.Level, Added: []string{}, Removed: []string{}}
		if p.IP != "" && last.IP != "" {
			was.IP = last.IP
		}
		if p.Type != "" && last.Type != "" {
			was.Type = geoValue(lang, last.Type)
		}
		if p.Risk != nil && last.Risk != nil {
			was.Risk, was.Level = *last.Risk, geoRiskLevel(last.Risk)
			was.Added, was.Removed = without(p.Flags, last.Flags), without(last.Flags, p.Flags)
		}
		if was.IP != dto.IP || was.Type != dto.Type || was.Risk != dto.Risk || len(was.Added)+len(was.Removed) > 0 {
			dto.Was = &was
		}
		out[i] = dto
		last.IP, last.Type = cmp.Or(p.IP, last.IP), cmp.Or(p.Type, last.Type)
		if p.Risk != nil {
			last.Risk, last.Flags = p.Risk, p.Flags
		}
	}
	return out
}
