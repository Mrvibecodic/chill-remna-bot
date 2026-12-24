package model

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// GeoCheckConfig — раздел «Геочек»: панель проверяет ноды, а человек видит,
// какую страну определяют сервисы на его серверах и работают ли они. ⚠ Поле
// живёт в конфиге-блобе: старый образ при сохранении конфига его выбрасывает,
// и раздел выключается.
type GeoCheckConfig struct {
	Enabled bool `json:"enabled"`
	// Days — раз в сколько дней перепроверять ноды.
	Days int `json:"days"`
	// Blocks — включённые блоки экрана пользователя (GeoBlock*).
	Blocks []string `json:"blocks"`
	// Hidden — выключенные строки блоков, «блок:строка».
	Hidden []string `json:"hidden,omitempty"`
	// Exits — чей результат показывать: нода («uuid») или её инбаунд
	// («uuid/инбаунд») → нода, с которой на деле выходит трафик (мост,
	// каскад), GeoExitHide — не показывать, GeoExitSelf — результат самой
	// ноды (у инбаунда, когда у ноды задано другое). Нет записи — у ноды её
	// собственный результат, у инбаунда — как у ноды.
	Exits map[string]string `json:"exits,omitempty"`
	Init  bool              `json:"init"`
}

const (
	GeoDefaultDays = 7
	GeoMaxDays     = 90

	GeoExitHide = "hide"
	GeoExitSelf = "self"
)

// Блоки экрана, в порядке показа.
const (
	GeoBlockCountry    = "country"
	GeoBlockAI         = "ai"
	GeoBlockAccess     = "access"
	GeoBlockServices   = "services"
	GeoBlockGeoIP      = "geoip"
	GeoBlockReputation = "reputation"
	GeoBlockPath       = "path"
)

// GeoBlocks — все блоки в порядке показа.
var GeoBlocks = []string{GeoBlockCountry, GeoBlockAI, GeoBlockAccess, GeoBlockServices, GeoBlockGeoIP, GeoBlockReputation, GeoBlockPath}

// Состояния строки отчёта. У строки со страной состояния нет.
const (
	GeoStateYes     = "yes"
	GeoStatePartial = "partial"
	GeoStateNo      = "no"
	GeoStateUnknown = "unknown"
)

// GeoItem — одна строка отчёта ноды.
type GeoItem struct {
	ID   string `json:"id"`
	Name string `json:"n"`
	// Country — код страны (две латинские буквы, строчные).
	Country string `json:"c,omitempty"`
	State   string `json:"s,omitempty"`
	// Percent — доля проверок, согласных со страной; риск IP (0–100).
	Percent int `json:"p,omitempty"`
	// MS — задержка до сервиса.
	MS int `json:"ms,omitempty"`
	// Value — тип адреса или признаки репутации через запятую.
	Value string `json:"v,omitempty"`
}

// GeoReport — последний отчёт ноды.
type GeoReport struct {
	NodeUUID string `json:"-"`
	// CheckedAt — когда отчёт получен; пусто — ни одной удачной проверки.
	CheckedAt string `json:"-"`
	// TriedAt и Error — последняя попытка и её сбой (пусто — удалась).
	TriedAt string `json:"-"`
	Error   string `json:"-"`

	// Blocks — строки для пользователя, IP-адресов в них нет.
	Blocks map[string][]GeoItem `json:"blocks,omitempty"`
	// Detail — полный отчёт утилиты geocheck для администратора; заполнен
	// только при записи, читается отдельно.
	Detail json.RawMessage `json:"-"`
}

// ErrGeoNoReport — у ноды ещё нет отчёта.
var ErrGeoNoReport = errors.New("no geocheck report")

// GeoItemKey — ключ строки блока в Hidden.
func GeoItemKey(block, item string) string { return block + ":" + item }

func (c *BotConfig) NormalizeGeoCheck() {
	g := &c.GeoCheck
	if g.Init {
		return
	}
	g.Days = GeoDefaultDays
	g.Blocks = []string{GeoBlockCountry, GeoBlockAI, GeoBlockAccess, GeoBlockServices}
	g.Hidden = slices.Clone(geoHiddenDefault)
	g.Init = true
}

