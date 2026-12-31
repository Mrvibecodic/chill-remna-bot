package model

import "errors"

// BlocklistEntry — строка списка блокировок: Telegram ID и причина.
type BlocklistEntry struct {
	TelegramID int64
	Reason     string
}

// BlocklistImport — итог загрузки списка блокировок.
type BlocklistImport struct {
	// Added — новые записи, Known — уже были в списке или заблокированы в боте.
	Added int
	Known int
	// Skipped — строки файла, в которых нет Telegram ID.
	Skipped int
	// Registered — кто уже пользуется ботом: загрузка их не блокирует.
	Registered []int64
}

var (
	// ErrBlocklistFile — в файле нет ни одного Telegram ID.
	ErrBlocklistFile = errors.New("no telegram ids in the file")
	// ErrBlocklistTooBig — файл больше допустимого.
	ErrBlocklistTooBig = errors.New("blocklist file is too big")
)

// BlocklistMaxBytes — предел размера файла списка блокировок.
const BlocklistMaxBytes = 5 << 20

// AdminBlocklistImport — итог загрузки для веб-админки.
type AdminBlocklistImport struct {
	Added      int            `json:"added"`
	Known      int            `json:"known"`
	Skipped    int            `json:"skipped"`
	Registered []AdminUserRef `json:"registered"`
}
