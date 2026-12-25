package model

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// GeoCheckConfig — раздел «Геочек»: панель проверяет ноды, а человек видит,
// какую страну определяют сервисы на его серверах и работают ли они. ⚠ Поле
// живёт в конфиге-блобе: старый образ при сохранении конфига его выбрасывает,
// и раздел выключается.
type GeoCheckConfig struct {
	Enabled bool `json:"enabled"`
	// Days — раз в сколько дней перепроверять ноды.
	Days int `json:"days"`
	// Blocks — включённые блоки экрана пользователя (GeoBlock*) в порядке
	// показа.
	Blocks []string `json:"blocks"`
	// Hidden — выключенные строки блоков, «блок:строка».
	Hidden []string `json:"hidden,omitempty"`
	// Exits — чей результат показывать: нода («uuid») или её инбаунд
	// («uuid/инбаунд») → нода, с которой на деле выходит трафик (мост,
	// каскад), GeoExitHide — не показывать, GeoExitSelf — результат самой
	// ноды (у инбаунда, когда у ноды задано другое). Нет записи — у ноды её
	// собственный результат, у инбаунда — как у ноды.
	Exits map[string]string `json:"exits,omitempty"`
	View  GeoView           `json:"view"`
	Init  bool              `json:"init"`
}

// GeoView — внешний вид раздела для пользователя. Слова экрана лежат отдельно,
// в «Текстах бота».
type GeoView struct {
	// Modes — включённые виды (GeoMode*) в порядке показа, первый открывается
	// при входе.
	Modes []string `json:"modes"`
	// Group — как разложены серверы сервиса: GeoGroup*.
	Group string `json:"group"`
	// HideNo и HideUnknown — не показывать серверы, где сервис недоступен или
	// не проверен.
	HideNo      bool `json:"hide_no,omitempty"`
	HideUnknown bool `json:"hide_unknown,omitempty"`
	// Columns — сколько сервисов в ряду у бота.
	Columns int `json:"columns"`
	// ButtonIcon и ButtonStyle — премиум-эмодзи и цвет кнопки раздела в боте
	// (MenuStyle*).
	ButtonIcon  string `json:"button_icon,omitempty"`
	ButtonStyle string `json:"button_style,omitempty"`
	// Services — порядок сервисов, свои названия и скрытые. Сервис, которого в
	// списке нет, встаёт в конец.
	Services []GeoServiceView `json:"services,omitempty"`
	// Names — свои названия строк отчёта, ключ — «блок:строка».
	Names map[string]string `json:"names,omitempty"`
	// Sets — подборки сервисов по задачам; nil — ещё не заданы, пусто — админ
	// убрал все.
	Sets []GeoSet `json:"sets"`
	// HideAdvice, HideTable, HidePlans и HideWatch выключают совет, какой сервер
	// включить, таблицу на широком экране, строку «Работают» у тарифов и
	// уведомления «Мои сервисы».
	HideAdvice bool `json:"hide_advice,omitempty"`
	HideTable  bool `json:"hide_table,omitempty"`
	HidePlans  bool `json:"hide_plans,omitempty"`
	HideWatch  bool `json:"hide_watch,omitempty"`
}

// GeoSet — подборка: сервисы одной задачи. Без своего названия — стандартное,
// оно есть только у GeoDefaultSets. Эмодзи в начале названия — метка сервера.
type GeoSet struct {
	ID       string   `json:"id"`
	Name     string   `json:"name,omitempty"`
	Services []string `json:"services"`
}

// GeoDefaultSets — подборки, с которых начинает новый раздел.
func GeoDefaultSets() []GeoSet {
	return []GeoSet{
		{ID: GeoSetAI, Services: []string{"chatgpt", "claude", "gemini"}},
		{ID: GeoSetVideo, Services: []string{"netflix", "youtube_premium"}},
		{ID: GeoSetMusic, Services: []string{"spotify", "youtube_music"}},
	}
}

type GeoServiceView struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
}

const (
	// GeoModeServices — сервис → страны и серверы.
	GeoModeServices = "services"
	// GeoModeServers — сервер → сервисы и страны.
	GeoModeServers = "servers"

	GeoGroupCountry = "country"
	GeoGroupState   = "state"

	GeoMaxColumns = 3
	GeoNameMax    = 40

	GeoSetAI    = "ai"
	GeoSetVideo = "video"
	GeoSetMusic = "music"

	GeoMaxSets        = 8
	GeoMaxSetServices = 40
)

// GeoModes — все виды раздела.
var GeoModes = []string{GeoModeServices, GeoModeServers}

// geoServiceBlocks — блоки, из которых складывается вид «по сервисам».
var geoServiceBlocks = []string{GeoBlockAI, GeoBlockAccess, GeoBlockServices}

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
	// Last — последнее известное состояние сервисов: проверка, которая сейчас не
	// удалась, его не стирает. По нему видно, что изменилось.
	Last map[string]string `json:"last,omitempty"`
	// Detail — полный отчёт утилиты geocheck для администратора; заполнен
	// только при записи, читается отдельно.
	Detail json.RawMessage `json:"-"`
}

