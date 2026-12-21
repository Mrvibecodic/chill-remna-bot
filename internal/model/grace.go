package model

// GraceConfig — грейс после окончания оплаченного срока: бот сам продлевает
// истёкшую подписку на несколько дней с урезанными условиями, а по концу
// грейса или при покупке возвращает учётке прежние параметры. ⚠ Поле живёт в
// конфиге-блобе: старый образ при сохранении конфига его выбрасывает, и грейс
// выключается.
type GraceConfig struct {
	Enabled bool `json:"enabled"`
	// Days — длительность грейса в днях.
	Days int `json:"days"`
	// TrafficGB — лимит трафика на грейс; 0 — без лимита.
	TrafficGB int `json:"traffic_gb"`
	// Strategy — стратегия сброса трафика на грейс.
	Strategy string `json:"strategy"`
	// DeviceLimit — лимит устройств на грейс; 0 — не менять.
	DeviceLimit int `json:"device_limit"`
	// InternalSquad — внутренний сквад на грейс (единственный); пусто — сквады
	// учётки не меняются.
	InternalSquad string `json:"internal_squad,omitempty"`
	// ExternalSquad — внешний сквад на грейс; пусто — не менять.
	ExternalSquad string `json:"external_squad,omitempty"`
	// ResetTrafficExit — обнулять счётчик трафика на выходе из грейса:
	// скачанное за грейс не съедает следующий оплаченный период.
	ResetTrafficExit bool `json:"reset_traffic_exit"`
	Init             bool `json:"init"`
}

// AdminWebGrace — настройки грейса для кабинета и число людей в грейсе.
type AdminWebGrace struct {
	GraceConfig
	Active int `json:"active"`
	// Итоги грейсов за 30 дней и за всё время; nil — не прочитались.
	Stats30  *AdminGraceStats `json:"stats_30,omitempty"`
	StatsAll *AdminGraceStats `json:"stats_all,omitempty"`
}

// GraceDefaultDays — длительность грейса по умолчанию.
const GraceDefaultDays = 7

// GraceMaxDays — потолок длительности грейса.
const GraceMaxDays = 90

func (c *BotConfig) NormalizeGrace() {
	g := &c.Grace
	if g.Init {
		return
	}
	g.Days = GraceDefaultDays
	g.Strategy = "NO_RESET"
	g.ResetTrafficExit = true
	g.Init = true
}

// Valid — настройки грейса в допустимых пределах.
func (g GraceConfig) Valid() bool {
	return g.Days >= 1 && g.Days <= GraceMaxDays && g.TrafficGB >= 0 && g.DeviceLimit >= 0 && ValidStrategy(g.Strategy)
}

// GraceParams — параметры учётки в панели, которые меняет грейс.
type GraceParams struct {
	// Squads — внутренние сквады; SquadsSet — грейс их менял.
	Squads    []string `json:"sq,omitempty"`
	SquadsSet bool     `json:"sqs,omitempty"`
	// ExtSquad — внешний сквад ("" — нет); ExtSet — грейс его менял.
	ExtSquad string `json:"ex,omitempty"`
	ExtSet   bool   `json:"exs,omitempty"`
	Traffic  int64  `json:"tl"`
	Strategy string `json:"ts"`
	// HWID — лимит устройств (nil — по умолчанию панели); HWIDSet — грейс его
	// менял.
	HWID    *int `json:"hw,omitempty"`
	HWIDSet bool `json:"hws,omitempty"`
}

// GraceState — человек в грейсе. Строка остаётся и после конца грейса
// (EndedAt), чтобы окончание самого грейса не запускало его заново.
type GraceState struct {
	TelegramID int64
	// PaidExpire — срок в панели в момент ухода в грейс.
	PaidExpire string
	GraceUntil string
	// Orig — параметры учётки до грейса, Applied — выставленные грейсом.
	Orig      GraceParams `json:"orig"`
	Applied   GraceParams `json:"applied"`
	StartedAt string
	EndedAt   string
}

// Active — грейс идёт.
func (s *GraceState) Active() bool { return s != nil && s.EndedAt == "" }
