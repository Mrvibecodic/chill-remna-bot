package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
)

// findBtn — кнопка с этим текстом в клавиатуре.
func findBtn(rows [][]models.InlineKeyboardButton, text string) (models.InlineKeyboardButton, bool) {
	for _, r := range rows {
		for _, b := range r {
			if b.Text == text {
				return b, true
			}
		}
	}
	return models.InlineKeyboardButton{}, false
}

// rowOf — номер ряда кнопки с этим текстом; -1 — нет такой.
func rowOf(rows [][]models.InlineKeyboardButton, text string) int {
	for i, r := range rows {
		for _, b := range r {
			if b.Text == text {
				return i
			}
		}
	}
	return -1
}

func userMenu(t *testing.T, a *App, fm *fakeMsg, uid int64) [][]models.InlineKeyboardButton {
	t.Helper()
	a.handleCallback(context.Background(), cb(uid, "menu:home"))
	return fm.lastKB
}

// Полный путь админа: Интерфейс → Кнопки меню → Добавить → вид → текст →
// адрес. Кнопка сохраняется и появляется у пользователя в главном меню.
func TestMenuButtons_AddFlow(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)

	a.handleCallback(ctx, cb(100, "menu:iface"))
	if !hasCB(fm.allCallbackData(), "mbt:open") {
		t.Fatal("в «Интерфейсе» нет входа в кнопки меню")
	}
	a.handleCallback(ctx, cb(100, "mbt:open"))
	a.handleCallback(ctx, cb(100, "mbt:add"))
	a.handleCallback(ctx, cb(100, "mbt:new:url"))
	a.handleMessage(ctx, adminMsg("📣  Наш канал"))
	a.handleMessage(ctx, adminMsg("@mychannel"))

	items := a.botCfg.MenuButtons.Items
	if len(items) != 1 {
		t.Fatalf("кнопок %d, ожидалась одна", len(items))
	}
	b := items[0]
	if b.Text != "📣 Наш канал" || b.URL != "https://t.me/mychannel" || b.Kind != model.MenuButtonURL || b.ID == "" {
		t.Fatalf("сохранено не то: %+v", b)
	}
	if a.getUI(100).adminInput != "" || a.getUI(100).mbtDraft != nil {
		t.Fatal("ожидание ввода не снято после сохранения")
	}
	if !strings.Contains(fm.last(), "https://t.me/mychannel") {
		t.Fatalf("после сохранения ждали карточку кнопки: %q", fm.last())
	}

	const uid int64 = 501
	_ = fs.UpsertUser(ctx, uid)
	got, ok := findBtn(userMenu(t, a, fm, uid), "📣 Наш канал")
	if !ok || got.URL != "https://t.me/mychannel" {
		t.Fatalf("у пользователя нет своей кнопки: %v", kbLabels(fm.lastKB))
	}
}

// Мини-апп: только https и не ссылка Telegram. Ошибка не сбрасывает
// ожидание — админ присылает адрес ещё раз.
func TestMenuButtons_WebAppNeedsHTTPS(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)

	a.handleCallback(ctx, cb(100, "mbt:new:webapp"))
	a.handleMessage(ctx, adminMsg("🚀 Приложение"))
	for _, bad := range []string{"http://app.example.com", "t.me/somebot/app", "@somebot", "не адрес"} {
		a.handleMessage(ctx, adminMsg(bad))
		if len(a.botCfg.MenuButtons.Items) != 0 {
			t.Fatalf("%q принят как адрес мини-аппа", bad)
		}
		if a.getUI(100).adminInput != "mbt_new_url" {
			t.Fatalf("после %q ожидание адреса снято", bad)
		}
	}
	a.handleMessage(ctx, adminMsg("app.example.com/start"))
	items := a.botCfg.MenuButtons.Items
	if len(items) != 1 || items[0].URL != "https://app.example.com/start" || !items[0].IsWebApp() {
		t.Fatalf("мини-апп не сохранён: %+v", items)
	}

	const uid int64 = 502
	_ = fs.UpsertUser(ctx, uid)
	got, ok := findBtn(userMenu(t, a, fm, uid), "🚀 Приложение")
	if !ok || got.WebApp == nil || got.WebApp.URL != "https://app.example.com/start" || got.URL != "" {
		t.Fatalf("кнопка мини-аппа не web_app: %+v", got)
	}
}

