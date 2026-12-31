package app

import (
	"context"
	"errors"
	"strings"

	"github.com/go-telegram/bot/models"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func (a *App) AdminWebTexts(query string, page int) ([]model.AdminWebTextItem, int, string, error) {
	if page < 0 || page > 100000 || len(query) > 512 {
		return nil, 0, "", errors.New("invalid query")
	}
	var keys []string
	if strings.TrimSpace(query) != "" {
		keys = a.searchTexts(query)
	} else {
		for _, e := range i18n.EditableAll() {
			keys = append(keys, e.Key)
		}
	}
	items, total, lang := a.adminTextItems(keys, page)
	return items, total, lang, nil
}

// adminTextItems — страница текстов keys для редактора веб-админки.
func (a *App) adminTextItems(keys []string, page int) ([]model.AdminWebTextItem, int, string) {
	lang := a.botLang()
	total := len(keys)
	start := page * 20
	if start > total {
		start = total
	}
	end := start + 20
	if end > total {
		end = total
	}
	items := make([]model.AdminWebTextItem, 0, end-start)
	for _, key := range keys[start:end] {
		e, ok := i18n.EditableByKey(key)
		if !ok {
			continue
		}
		canon, custom := i18n.Effective(lang, key)
		stored, exists := a.textOverride(lang, key)
		vars := []string{}
		for _, v := range e.UniqueVars() {
			vars = append(vars, v.VarName(lang))
		}
		items = append(items, model.AdminWebTextItem{
			Key: key, Section: e.Section, Where: e.WhereText(lang),
			Text: i18n.Display(lang, key, canon), Default: i18n.Display(lang, key, i18n.DefaultCanonical(lang, key)),
			Custom: custom, Hideable: e.Hideable, Stale: exists && textStale(lang, key, stored),
			Broken: exists && a.textRejected(lang, key) != nil, Vars: vars,
		})
	}
	return items, total, lang
}

func (a *App) AdminWebResetTexts(ctx context.Context, expectedLanguage string) error {
	if expectedLanguage != "ru" && expectedLanguage != "en" {
		return errors.New("invalid language")
	}
	return a.resetAllTexts(ctx, expectedLanguage)
}

// AdminWebTextChange меняет текст языка, который показывал редактор. Если язык
// бота с тех пор сменился, правка отклоняется (ErrTextsLanguageChanged), а не
// уходит в другой язык.
func (a *App) AdminWebTextChange(ctx context.Context, key, action, text, language string, confirmWarnings bool) ([]string, error) {
	e, ok := i18n.EditableByKey(key)
	if !ok {
		return nil, errors.New("unknown text")
	}
	if language != "ru" && language != "en" {
		return nil, errors.New("invalid language")
	}
	lang := language
	if a.botLang() != lang {
		return nil, model.ErrTextsLanguageChanged
	}
	switch action {
	case "test":
		if a.cfg == nil || a.cfg.AdminID == 0 {
			return nil, errors.New("administrator unavailable")
		}
		return nil, a.sendTextTest(ctx, a.cfg.AdminID, key)
	case "reset":
		return nil, a.setTextOverrideFor(ctx, lang, lang, key, "")
	case "hide":
		if !e.Hideable {
			return nil, errors.New("not hideable")
		}
		return nil, a.hideTextOverrideFor(ctx, lang, lang, key)
	case "keep":
		return nil, a.keepTextOverrideFor(ctx, lang, lang, key)
	case "save":
		if len(text) > 32768 {
			return nil, errors.New("text too long")
		}
		canon, errs, warns := a.textDraftFromMessage(lang, key, &models.Message{Text: text})
		if len(errs) > 0 {
			return errs, errors.New("invalid text")
		}
		if len(warns) > 0 && !confirmWarnings {
			return warns, errors.New("confirmation required")
		}
		return warns, a.setTextOverrideFor(ctx, lang, lang, key, canon)
	default:
		return nil, errors.New("unknown action")
	}
}
