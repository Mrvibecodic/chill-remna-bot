package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

// Свои кнопки главного меню в вебе — те же общие операции, что у раздела
// «Интерфейс → Кнопки меню» в боте.

// webMenuError переводит отказ по содержимому в код для веба.
func webMenuError(err error) error {
	if key := menuRefusalKey(err); key != "" {
		return model.AdminMenuButtonError{Code: strings.TrimPrefix(key, "mbt.")}
	}
	return err
}

func validMenuButtonID(id string) bool {
	return id != "" && len(id) <= 32 && strings.TrimSpace(id) == id
}

func (a *App) AdminWebMenuButtons() model.AdminMenuButtons {
	c := a.menuButtonsCfg()
	items := c.Items
	if items == nil {
		items = []model.MenuButton{}
	}
	return model.AdminMenuButtons{Top: c.Top, Items: items, Max: model.MenuButtonsMax, TextMax: model.MenuButtonTextMax}
}

func (a *App) AdminWebSetMenuButtonsTop(ctx context.Context, top bool) error {
	return a.editMenuButtonsCfg(ctx, func(c *model.MenuButtonsConfig) error {
		c.Top = top
		return nil
	})
}

func (a *App) AdminWebAddMenuButton(ctx context.Context, kind, text, url string) (string, error) {
	if kind != model.MenuButtonURL && kind != model.MenuButtonWebApp {
		return "", errors.New("invalid kind")
	}
	id, err := a.addMenuButtonCore(ctx, model.MenuButton{Kind: kind, Text: text, URL: url})
	return id, webMenuError(err)
}

// AdminWebEditMenuButton применяет заданные поля одной операцией: сначала
// вид (адрес проверяется под новый вид), потом остальное.
func (a *App) AdminWebEditMenuButton(ctx context.Context, id string, ch model.AdminMenuButtonChange) error {
	if !validMenuButtonID(id) {
		return errors.New("invalid button")
	}
	var text string
	if ch.Text != nil {
		t, ok := cleanMenuButtonText(*ch.Text)
		if !ok {
			return model.AdminMenuButtonError{Code: "bad_text"}
		}
		text = t
	}
	if ch.Kind != nil && *ch.Kind != model.MenuButtonURL && *ch.Kind != model.MenuButtonWebApp {
		return errors.New("invalid kind")
	}
	if ch.Audience != nil {
		switch *ch.Audience {
		case model.MenuAudienceAll, model.MenuAudienceSub, model.MenuAudienceNoSub:
		default:
			return errors.New("invalid audience")
		}
	}
	if ch.Style != nil {
		switch *ch.Style {
		case model.MenuStyleDefault, model.MenuStylePrimary, model.MenuStyleSuccess, model.MenuStyleDanger:
		default:
			return errors.New("invalid style")
		}
	}
	err := a.editMenuButtonCore(ctx, id, func(c *model.MenuButtonsConfig, i int) error {
		b := &c.Items[i]
		kind := b.Kind
		if ch.Kind != nil {
			kind = *ch.Kind
		}
		if ch.URL != nil {
			u, key := normalizeMenuButtonURL(kind, *ch.URL)
			if key != "" {
				return menuButtonRefusal{key}
			}
			b.URL = u
		}
		if ch.Kind != nil {
			if err := setMenuButtonKind(b, kind); err != nil {
				return err
			}
		}
		if ch.Text != nil {
			b.Text = text
		}
		if ch.Audience != nil {
			b.Audience = *ch.Audience
		}
		if ch.Style != nil {
			b.Style = *ch.Style
		}
		if ch.Hidden != nil {
			b.Hidden = *ch.Hidden
		}
		if ch.SameRow != nil {
			b.SameRow = *ch.SameRow && i > 0
		}
		return nil
	})
	return webMenuError(err)
}

func (a *App) AdminWebMoveMenuButton(ctx context.Context, id string, delta int) error {
	if !validMenuButtonID(id) || (delta != -1 && delta != 1) {
		return errors.New("invalid move")
	}
	return a.moveMenuButtonCore(ctx, id, delta)
}

func (a *App) AdminWebDeleteMenuButton(ctx context.Context, id string) error {
	if !validMenuButtonID(id) {
		return errors.New("invalid button")
	}
	return a.deleteMenuButtonCore(ctx, id)
}

// AdminWebSetMenuButtonIcon ставит премиум-иконку по id эмодзи; пусто —
// убрать. Иконка проверяется отправкой администратору, как в боте.
func (a *App) AdminWebSetMenuButtonIcon(ctx context.Context, id, icon string) error {
	if !validMenuButtonID(id) {
		return errors.New("invalid button")
	}
	icon = strings.TrimSpace(icon)
	if icon != "" {
		if !validCustomEmojiID(icon) {
			return model.AdminMenuButtonError{Code: "bad_icon"}
		}
		cfg := a.menuButtonsCfg()
		i := cfg.Index(id)
		if i < 0 {
			return errMenuButtonGone
		}
		if a.cfg == nil || a.cfg.AdminID == 0 || !a.probeMenuButtonIcon(ctx, a.cfg.AdminID, cfg.Items[i], icon) {
			return model.AdminMenuButtonError{Code: "icon_rejected"}
		}
	}
	return a.editMenuButtonCore(ctx, id, func(c *model.MenuButtonsConfig, i int) error {
		c.Items[i].Icon = icon
		return nil
	})
}
