package app

import (
	"context"
	"errors"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Общие операции своих кнопок меню для бота и веба.

// errMenuButtonGone — кнопки с этим ID уже нет (удалена в другом окне).
var errMenuButtonGone = model.ErrMenuButtonGone

// errMenuButtonsFull — кнопок уже model.MenuButtonsMax.
var errMenuButtonsFull = model.ErrMenuButtonsFull

// menuButtonRefusal — правка отклонена по содержимому; key — ключ пояснения
// для бота (mbt.*), он же код ошибки для веба.
type menuButtonRefusal struct{ key string }

func (e menuButtonRefusal) Error() string { return e.key }

// menuRefusalKey — ключ пояснения отказа; пусто — ошибка не по содержимому.
func menuRefusalKey(err error) string {
	var r menuButtonRefusal
	if errors.As(err, &r) {
		return r.key
	}
	return ""
}

// editMenuButtonsCfg меняет свои кнопки на копии конфига и пишет её в базу;
// в памяти изменение появляется только после успешной записи.
func (a *App) editMenuButtonsCfg(ctx context.Context, fn func(c *model.MenuButtonsConfig) error) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errStorageUnavailable
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	if err := fn(&cfg.MenuButtons); err != nil {
		return err
	}
	if len(cfg.MenuButtons.Items) > 0 {
		cfg.MenuButtons.Items[0].SameRow = false
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.MenuButtons = cfg.MenuButtons
	return nil
}

// editMenuButtonCore меняет одну кнопку; fn вернёт отказ, если правка
// невозможна.
func (a *App) editMenuButtonCore(ctx context.Context, id string, fn func(c *model.MenuButtonsConfig, i int) error) error {
	return a.editMenuButtonsCfg(ctx, func(c *model.MenuButtonsConfig) error {
		i := c.Index(id)
		if i < 0 {
			return errMenuButtonGone
		}
		return fn(c, i)
	})
}

// addMenuButtonCore добавляет кнопку в конец списка и возвращает её ID.
// Подпись и адрес проверяются здесь же: бот проверяет их и раньше, по шагам.
func (a *App) addMenuButtonCore(ctx context.Context, b model.MenuButton) (string, error) {
	if b.Kind != model.MenuButtonWebApp {
		b.Kind = model.MenuButtonURL
	}
	t, ok := cleanMenuButtonText(b.Text)
	if !ok {
		return "", menuButtonRefusal{"mbt.bad_text"}
	}
	u, key := normalizeMenuButtonURL(b.Kind, b.URL)
	if key != "" {
		return "", menuButtonRefusal{key}
	}
	b.Text, b.URL = t, u
	b.Audience, b.Style, b.Hidden, b.SameRow, b.Icon = model.MenuAudienceAll, model.MenuStyleDefault, false, false, ""
	err := a.editMenuButtonsCfg(ctx, func(c *model.MenuButtonsConfig) error {
		if len(c.Items) >= model.MenuButtonsMax {
			return errMenuButtonsFull
		}
		b.ID = model.NewMenuButtonID(func(id string) bool { return c.Index(id) >= 0 })
		c.Items = append(c.Items, b)
		return nil
	})
	if err != nil {
		return "", err
	}
	return b.ID, nil
}

// deleteMenuButtonCore удаляет кнопку.
func (a *App) deleteMenuButtonCore(ctx context.Context, id string) error {
	return a.editMenuButtonCore(ctx, id, func(c *model.MenuButtonsConfig, i int) error {
		c.Items = append(c.Items[:i], c.Items[i+1:]...)
		return nil
	})
}

// moveMenuButtonCore сдвигает кнопку на соседнее место (delta ±1); на краю
// списка ничего не меняется.
func (a *App) moveMenuButtonCore(ctx context.Context, id string, delta int) error {
	return a.editMenuButtonCore(ctx, id, func(c *model.MenuButtonsConfig, i int) error {
		j := i + delta
		if j < 0 || j >= len(c.Items) {
			return nil
		}
		c.Items[i], c.Items[j] = c.Items[j], c.Items[i]
		return nil
	})
}

// setMenuButtonKindCore меняет вид кнопки. Мини-апп открывается только по
// https: обычная ссылка вида @канал или t.me такой кнопкой стать не может.
func setMenuButtonKind(b *model.MenuButton, kind string) error {
	if kind == model.MenuButtonWebApp {
		if !validWebAppURL(b.URL) {
			return menuButtonRefusal{"mbt.kind_need_https"}
		}
		b.Kind = model.MenuButtonWebApp
		return nil
	}
	b.Kind = model.MenuButtonURL
	return nil
}

// probeMenuButtonIcon проверяет премиум-иконку настоящей отправкой
// администратору: без Premium у владельца Telegram её не примет, а узнать это
// заранее нечем. Проверочное сообщение сразу удаляется.
func (a *App) probeMenuButtonIcon(ctx context.Context, chatID int64, b model.MenuButton, icon string) bool {
	if a.msg == nil {
		return false
	}
	b.Icon = icon
	ib, ok := menuButtonInline(b, true)
	if !ok {
		// Адрес кнопки битый — проверять иконку на ней нечем.
		ib = models.InlineKeyboardButton{Text: b.Text, IconCustomEmojiID: icon, URL: "https://t.me"}
	}
	msgID := a.msg.SendKB(ctx, chatID, i18n.T(a.lang(chatID), "mbt.icon_probe"), [][]models.InlineKeyboardButton{{ib}})
	if msgID == 0 {
		return false
	}
	a.msg.Delete(ctx, chatID, msgID)
	// Иконки снова принимаются — Premium, видимо, продлён.
	a.iconsOff.Store(false)
	return true
}

// validCustomEmojiID — id премиум-эмодзи: только цифры.
func validCustomEmojiID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	return strings.Trim(s, "0123456789") == ""
}
