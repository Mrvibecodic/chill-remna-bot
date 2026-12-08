package app

import "remnabot/internal/web"

// Сборка падает, если App перестал реализовывать какой-либо метод веб-кабинета.
var _ web.AdminCabinet = (*App)(nil)