// Блок снизу — перед «Группой»; блок сверху — над стандартными кнопками.
func TestMenuButtons_Placement(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)
	a.botCfg.Contact.GroupURL = "https://t.me/group"
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "a1", Text: "Свой", URL: "https://example.com", Kind: model.MenuButtonURL}}
	const uid int64 = 503
	_ = fs.UpsertUser(ctx, uid)

	rows := userMenu(t, a, fm, uid)
	own, buy, grp := rowOf(rows, "Свой"), rowOf(rows, "💳 Купить"), rowOf(rows, "💬 Группа")
	if own < 0 || buy < 0 || grp < 0 {
		t.Fatalf("в меню не хватает кнопок: %v", kbLabels(rows))
	}
	if !(buy < own && own < grp) {
		t.Fatalf("снизу: ждали «Купить» < своя < «Группа», меню %v", kbLabels(rows))
	}

	a.handleCallback(ctx, cb(100, "mbt:top"))
	if !a.botCfg.MenuButtons.Top {
		t.Fatal("переключатель места не сработал")
	}
	rows = userMenu(t, a, fm, uid)
	if rowOf(rows, "Свой") != 0 {
		t.Fatalf("сверху: своя кнопка должна быть первой, меню %v", kbLabels(rows))
	}
}

// «Кому», «Показ» и «В ряд» решают, что и как видит пользователь; битый
// адрес из конфига не роняет меню, а просто не показывается.
func TestMenuButtons_VisibilityAndRows(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{
		{ID: "s1", Text: "Подписчикам", URL: "https://example.com/a", Audience: model.MenuAudienceSub},
		{ID: "n1", Text: "Новичкам", URL: "https://example.com/b", Audience: model.MenuAudienceNoSub},
		{ID: "h1", Text: "Скрытая", URL: "https://example.com/c", Hidden: true},
		{ID: "x1", Text: "Слева", URL: "https://example.com/d"},
		{ID: "x2", Text: "Справа", URL: "https://example.com/e", SameRow: true},
		{ID: "b1", Text: "Битая", URL: "пишите в личку"},
		{ID: "w1", Text: "Не https", URL: "http://example.com", Kind: model.MenuButtonWebApp},
	}
	const uid int64 = 504
	_ = fs.UpsertUser(ctx, uid)

	rows := userMenu(t, a, fm, uid)
	for _, absent := range []string{"Подписчикам", "Скрытая", "Битая", "Не https"} {
		if rowOf(rows, absent) >= 0 {
			t.Fatalf("без подписки «%s» видна: %v", absent, kbLabels(rows))
		}
	}
	if rowOf(rows, "Новичкам") < 0 {
		t.Fatalf("без подписки не видна кнопка «без подписки»: %v", kbLabels(rows))
	}
	if l, r := rowOf(rows, "Слева"), rowOf(rows, "Справа"); l < 0 || l != r {
		t.Fatalf("«В ряд» не собрал кнопки в один ряд: %v", kbLabels(rows))
	}

	a.subMu.Lock()
	a.subCache = map[int64]subCacheEntry{uid: {has: true, expireAt: time.Now().Add(time.Hour)}}
	a.subMu.Unlock()
	rows = userMenu(t, a, fm, uid)
	if rowOf(rows, "Подписчикам") < 0 || rowOf(rows, "Новичкам") >= 0 {
		t.Fatalf("с подпиской показ по «Кому» неверен: %v", kbLabels(rows))
	}
}

