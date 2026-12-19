package model

import "errors"

// ErrTextsLanguageChanged — язык бота сменился после того, как редактор
// текстов показал их администратору; правка не применяется.
var ErrTextsLanguageChanged = errors.New("bot language changed")
