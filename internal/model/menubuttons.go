package model

import (
	"crypto/rand"
	"encoding/hex"
)

// Свои кнопки главного меню: админ добавляет ссылки на канал, инструкцию,
// сайт или чужой мини-апп. Кнопки без callback — бот их нажатия не видит,
// поэтому хранить нужно только то, что рисуется.

// Виды своих кнопок.
const (
	// MenuButtonURL — обычная ссылка: https/http, t.me, tg://.
	MenuButtonURL = "url"
	// MenuButtonWebApp — страница, открытая мини-аппом этого бота. Telegram
	// принимает такую кнопку только с https-адресом.
	MenuButtonWebApp = "webapp"
)

// Кому показывать кнопку.
const (
	MenuAudienceAll   = ""      // всем
	MenuAudienceSub   = "sub"   // только с подпиской
	MenuAudienceNoSub = "nosub" // только без подписки
)

// Цвета кнопки (поле style в Bot API 9.4). Пусто — цвет клиента Telegram.
const (
	MenuStyleDefault = ""
	MenuStylePrimary = "primary" // синий
	MenuStyleSuccess = "success" // зелёный
	MenuStyleDanger  = "danger"  // красный
)

// MenuButtonsMax — сколько своих кнопок можно завести. Меню и так длинное, а
// у Telegram есть предел на число кнопок в одном сообщении.
const MenuButtonsMax = 12

// MenuButtonTextMax — предел подписи в символах. Длинная подпись всё равно
// обрежется многоточием на телефоне.
const MenuButtonTextMax = 40

// MenuButton — одна своя кнопка.
type MenuButton struct {
	// ID — постоянный короткий ключ: по нему кнопки админки находят свою
	// запись, даже если список с тех пор пересортировали.
	ID   string `json:"id"`
	Text string `json:"text"`
	URL  string `json:"url"`
	Kind string `json:"kind"`
	// Audience — кому видна: MenuAudience*.
	Audience string `json:"audience,omitempty"`
	// Hidden — снята с показа, но не удалена.
	Hidden bool `json:"hidden,omitempty"`
	// SameRow — стоит в одном ряду с предыдущей кнопкой списка.
	SameRow bool `json:"same_row,omitempty"`
	// Icon — id премиум-эмодзи перед подписью (icon_custom_emoji_id).
	// Telegram показывает его, только если у владельца бота есть Premium
	// или бот купил юзернейм на Fragment.
	Icon string `json:"icon,omitempty"`
	// Style — цвет кнопки: MenuStyle*.
	Style string `json:"style,omitempty"`
}

// IsWebApp — кнопка открывает мини-апп.
func (b MenuButton) IsWebApp() bool { return b.Kind == MenuButtonWebApp }

// VisibleTo — показывать ли кнопку человеку с подпиской (hasSub) или без.
func (b MenuButton) VisibleTo(hasSub bool) bool {
	if b.Hidden {
		return false
	}
	switch b.Audience {
	case MenuAudienceSub:
		return hasSub
	case MenuAudienceNoSub:
		return !hasSub
	}
	return true
}

// MenuButtonsConfig — свои кнопки и место их блока в меню.
type MenuButtonsConfig struct {
	Items []MenuButton `json:"items,omitempty"`
	// Top — блок своих кнопок над стандартными; иначе — под ними, перед
	// «Группой» и «Поддержкой».
	Top bool `json:"top,omitempty"`
}

// Index — позиция кнопки с этим ID; -1 — нет такой.
func (c MenuButtonsConfig) Index(id string) int {
	for i, b := range c.Items {
		if b.ID == id {
			return i
		}
	}
	return -1
}

// NormalizeMenuButtons чинит список после загрузки: кнопке без ID (правка
// базы, импорт) выдаётся свой, повтор ID получает новый, у первой кнопки
// снимается «в ряд с предыдущей» — цепляться ей не к чему.
func (c *BotConfig) NormalizeMenuButtons() {
	items := c.MenuButtons.Items
	seen := map[string]bool{}
	for i := range items {
		if items[i].ID == "" || seen[items[i].ID] {
			items[i].ID = NewMenuButtonID(func(id string) bool { return seen[id] })
		}
		seen[items[i].ID] = true
		if items[i].Kind != MenuButtonWebApp {
			items[i].Kind = MenuButtonURL
		}
		switch items[i].Audience {
		case MenuAudienceAll, MenuAudienceSub, MenuAudienceNoSub:
		default:
			items[i].Audience = MenuAudienceAll
		}
		switch items[i].Style {
		case MenuStyleDefault, MenuStylePrimary, MenuStyleSuccess, MenuStyleDanger:
		default:
			items[i].Style = MenuStyleDefault
		}
	}
	if len(items) > 0 {
		items[0].SameRow = false
	}
}

// NewMenuButtonID — случайный короткий ID, которого нет среди занятых.
func NewMenuButtonID(taken func(string) bool) string {
	for {
		var b [4]byte
		_, _ = rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		if !taken(id) {
			return id
		}
	}
}
