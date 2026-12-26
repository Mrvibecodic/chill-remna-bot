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
	// Modes — включённые виды в порядке показа: GeoMode* и коды экранов из
	// Screens. Первый открывается при входе.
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
	// Screens — экраны конструктора; nil — ещё не заданы, пусто — админ убрал
	// все.
	Screens []GeoScreen `json:"screens"`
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

// GeoScreen — экран конструктора «сервер — источник — страна»: что искать, что
// из этого человек выбирает сам и как разложен ответ. Источник — сервис («spotify»)
// или база геолокации («geoip:maxmind», «country:consensus»).
type GeoScreen struct {
	ID string `json:"id"`
	// Name — название с эмодзи; пусто — стандартное, оно есть только у
	// GeoDefaultScreens.
	Name string `json:"name,omitempty"`
	// Kind — какие источники брать, если Sources пуст: GeoKind*, пусто — все.
	Kind    string   `json:"kind,omitempty"`
	Sources []string `json:"sources"`
	// Servers — хосты панели (uuid), Countries — коды стран строчными; пусто —
	// без ограничения.
	Servers   []string `json:"servers"`
	Countries []string `json:"countries"`
	// Pick — что человек выбирает сам (GeoDim*), в порядке показа.
	Pick []string `json:"pick"`
	// Show — что в ответе: GeoShow*.
	Show string `json:"show"`
	// Access — только серверы, где сервис работает: GeoAccess*, пусто — любые.
	Access string `json:"access,omitempty"`
	// Group — по чему сгруппирован ответ: GeoDim*.
	Group string `json:"group"`
}

// GeoDims — измерения конструктора.
var GeoDims = []string{GeoDimSource, GeoDimCountry, GeoDimServer}

const (
	GeoDimServer  = "server"
	GeoDimSource  = "source"
	GeoDimCountry = "country"

	GeoKindService = "service"
	GeoKindBase    = "base"

	GeoShowBoth    = "both"
	GeoShowAccess  = "access"
	GeoShowCountry = "country"

	// GeoAccessWorks — хотя бы с ограничениями, GeoAccessFull — полностью.
	GeoAccessWorks = "works"
	GeoAccessFull  = "full"

	GeoScreenFind    = "find"
	GeoScreenWorks   = "works"
	GeoScreenCountry = "country"
	GeoScreenBases   = "bases"

	GeoMaxScreens     = 12
	GeoMaxScreenItems = 500
)