// ErrGeoNoReport — у ноды ещё нет отчёта.
var ErrGeoNoReport = errors.New("no geocheck report")

// ErrGeoIconRejected — Telegram не принял премиум-эмодзи кнопки раздела.
var ErrGeoIconRejected = errors.New("geocheck button icon rejected")

// GeoItemKey — ключ строки блока в Hidden.
func GeoItemKey(block, item string) string { return block + ":" + item }

func (c *BotConfig) NormalizeGeoCheck() {
	g := &c.GeoCheck
	if len(g.View.Modes) == 0 {
		g.View = GeoView{Modes: slices.Clone(GeoModes), Group: GeoGroupCountry, Columns: 2}
		// Прежде порядок в настройках ничего не значил, показ шёл по GeoBlocks.
		slices.SortStableFunc(g.Blocks, func(x, y string) int { return slices.Index(GeoBlocks, x) - slices.Index(GeoBlocks, y) })
	}
	if g.View.Sets == nil {
		g.View.Sets = GeoDefaultSets()
	}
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
	if !uniqueOf(g.Blocks, GeoBlocks) || !g.View.valid() {
		return false
	}
	for _, k := range g.Hidden {
		if !geoItemKeyValid(k) {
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

func (v GeoView) valid() bool {
	if len(v.Modes) == 0 || !uniqueOf(v.Modes, GeoModes) || (v.Group != GeoGroupCountry && v.Group != GeoGroupState) ||
		v.Columns < 1 || v.Columns > GeoMaxColumns || len(v.Services) > 500 || len(v.Names) > 500 {
		return false
	}
	if len(v.ButtonIcon) > 32 || strings.Trim(v.ButtonIcon, "0123456789") != "" {
		return false
	}
	switch v.ButtonStyle {
	case MenuStyleDefault, MenuStylePrimary, MenuStyleSuccess, MenuStyleDanger:
	default:
		return false
	}
	if !geoSetsValid(v.Sets) {
		return false
	}
	seen := map[string]bool{}
	for _, s := range v.Services {
		if s.ID == "" || len(s.ID) > 64 || seen[s.ID] || (s.Name != "" && !GeoNameValid(s.Name)) {
			return false
		}
		seen[s.ID] = true
	}
	for k, name := range v.Names {
		if !geoItemKeyValid(k) || !GeoNameValid(name) {
			return false
		}
	}
	return true
}

func geoSetsValid(sets []GeoSet) bool {
	if sets == nil || len(sets) > GeoMaxSets {
		return false
	}
	seen := map[string]bool{}
	for _, s := range sets {
		if s.ID == "" || len(s.ID) > 16 || strings.Trim(s.ID, "abcdefghijklmnopqrstuvwxyz0123456789") != "" || seen[s.ID] || len(s.Services) > GeoMaxSetServices {
			return false
		}
		seen[s.ID] = true
		standard := slices.ContainsFunc(GeoDefaultSets(), func(d GeoSet) bool { return d.ID == s.ID })
		if !GeoNameValid(s.Name) && (s.Name != "" || !standard) {
			return false
		}
		for i, id := range s.Services {
			if id == "" || len(id) > 64 || slices.Contains(s.Services[:i], id) {
				return false
			}
		}
	}
	return true
}

// GeoNameValid — своё название: непустая строка в пределах GeoNameMax.
func GeoNameValid(name string) bool {
	return name != "" && name == strings.Join(strings.Fields(name), " ") && utf8.RuneCountInString(name) <= GeoNameMax
}

func geoItemKeyValid(key string) bool {
	block, item, ok := strings.Cut(key, ":")
	return ok && item != "" && len(item) <= 64 && slices.Contains(GeoBlocks, block)
}

// uniqueOf — в list только значения из known и без повторов.
func uniqueOf(list, known []string) bool {
	for i, v := range list {
		if !slices.Contains(known, v) || slices.Contains(list[:i], v) {
			return false
		}
	}
	return true
}

// ShownModes — виды, которым есть что показать при включённых блоках.
func (g GeoCheckConfig) ShownModes() []string {
	var out []string
	for _, m := range g.View.Modes {
		if m == GeoModeServices && !slices.ContainsFunc(geoServiceBlocks, g.BlockOn) {
			continue
		}
		if len(g.Blocks) > 0 {
			out = append(out, m)
		}
	}
	return out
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
	// Services — сервисы вида «по сервисам» в порядке показа, со стандартными
	// названиями.
	Services []AdminGeoItem `json:"services"`
	// Checkable — сервисы, чей доступ проверяется: из них складываются подборки.
	// SetNames — стандартные названия подборок.
	Checkable []string          `json:"checkable"`
	SetNames  map[string]string `json:"set_names"`
	Nodes     []AdminGeoNode    `json:"nodes"`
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
