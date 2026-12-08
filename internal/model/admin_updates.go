package model

type AdminWebUpdates struct {
	Enabled       bool   `json:"enabled"`
	Channel       string `json:"channel"`
	ChannelChosen bool   `json:"channel_chosen"`
	// Current — сборка, на которой работает бот; Running — обновление идёт
	// (скачивание или перезапуск); Last — итог последнего обновления с
	// запуска процесса, nil — обновлений не было.
	Current string                `json:"current"`
	Running bool                  `json:"running"`
	Last    *AdminWebUpdateResult `json:"last"`
}

// Итоги обновления для кабинета.
const (
	UpdateDone        = "done"         // бот перезапущен на новой сборке
	UpdateSameVersion = "same_version" // перезапущен, сборка та же
	UpdateFailed      = "failed"       // образ не скачан или compose не применён
	UpdateNoRestart   = "no_restart"   // образ скачан, контейнер не перезапустился
)

type AdminWebUpdateResult struct {
	Status string `json:"status"`
	From   string `json:"from"`
	To     string `json:"to"`
	At     string `json:"at"`
}

type AdminWebUpdateCheck struct {
	Current  string   `json:"current"`
	Latest   string   `json:"latest"`
	UpToDate bool     `json:"up_to_date"`
	Changes  []string `json:"changes"`
}