// GeoDefaultScreens — готовые экраны. Сразу включён только GeoScreenFind.
func GeoDefaultScreens() []GeoScreen {
	none := []string{}
	return []GeoScreen{
		{ID: GeoScreenFind, Kind: GeoKindService, Sources: none, Servers: none, Countries: none, Pick: []string{GeoDimSource, GeoDimCountry, GeoDimServer}, Show: GeoShowBoth, Group: GeoDimSource},
		{ID: GeoScreenWorks, Kind: GeoKindService, Sources: none, Servers: none, Countries: none, Pick: []string{GeoDimSource}, Show: GeoShowBoth, Access: GeoAccessWorks, Group: GeoDimSource},
		{ID: GeoScreenCountry, Kind: GeoKindService, Sources: none, Servers: none, Countries: none, Pick: []string{GeoDimSource}, Show: GeoShowCountry, Group: GeoDimCountry},
		{ID: GeoScreenBases, Kind: GeoKindBase, Sources: none, Servers: none, Countries: none, Pick: []string{GeoDimServer}, Show: GeoShowCountry, Group: GeoDimServer},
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

// GeoModes — постоянные виды раздела, без экранов конструктора.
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
	// IP — внешний адрес ноды; только для администратора.
	IP string `json:"ip,omitempty"`
	// Known — последний известный ответ каждой строки (GeoItemKey): проверка, которая
	// сейчас не удалась, его не стирает. По нему видно, что изменилось. Ключ
	// "last" занят: под ним прежние сборки хранили одни состояния строками.
	Known map[string]GeoAnswer `json:"known,omitempty"`
	// Detail — полный отчёт утилиты geocheck для администратора; заполнен
	// только при записи, читается отдельно.
	Detail json.RawMessage `json:"-"`
}

// GeoAnswer — что строка отчёта говорит о ноде: доступ (GeoState*) и код страны.
// Пустое поле — неизвестно.
type GeoAnswer struct {
	State   string `json:"s,omitempty"`
	Country string `json:"c,omitempty"`
}

// GeoPoint — точка истории: одна удачная проверка ноды.
type GeoPoint struct {
	NodeUUID  string `json:"-"`
	CheckedAt string `json:"-"`

	IP   string `json:"ip,omitempty"`
	Type string `json:"type,omitempty"`
	// Risk — риск адреса, 0–100; nil — репутацию узнать не удалось.
	Risk    *int        `json:"risk,omitempty"`
	Flags   []string    `json:"flags,omitempty"`
	Changes []GeoChange `json:"changes,omitempty"`
}

// GeoChange — что изменилось в строке отчёта Item (GeoItemKey) с прошлой
// проверки. Заполнено только изменившееся: состояние, страна или то и другое.
type GeoChange struct {
	Item string    `json:"id"`
	Was  GeoAnswer `json:"was"`
	Now  GeoAnswer `json:"now"`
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
	if !g.Init {
		g.Days = GeoDefaultDays
		g.Blocks = []string{GeoBlockCountry, GeoBlockAI, GeoBlockAccess, GeoBlockServices}
		g.Hidden = slices.Clone(geoHiddenDefault)
		g.Init = true
	}
	if g.View.Screens == nil {
		g.View.Screens = GeoDefaultScreens()
		// После возврата с прежней сборки в видах бывают экраны, которых уже нет.
		g.View.KeepModes()
		// Подбор показывает все сервисы. Если админ что-то из них убрал с глаз,
		// сам собой подбор не включается.
		if !slices.Contains(g.View.Modes, GeoScreenFind) && !slices.ContainsFunc(geoServiceBlocks, func(b string) bool { return !g.BlockOn(b) }) {
			g.View.Modes = append(g.View.Modes, GeoScreenFind)
		}
	}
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
	if !geoScreensValid(v.Screens) {
		return false
	}
	if len(v.Modes) == 0 || !uniqueOf(v.Modes, v.ModeIDs()) || (v.Group != GeoGroupCountry && v.Group != GeoGroupState) ||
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

func geoScreensValid(screens []GeoScreen) bool {
	if screens == nil || len(screens) > GeoMaxScreens {
		return false
	}
	// «table» занят таблицей на страницах.
	seen := map[string]bool{GeoModeServices: true, GeoModeServers: true, "table": true}
	for _, s := range screens {
		if !geoIDValid(s.ID) || seen[s.ID] || !s.Valid() {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

// Valid — настройки экрана в допустимых пределах.
func (s GeoScreen) Valid() bool {
	standard := slices.ContainsFunc(GeoDefaultScreens(), func(d GeoScreen) bool { return d.ID == s.ID })
	if !GeoNameValid(s.Name) && (s.Name != "" || !standard) {
		return false
	}
	for _, list := range [][]string{s.Sources, s.Servers, s.Countries} {
		if len(list) > GeoMaxScreenItems || slices.ContainsFunc(list, func(v string) bool { return v == "" || len(v) > 80 }) {
			return false
		}
	}
	return uniqueOf(s.Pick, GeoDims) && slices.Contains(GeoDims, s.Group) &&
		slices.Contains([]string{"", GeoKindService, GeoKindBase}, s.Kind) &&
		slices.Contains([]string{GeoShowBoth, GeoShowAccess, GeoShowCountry}, s.Show) &&
		slices.Contains([]string{"", GeoAccessWorks, GeoAccessFull}, s.Access)
}

// geoIDValid — код подборки или экрана: он попадает в кнопки Telegram.
func geoIDValid(id string) bool {
	return id != "" && len(id) <= 16 && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789") == ""
}

func geoSetsValid(sets []GeoSet) bool {
	if sets == nil || len(sets) > GeoMaxSets {
		return false
	}
	seen := map[string]bool{}
	for _, s := range sets {
		if !geoIDValid(s.ID) || seen[s.ID] || len(s.Services) > GeoMaxSetServices {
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
		if len(g.Blocks) > 0 || !slices.Contains(GeoModes, m) {
			out = append(out, m)
		}
	}
	return out
}

// ModeIDs — все виды раздела: постоянные и экраны конструктора.
func (v GeoView) ModeIDs() []string {
	out := slices.Clone(GeoModes)
	for _, s := range v.Screens {
		out = append(out, s.ID)
	}
	return out
}

// KeepModes убирает из включённых видов несуществующие. Без единого вида
// раздела нет — для этого есть «Раздел выключен».
func (v *GeoView) KeepModes() {
	ids := v.ModeIDs()
	v.Modes = slices.DeleteFunc(v.Modes, func(m string) bool { return !slices.Contains(ids, m) })
	if len(v.Modes) == 0 {
		v.Modes = []string{GeoModeServices}
	}
}

// ShownScreen — экран конструктора, если он включён.
func (g GeoCheckConfig) ShownScreen(id string) (GeoScreen, bool) {
	s, ok := g.View.Screen(id)
	return s, ok && slices.Contains(g.View.Modes, id)
}

// Screen — экран конструктора по коду.
func (v GeoView) Screen(id string) (GeoScreen, bool) {
	for _, s := range v.Screens {
		if s.ID == id {
			return s, true
		}
	}
	return GeoScreen{}, false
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
	// Sources, Hosts и Countries — из чего собирается экран конструктора: сервисы
	// и геобазы, серверы, встреченные страны.
	Sources   []AdminGeoSource `json:"sources"`
	Hosts     []AdminGeoItem   `json:"hosts"`
	Countries []AdminGeoItem   `json:"countries"`
	// SetNames — стандартные названия подборок, StandardScreens — готовые экраны
	// вместе с их стандартными названиями.
	SetNames        map[string]string `json:"set_names"`
	StandardScreens []GeoScreen       `json:"standard_screens"`
	Nodes           []AdminGeoNode    `json:"nodes"`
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

// AdminGeoSource — источник конструктора: сервис или геобаза (Base). Checks —
// доступ проверяется, а не только страна.
type AdminGeoSource struct {
	AdminGeoItem
	Base   bool `json:"base,omitempty"`
	Checks bool `json:"checks,omitempty"`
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

// AdminGeoReputation — репутация адресов нод и её история, от новых проверок к
// старым. От настроек показа пользователю не зависит.
type AdminGeoReputation struct {
	Nodes []AdminGeoReputationNode `json:"nodes"`
}

type AdminGeoReputationNode struct {
	UUID   string          `json:"uuid"`
	Name   string          `json:"name"`
	Points []AdminGeoPoint `json:"points"`
}

// AdminGeoPoint — одна проверка. Level — GeoRisk*. Was — предыдущая проверка,
// если с неё что-то изменилось; Added и Removed — отметки адреса, Changes —
// сервисы и геобазы.
type AdminGeoPoint struct {
	CheckedAt string            `json:"checked_at"`
	IP        string            `json:"ip,omitempty"`
	Type      string            `json:"type,omitempty"`
	Risk      int               `json:"risk"`
	Level     string            `json:"level"`
	Flags     []string          `json:"flags"`
	Was       *AdminGeoPointWas `json:"was,omitempty"`
	Changes   []AdminGeoChange  `json:"changes"`
}

type AdminGeoPointWas struct {
	IP      string   `json:"ip,omitempty"`
	Type    string   `json:"type,omitempty"`
	Risk    int      `json:"risk"`
	Level   string   `json:"level"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// AdminGeoChange — что изменилось у сервиса или геобазы, словами.
type AdminGeoChange struct {
	Source string `json:"source"`
	Was    string `json:"was"`
	Now    string `json:"now"`
}

const (
	GeoRiskLow    = "low"
	GeoRiskMedium = "medium"
	GeoRiskHigh   = "high"
)