// Карточка: смена вида требует https, перестановка снимает «в ряд» с первой,
// удаление — с подтверждением; старая карточка удалённой кнопки ничего не
// правит.
func TestMenuButtons_CardActions(t *testing.T) {
	ctx := context.Background()
	a, fm, _ := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{
		{ID: "aa", Text: "Канал", URL: "https://t.me/ch", Kind: model.MenuButtonURL},
		{ID: "bb", Text: "Сайт", URL: "https://example.com", Kind: model.MenuButtonURL, SameRow: true},
	}

	a.handleCallback(ctx, cb(100, "mbt:k:aa"))
	if a.botCfg.MenuButtons.Items[0].IsWebApp() {
		t.Fatal("ссылка t.me стала мини-аппом")
	}
	a.handleCallback(ctx, cb(100, "mbt:k:bb"))
	if !a.botCfg.MenuButtons.Items[1].IsWebApp() {
		t.Fatal("https-адрес не переключился в мини-апп")
	}

	a.handleCallback(ctx, cb(100, "mbt:a:aa"))
	if a.botCfg.MenuButtons.Items[0].Audience != model.MenuAudienceSub {
		t.Fatalf("«Кому» не сменилось: %q", a.botCfg.MenuButtons.Items[0].Audience)
	}

	a.handleCallback(ctx, cb(100, "mbt:up:bb"))
	it := a.botCfg.MenuButtons.Items
	if it[0].ID != "bb" || it[0].SameRow {
		t.Fatalf("после «Выше» первая кнопка не та или осталась «в ряд»: %+v", it)
	}

	a.handleCallback(ctx, cb(100, "mbt:t:aa"))
	a.handleMessage(ctx, adminMsg(strings.Repeat("д", model.MenuButtonTextMax+1)))
	if a.botCfg.MenuButtons.Items[1].Text != "Канал" || a.getUI(100).adminInput != "mbt_text" {
		t.Fatal("слишком длинный текст принят или ожидание снято")
	}
	a.handleMessage(ctx, adminMsg("Новости"))
	if a.botCfg.MenuButtons.Items[1].Text != "Новости" {
		t.Fatalf("текст не сменился: %+v", a.botCfg.MenuButtons.Items[1])
	}

	a.handleCallback(ctx, cb(100, "mbt:del:aa"))
	if len(a.botCfg.MenuButtons.Items) != 2 || !hasCB(fm.allCallbackData(), "mbt:delok:aa") {
		t.Fatal("удаление без подтверждения")
	}
	a.handleCallback(ctx, cb(100, "mbt:delok:aa"))
	if len(a.botCfg.MenuButtons.Items) != 1 || a.botCfg.MenuButtons.Items[0].ID != "bb" {
		t.Fatalf("удалена не та кнопка: %+v", a.botCfg.MenuButtons.Items)
	}

	before := a.botCfg.MenuButtons.Items[0]
	a.handleCallback(ctx, cb(100, "mbt:h:aa"))
	if a.botCfg.MenuButtons.Items[0] != before {
		t.Fatal("кнопка из старой карточки правит соседнюю")
	}
}

// Пользователь не попадает в админку кнопок.
func TestMenuButtons_UserCannotEdit(t *testing.T) {
	ctx := context.Background()
	a, _, _ := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch"}}
	a.handleCallback(ctx, cb(777, "mbt:delok:aa"))
	a.handleCallback(ctx, cb(777, "mbt:top"))
	if len(a.botCfg.MenuButtons.Items) != 1 || a.botCfg.MenuButtons.Top {
		t.Fatal("пользователь поменял кнопки меню")
	}
}

// Отмена ввода возвращает в раздел и забывает черновик.
func TestMenuButtons_CancelDraft(t *testing.T) {
	ctx := context.Background()
	a, fm, _ := newTextsApp(t)
	a.handleCallback(ctx, cb(100, "mbt:new:url"))
	a.handleMessage(ctx, adminMsg("Канал"))
	a.handleCallback(ctx, cb(100, "inp:cancel"))
	ui := a.getUI(100)
	if ui.adminInput != "" || ui.mbtDraft != nil {
		t.Fatal("отмена не сняла ожидание или черновик")
	}
	if len(a.botCfg.MenuButtons.Items) != 0 {
		t.Fatal("после отмены кнопка сохранилась")
	}
	if !hasCB(fm.allCallbackData(), "mbt:add") {
		t.Fatal("отмена не вернула в список кнопок")
	}
}

