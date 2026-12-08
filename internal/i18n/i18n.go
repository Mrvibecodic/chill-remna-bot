package i18n

import (
	"context"
	"fmt"
)

const Fallback = "ru"

var bundles = map[string]map[string]string{
	"ru": ru,
	"en": en,
}

type languageKey struct{}

func WithLanguage(ctx context.Context, lang string) context.Context {
	if _, ok := bundles[lang]; !ok {
		return ctx
	}
	return context.WithValue(ctx, languageKey{}, lang)
}

func ContextLanguage(ctx context.Context, fallback string) string {
	if lang, ok := ctx.Value(languageKey{}).(string); ok {
		return lang
	}
	return fallback
}

func T(lang, key string, args ...any) string {
	if c, ok := override(lang, key); ok {
		if s, ok := c.render(lang, key, args); ok {
			return s
		}
	}
	tmpl, ok := lookupOK(lang, key)
	if !ok {
		tmpl, ok = lookupOK(Fallback, key)
	}
	if !ok {
		return key
	}
	// Пустое значение — законный текст: необязательные тексты (описание
	// способа оплаты) по умолчанию пусты и просто не показываются.
	if tmpl == "" {
		return ""
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

func lookupOK(lang, key string) (string, bool) {
	if b, ok := bundles[lang]; ok {
		if v, ok := b[key]; ok {
			return v, true
		}
	}
	return "", false
}

func lookup(lang, key string) string {
	if b, ok := bundles[lang]; ok {
		if v, ok := b[key]; ok {
			return v
		}
	}
	return ""
}