// geoHiddenDefault — строки, выключенные с самого начала: мало кому из
// покупателей VPN они что-то говорят.
var geoHiddenDefault = []string{
	"ai:api_openai", "ai:api_anthropic", "ai:api_gemini", "ai:api_qwen_intl", "ai:api_qwen_cn", "ai:api_moonshot", "ai:api_zhipu",
	"services:ookla", "services:jetbrains",
}

// Valid — настройки в допустимых пределах.
func (g GeoCheckConfig) Valid() bool {
	if g.Days < 1 || g.Days > GeoMaxDays || len(g.Hidden) > 500 || len(g.Exits) > 5000 {
		return false
	}
	for _, b := range g.Blocks {
		if !slices.Contains(GeoBlocks, b) {
			return false
		}
	}
	for _, k := range g.Hidden {
		block, item, ok := strings.Cut(k, ":")
		if !ok || item == "" || len(item) > 64 || !slices.Contains(GeoBlocks, block) {
			return false
		}
	}
	for k, v := range g.Exits {
		if k == "" || v == "" || len(k) > 80 || len(v) > 64 {
			return false
		}
	}
	return true
}

// BlockOn — блок включён.
func (g GeoCheckConfig) BlockOn(block string) bool { return slices.Contains(g.Blocks, block) }

// ItemOn — строка блока не выключена.
func (g GeoCheckConfig) ItemOn(block, item string) bool {
	return !slices.Contains(g.Hidden, GeoItemKey(block, item))
}

// ExitOf — нода, чей результат показывать для инбаунда ноды; "" — не
// показывать.
func (g GeoCheckConfig) ExitOf(node, inbound string) string {
	exit := ""
	if inbound != "" {
		exit = g.Exits[node+"/"+inbound]
	}
	if exit == "" {
		exit = g.Exits[node]
	}
	switch exit {
	case "", GeoExitSelf:
		return node
	case GeoExitHide:
		return ""
	}
	return exit
}

// AdminWebGeoCheck — раздел «Геочек» веб-админки.
type AdminWebGeoCheck struct {
	GeoCheckConfig
	Catalog []AdminGeoBlock `json:"catalog"`
	Nodes   []AdminGeoNode  `json:"nodes"`
	// NodesError — панель не отдала список нод.
	NodesError string `json:"nodes_error,omitempty"`
	// Unlinked — хосты, которые не показываются: их ноду не определить.
	Unlinked []string `json:"unlinked"`
	// Running — идёт проверка: Done нод из Total.
	Running bool `json:"running"`
	Done    int  `json:"done"`
	Total   int  `json:"total"`
}

// AdminGeoBlock — блок и строки, которые в нём бывают.
type AdminGeoBlock struct {
	ID    string         `json:"id"`
	Title string         `json:"title"`
	Items []AdminGeoItem `json:"items"`
}

type AdminGeoItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AdminGeoNode — нода панели и её последняя проверка.
type AdminGeoNode struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Flag      string `json:"flag,omitempty"`
	Disabled  bool   `json:"disabled,omitempty"`
	Connected bool   `json:"connected"`
	// Needed — результат ноды нужен: она сама или её инбаунд показываются.
	Needed    bool              `json:"needed"`
	Inbounds  []AdminGeoInbound `json:"inbounds"`
	CheckedAt string            `json:"checked_at,omitempty"`
	Error     string            `json:"error,omitempty"`
}

// AdminGeoReport — окно отчёта ноды.
type AdminGeoReport struct {
	CheckedAt string `json:"checked_at"`
	// Hosts и User — как отчёт видит пользователь: серверы с этим выходом и
	// строки с учётом сохранённых настроек.
	Hosts []string      `json:"hosts"`
	User  []AdminGeoRow `json:"user"`
	// Detail — полный отчёт утилиты geocheck.
	Detail json.RawMessage `json:"detail,omitempty"`
}

type AdminGeoInbound struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AdminGeoRow — блок отчёта ноды готовыми строками, как их видит пользователь.
type AdminGeoRow struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}
