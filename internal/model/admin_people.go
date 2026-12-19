package model

import "errors"

// UserContact — как назвать пользователя: имя и ник из Telegram, почта из
// веб-кабинета.
type UserContact struct {
	Name     string
	Username string
	Email    string
}

// AdminUserRef — пользователь в строках веб-админки (платежи, заявки,
// пригласивший): номер и то, как его назвать.
type AdminUserRef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email,omitempty"`
}

// Отборы списка пользователей в веб-админке. Числа на «Обзоре» ведут на
// отбор с тем же условием.
const (
	AdminUsersActive   = "active"   // подписка идёт
	AdminUsersTrial    = "trial"    // идёт пробный период
	AdminUsersExpiring = "expiring" // кончается в ближайшие дни
	AdminUsersExpired  = "expired"  // была и кончилась
	AdminUsersNoSub    = "none"     // действующей подписки нет
	AdminUsersGrace    = "grace"    // в грейсе
	AdminUsersBlocked  = "blocked"  // заблокированы в боте
	AdminUsersPending  = "pending"  // ждут доступа в закрытый бот
)

// AdminUserAutoPay — автопродление в карточке пользователя.
type AdminUserAutoPay struct {
	Enabled   bool   `json:"enabled"`
	Method    string `json:"method"`
	Title     string `json:"title"`
	Months    int    `json:"months"`
	Amount    string `json:"amount"`
	LastPayAt string `json:"last_pay_at,omitempty"`
	Fails     int    `json:"fails"`
	LastError string `json:"last_error,omitempty"`
}

// AdminUserDevice — подключённое устройство; пустые поля клиент не прислал.
type AdminUserDevice struct {
	Model     string `json:"model"`
	App       string `json:"app"`
	Platform  string `json:"platform"`
	HWID      string `json:"hwid"`
	FirstSeen string `json:"first_seen,omitempty"`
	LastSeen  string `json:"last_seen,omitempty"`
}

// AdminUserDevices — устройства пользователя. Limit 0 — без ограничения.
type AdminUserDevices struct {
	Used  int               `json:"used"`
	Limit int               `json:"limit"`
	Items []AdminUserDevice `json:"items"`
}

// AdminPendingCounts — сколько заявок ждёт решения.
type AdminPendingCounts struct {
	Cabinet   int `json:"cabinet"`
	P2PAccess int `json:"p2p_access"`
	P2P       int `json:"p2p"`
}

var (
	// ErrUserUnreachable — чата с ботом у пользователя нет: он пришёл по почте
	// или заблокировал бота.
	ErrUserUnreachable = errors.New("user has no chat with the bot")
	// ErrBalanceChanged — баланс изменился после того, как его показали.
	ErrBalanceChanged = errors.New("balance changed")
)
