package model

import "strings"

// SecretHint — последние 4 символа сохранённого токена или ключа: по ним
// видно, какой из них сейчас задан. Короткие значения (меньше 20 символов)
// не раскрываются вовсе — там 4 символа заметно облегчили бы подбор; пароли
// подсказку не получают совсем.
func SecretHint(v string) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) < 20 {
		return ""
	}
	return string(r[len(r)-4:])
}