func TestNormalizeMenuButtons(t *testing.T) {
	c := &model.BotConfig{MenuButtons: model.MenuButtonsConfig{Items: []model.MenuButton{
		{Text: "а", URL: "https://a.example", SameRow: true, Kind: "что-то", Audience: "кто-то", Style: "purple"},
		{ID: "dup", Text: "б", URL: "https://b.example"},
		{ID: "dup", Text: "в", URL: "https://c.example", Kind: model.MenuButtonWebApp},
	}}}
	c.NormalizeMenuButtons()
	it := c.MenuButtons.Items
	if it[0].ID == "" || it[0].SameRow || it[0].Kind != model.MenuButtonURL || it[0].Audience != model.MenuAudienceAll || it[0].Style != "" {
		t.Fatalf("первая кнопка не починена: %+v", it[0])
	}
	if it[1].ID == it[2].ID {
		t.Fatal("повтор ID остался")
	}
	if !it[2].IsWebApp() {
		t.Fatal("вид мини-аппа потерян")
	}
}

func TestNormalizeMenuButtonURL(t *testing.T) {
	cases := []struct{ kind, in, want string }{
		{model.MenuButtonURL, "@chan", "https://t.me/chan"},
		{model.MenuButtonURL, "t.me/chan", "https://t.me/chan"},
		{model.MenuButtonURL, "example.com/help", "https://example.com/help"},
		{model.MenuButtonURL, "tg://resolve?domain=x", "tg://resolve?domain=x"},
		{model.MenuButtonURL, "пишите в личку", ""},
		{model.MenuButtonURL, "", ""},
		{model.MenuButtonWebApp, "https://app.example.com", "https://app.example.com"},
		{model.MenuButtonWebApp, "app.example.com", "https://app.example.com"},
		{model.MenuButtonWebApp, "http://app.example.com", ""},
		{model.MenuButtonWebApp, "https://t.me/bot/app", ""},
		{model.MenuButtonWebApp, "tg://resolve?domain=x", ""},
		{model.MenuButtonWebApp, "https://app\u200b.example.com", ""},
	}
	for _, c := range cases {
		got, errKey := normalizeMenuButtonURL(c.kind, c.in)
		if c.want == "" {
			if errKey == "" {
				t.Fatalf("%s %q принят как %q", c.kind, c.in, got)
			}
			continue
		}
		if errKey != "" || got != c.want {
			t.Fatalf("%s %q -> %q (%s), ждали %q", c.kind, c.in, got, errKey, c.want)
		}
	}
}

func premiumMsg(text, emojiID string) *models.Message {
	return adminMsg(text, models.MessageEntity{Type: models.MessageEntityTypeCustomEmoji, Offset: 0, Length: 2, CustomEmojiID: emojiID})
}

// Иконка — премиум-эмодзи из сообщения, проверенное отправкой; цвет —
// по кругу. Оба доходят до кнопки в меню пользователя.
func TestMenuButtons_IconAndStyle(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch", Kind: model.MenuButtonURL}}

	a.handleCallback(ctx, cb(100, "mbt:i:aa"))
	if a.getUI(100).adminInput != "mbt_icon" {
		t.Fatal("ожидание иконки не взведено")
	}
	a.handleMessage(ctx, adminMsg("🔥"))
	if a.botCfg.MenuButtons.Items[0].Icon != "" || a.getUI(100).adminInput != "mbt_icon" {
		t.Fatal("обычный эмодзи принят как иконка или ожидание снято")
	}
	deleted := len(fm.deleted)
	a.handleMessage(ctx, premiumMsg("🔥", "5368324170671202286"))
	if got := a.botCfg.MenuButtons.Items[0].Icon; got != "5368324170671202286" {
		t.Fatalf("иконка не сохранена: %q", got)
	}
	if a.getUI(100).adminInput != "" {
		t.Fatal("ожидание иконки не снято")
	}
	// Удалены сообщение админа и проверочное сообщение с кнопкой.
	if len(fm.deleted)-deleted < 2 {
		t.Fatalf("проверочное сообщение не удалено: удалено %d", len(fm.deleted)-deleted)
	}

	a.handleCallback(ctx, cb(100, "mbt:s:aa"))
	if a.botCfg.MenuButtons.Items[0].Style != model.MenuStylePrimary {
		t.Fatalf("цвет не сменился: %q", a.botCfg.MenuButtons.Items[0].Style)
	}

	const uid int64 = 505
	_ = fs.UpsertUser(ctx, uid)
	got, ok := findBtn(userMenu(t, a, fm, uid), "Канал")
	if !ok || got.IconCustomEmojiID != "5368324170671202286" || got.Style != "primary" {
		t.Fatalf("иконка или цвет не дошли до кнопки: %+v", got)
	}

	a.handleCallback(ctx, cb(100, "mbt:i:aa"))
	a.handleMessage(ctx, adminMsg("-"))
	if a.botCfg.MenuButtons.Items[0].Icon != "" {
		t.Fatal("«-» не убрал иконку")
	}
}

// Без Premium у владельца Telegram не принимает иконку: при вводе она не
// сохраняется, ожидание остаётся.
func TestMenuButtons_IconRejectedOnInput(t *testing.T) {
	ctx := context.Background()
	a, fm, _ := newTextsApp(t)
	fm.failIcons = true
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch"}}
	a.handleCallback(ctx, cb(100, "mbt:i:aa"))
	a.handleMessage(ctx, premiumMsg("🔥", "123"))
	if a.botCfg.MenuButtons.Items[0].Icon != "" {
		t.Fatal("отвергнутая Telegram иконка сохранена")
	}
	if a.getUI(100).adminInput != "mbt_icon" {
		t.Fatal("после отказа ожидание иконки снято")
	}
}

// Premium кончился после настройки: меню уходит без иконок, админ узнаёт об
// этом один раз, дальнейшие меню идут сразу без иконок.
func TestMenuButtons_IconsDroppedAtRuntime(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch", Icon: "123"}}
	fm.failIcons = true
	const uid int64 = 506
	_ = fs.UpsertUser(ctx, uid)

	userMenu(t, a, fm, uid)
	if !hasCB(fm.urls, "https://t.me/ch") {
		t.Fatal("первое меню со своей кнопкой не дошло")
	}
	if !a.iconsOff.Load() {
		t.Fatal("иконки не сняты после отказа")
	}
	if n := strings.Count(fm.joined(), "перестал принимать"); n != 1 {
		t.Fatalf("админ предупреждён %d раз, ждали один", n)
	}
	got, ok := findBtn(userMenu(t, a, fm, uid), "Канал")
	if !ok || got.IconCustomEmojiID != "" {
		t.Fatalf("второе меню не ушло без иконок: %+v, %v", got, kbLabels(fm.lastKB))
	}
	if strings.Count(fm.joined(), "перестал принимать") != 1 {
		t.Fatal("предупреждение повторилось")
	}
}

// Отказ не по содержимому (сеть, лимиты) иконки не снимает.
func TestMenuButtons_IconsKeptOnOtherErrors(t *testing.T) {
	ctx := context.Background()
	a, fm, fs := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch", Icon: "123"}}
	fm.failAllBanners = true
	const uid int64 = 507
	_ = fs.UpsertUser(ctx, uid)
	userMenu(t, a, fm, uid)
	if a.iconsOff.Load() {
		t.Fatal("иконки сняты из-за ошибки, не связанной с ними")
	}
}

func TestStripButtonIcons(t *testing.T) {
	rm := models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: "a", URL: "https://a.example", IconCustomEmojiID: "1", Style: "success"}},
	}}
	out, had := stripButtonIcons(rm)
	kb := out.(models.InlineKeyboardMarkup).InlineKeyboard
	if !had || kb[0][0].IconCustomEmojiID != "" || kb[0][0].Style != "success" {
		t.Fatalf("иконка не снята или задет цвет: %+v", kb)
	}
	if rm.InlineKeyboard[0][0].IconCustomEmojiID != "1" {
		t.Fatal("исходная клавиатура испорчена")
	}
	if _, had := stripButtonIcons(out); had {
		t.Fatal("иконки найдены там, где их нет")
	}
}

// Уход на главную снимает брошенное ожидание иконки.
func TestMenuButtons_HomeDropsInput(t *testing.T) {
	ctx := context.Background()
	a, _, _ := newTextsApp(t)
	a.botCfg.MenuButtons.Items = []model.MenuButton{{ID: "aa", Text: "Канал", URL: "https://t.me/ch"}}
	a.handleCallback(ctx, cb(100, "mbt:i:aa"))
	a.handleCallback(ctx, cb(100, "menu:home"))
	if ui := a.getUI(100); ui.adminInput != "" || ui.mbtID != "" {
		t.Fatal("ожидание иконки пережило уход на главную")
	}
}
