package app

import (
	"context"
	"errors"
	"html"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Свои кнопки главного меню: «Интерфейс → 🔗 Кнопки меню». Админ заводит
// ссылки (канал, инструкция, сайт) и мини-аппы, они встают блоком в главное
// меню пользователя — над стандартными кнопками или под ними.
//
// Callback-данные несут постоянный ID кнопки, а не номер в списке: после
// удаления или перестановки старая карточка в переписке не должна править
// соседнюю кнопку.

const cbMenuButtons = "mbt"

// menuButtonsCfg — копия настроек своих кнопок, снятая под замком.
func (a *App) menuButtonsCfg() model.MenuButtonsConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.MenuButtonsConfig{}
	}
	c := a.botCfg.MenuButtons
	c.Items = append([]model.MenuButton(nil), c.Items...)
	return c
}

// menuButtonInline — кнопка Telegram для своей кнопки; ok=false — адрес
// такой кнопкой быть не может.
//
// Второй рубеж после проверки при вводе: адрес мог попасть в конфиг из
// бэкапа или правкой базы, а одна битая кнопка заставляет Telegram отвергнуть
// всё меню целиком — у всех пользователей сразу.
//
// icons=false — без премиум-иконки: Telegram уже отверг меню с ней.
func menuButtonInline(b model.MenuButton, icons bool) (models.InlineKeyboardButton, bool) {
	text := strings.TrimSpace(b.Text)
	if text == "" {
		return models.InlineKeyboardButton{}, false
	}
	out := models.InlineKeyboardButton{Text: text, Style: menuStyleValue(b.Style)}
	if icons {
		out.IconCustomEmojiID = b.Icon
	}
	if b.IsWebApp() {
		if !validWebAppURL(b.URL) {
			return models.InlineKeyboardButton{}, false
		}
		out.WebApp = &models.WebAppInfo{URL: b.URL}
		return out, true
	}
	if !validButtonURL(b.URL) {
		return models.InlineKeyboardButton{}, false
	}
	out.URL = b.URL
	return out, true
}

// menuStyleValue — цвет для Telegram; незнакомое значение (правка базы)
// не отправляется вовсе: с ним Telegram отверг бы всё меню.
func menuStyleValue(s string) string {
	switch s {
	case model.MenuStylePrimary, model.MenuStyleSuccess, model.MenuStyleDanger:
		return s
	}
	return ""
}

func nextStyle(s string) string {
	switch s {
	case model.MenuStyleDefault:
		return model.MenuStylePrimary
	case model.MenuStylePrimary:
		return model.MenuStyleSuccess
	case model.MenuStyleSuccess:
		return model.MenuStyleDanger
	}
	return model.MenuStyleDefault
}

func menuStyleLabel(lang, s string) string {
	switch s {
	case model.MenuStylePrimary:
		return i18n.T(lang, "mbt.style_primary")
	case model.MenuStyleSuccess:
		return i18n.T(lang, "mbt.style_success")
	case model.MenuStyleDanger:
		return i18n.T(lang, "mbt.style_danger")
	}
	return i18n.T(lang, "mbt.style_default")
}

// stripButtonIcons — та же клавиатура без премиум-иконок; had=false — их
// там и не было.
func stripButtonIcons(rm models.ReplyMarkup) (models.ReplyMarkup, bool) {
	var rows [][]models.InlineKeyboardButton
	switch kb := rm.(type) {
	case models.InlineKeyboardMarkup:
		rows = kb.InlineKeyboard
	case *models.InlineKeyboardMarkup:
		if kb == nil {
			return rm, false
		}
		rows = kb.InlineKeyboard
	default:
		return rm, false
	}
	had := false
	out := make([][]models.InlineKeyboardButton, len(rows))
	for i, r := range rows {
		out[i] = make([]models.InlineKeyboardButton, len(r))
		for j, b := range r {
			if b.IconCustomEmojiID != "" {
				b.IconCustomEmojiID = ""
				had = true
			}
			out[i][j] = b
		}
	}
	if !had {
		return rm, false
	}
	return models.InlineKeyboardMarkup{InlineKeyboard: out}, true
}

// bareIconRows — ряды без премиум-эмодзи: без Premium у владельца бота
// Telegram отвергает с ними весь экран.
func bareIconRows(rows [][]models.InlineKeyboardButton) ([][]models.InlineKeyboardButton, bool) {
	rm, had := stripButtonIcons(models.InlineKeyboardMarkup{InlineKeyboard: rows})
	return rm.(models.InlineKeyboardMarkup).InlineKeyboard, had
}

// isBadRequest — Telegram отверг запрос по содержимому (400), а не сеть или
// лимиты подвели.
func isBadRequest(err error) bool {
	return errors.Is(err, bot.ErrorBadRequest)
}

// noteIconsRejected — меню прошло только без иконок. Дальше шлём без них и
// один раз говорим админу: сам он этого не увидит, в его меню своих кнопок
// нет.
func (a *App) noteIconsRejected(ctx context.Context, err error) {
	if !a.iconsOff.CompareAndSwap(false, true) {
		return
	}
	a.log.Warn("Telegram не принял премиум-иконки кнопок меню, они сняты до перезапуска", "err", err)
	if a.cfg == nil || a.cfg.AdminID == 0 {
		return
	}
	lang := a.botLang()
	a.msg.SendKB(ctx, a.cfg.AdminID, i18n.T(lang, "mbt.icons_dropped"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.menu_buttons"), cbMenuButtons+":open")},
	})
}

// menuButtonRows — ряды своих кнопок для главного меню этого пользователя.
func (a *App) menuButtonRows(ctx context.Context, chatID int64) [][]models.InlineKeyboardButton {
	cfg := a.menuButtonsCfg()
	if len(cfg.Items) == 0 {
		return nil
	}
	// Подписку спрашиваем, только если она что-то решает: это поход в базу.
	hasSub, needSub := false, false
	for _, b := range cfg.Items {
		if !b.Hidden && b.Audience != model.MenuAudienceAll {
			needSub = true
			break
		}
	}
	if needSub {
		hasSub = a.userHasSub(ctx, chatID)
	}
	var rows [][]models.InlineKeyboardButton
	for _, b := range cfg.Items {
		if !b.VisibleTo(hasSub) {
			continue
		}
		ib, ok := menuButtonInline(b, !a.iconsOff.Load())
		if !ok {
			continue
		}
		// «В ряд с предыдущей» цепляется к последней ПОКАЗАННОЙ своей кнопке:
		// скрытая соседка не должна рвать ряд. Слишком тесный ряд разложит
		// fitKeyboard на выходе.
		if b.SameRow && len(rows) > 0 {
			rows[len(rows)-1] = append(rows[len(rows)-1], ib)
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{ib})
	}
	return rows
}

// validWebAppURL — адрес годится для кнопки мини-аппа. Telegram принимает
// web_app только по https; ссылка на t.me — это не страница, а ссылка на
// бота или его мини-апп, и открывать её надо обычной кнопкой-ссылкой.
func validWebAppURL(raw string) bool {
	if !validButtonURL(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return !isTelegramHost(u.Hostname())
}

func isTelegramHost(host string) bool {
	switch strings.ToLower(strings.TrimSuffix(host, ".")) {
	case "t.me", "telegram.me", "telegram.dog", "www.t.me":
		return true
	}
	return false
}

// normalizeMenuButtonURL приводит ввод админа к адресу кнопки этого вида.
// errKey — ключ пояснения, что не так; пусто — адрес принят как norm.
func normalizeMenuButtonURL(kind, raw string) (norm, errKey string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "mbt.bad_url"
	}
	if kind != model.MenuButtonWebApp {
		v, ok := normalizeContactURL(raw)
		if !ok || v == "" {
			return "", "mbt.bad_url"
		}
		return v, ""
	}
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "http://"):
		return "", "mbt.bad_webapp_http"
	case strings.HasPrefix(low, "tg://"), strings.HasPrefix(raw, "@"):
		return "", "mbt.bad_webapp_tg"
	case !strings.HasPrefix(low, "https://"):
		raw = "https://" + raw
	}
	if u, err := url.Parse(raw); err == nil && isTelegramHost(u.Hostname()) {
		return "", "mbt.bad_webapp_tg"
	}
	if !validWebAppURL(raw) {
		return "", "mbt.bad_url"
	}
	return raw, ""
}

// cleanMenuButtonText — подпись кнопки одной строкой; ok=false — пустая или
// длиннее предела.
func cleanMenuButtonText(raw string) (string, bool) {
	t := strings.Join(strings.Fields(raw), " ")
	if t == "" || len([]rune(t)) > model.MenuButtonTextMax {
		return "", false
	}
	return t, true
}

func menuKindLabel(lang, kind string) string {
	if kind == model.MenuButtonWebApp {
		return i18n.T(lang, "mbt.kind_webapp")
	}
	return i18n.T(lang, "mbt.kind_url")
}

func menuAudienceLabel(lang, aud string) string {
	switch aud {
	case model.MenuAudienceSub:
		return i18n.T(lang, "mbt.aud_sub")
	case model.MenuAudienceNoSub:
		return i18n.T(lang, "mbt.aud_nosub")
	}
	return i18n.T(lang, "mbt.aud_all")
}

func nextAudience(aud string) string {
	switch aud {
	case model.MenuAudienceAll:
		return model.MenuAudienceSub
	case model.MenuAudienceSub:
		return model.MenuAudienceNoSub
	}
	return model.MenuAudienceAll
}

// menuButtonListLabel — строка кнопки в списке: номер, вид и приметы.
func menuButtonListLabel(i int, b model.MenuButton) string {
	icon := "🔗"
	if b.IsWebApp() {
		icon = "📲"
	}
	s := strconv.Itoa(i+1) + ". " + icon + " " + b.Text
	if b.SameRow && i > 0 {
		s = "↪ " + s
	}
	if b.Hidden {
		s += " 🙈"
	}
	return s
}

// showMenuButtons — список своих кнопок.
func (a *App) showMenuButtons(ctx context.Context, chatID int64) {
	a.showMenuButtonsNote(ctx, chatID, "")
}

func (a *App) showMenuButtonsNote(ctx context.Context, chatID int64, note string) {
	lang := a.lang(chatID)
	cfg := a.menuButtonsCfg()
	place := i18n.T(lang, "mbt.place_bottom")
	if cfg.Top {
		place = i18n.T(lang, "mbt.place_top")
	}
	body := i18n.T(lang, "mbt.title", len(cfg.Items), model.MenuButtonsMax, place)
	if len(cfg.Items) == 0 {
		body += i18n.T(lang, "mbt.empty")
	} else {
		var sb strings.Builder
		for i, b := range cfg.Items {
			sb.WriteString("\n")
			sb.WriteString(html.EscapeString(menuButtonListLabel(i, b)))
			if b.Audience != model.MenuAudienceAll {
				sb.WriteString(" · " + menuAudienceLabel(lang, b.Audience))
			}
		}
		body += "\n" + sb.String()
	}
	if note != "" {
		body = note + "\n\n" + body
	}
	var rows [][]models.InlineKeyboardButton
	for i, b := range cfg.Items {
		rows = append(rows, []models.InlineKeyboardButton{btn(menuButtonListLabel(i, b), cbMenuButtons+":c:"+b.ID)})
	}
	ctl := []models.InlineKeyboardButton{}
	if len(cfg.Items) < model.MenuButtonsMax {
		ctl = append(ctl, btn(i18n.T(lang, "mbt.btn_add"), cbMenuButtons+":add"))
	}
	ctl = append(ctl, btn(i18n.T(lang, "mbt.btn_place", place), cbMenuButtons+":top"))
	rows = append(rows, ctl, navBack(lang, "menu:iface"))
	a.sendIfaceKB(ctx, chatID, body, rows)
}

// showMenuButtonCard — карточка одной кнопки; confirm — с подтверждением
// удаления.
func (a *App) showMenuButtonCard(ctx context.Context, chatID int64, id string, confirm bool) {
	lang := a.lang(chatID)
	cfg := a.menuButtonsCfg()
	i := cfg.Index(id)
	if i < 0 {
		a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
		return
	}
	b := cfg.Items[i]
	show := i18n.T(lang, "mbt.shown")
	if b.Hidden {
		show = i18n.T(lang, "mbt.hidden")
	}
	row := i18n.T(lang, "mbt.row_own")
	if b.SameRow && i > 0 {
		row = i18n.T(lang, "mbt.row_same")
	}
	icon := i18n.T(lang, "mbt.icon_none")
	if b.Icon != "" {
		icon = i18n.T(lang, "mbt.icon_set")
		if a.iconsOff.Load() {
			icon = i18n.T(lang, "mbt.icon_off")
		}
	}
	body := i18n.T(lang, "mbt.card", i+1, html.EscapeString(b.Text), menuKindLabel(lang, b.Kind),
		html.EscapeString(b.URL), menuAudienceLabel(lang, b.Audience), show, row, icon, menuStyleLabel(lang, b.Style))
	if _, ok := menuButtonInline(b, false); !ok {
		body += i18n.T(lang, "mbt.card_broken")
	}
	kindIcon, kind, _ := strings.Cut(menuKindLabel(lang, b.Kind), " ")
	styleIcon, style, _ := strings.Cut(menuStyleLabel(lang, b.Style), " ")
	p := cbMenuButtons + ":"
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "mbt.btn_text"), p+"t:"+id), btn(i18n.T(lang, "mbt.btn_url"), p+"u:"+id)},
		{btn(i18n.T(lang, "mbt.btn_kind", kindIcon, kind), p+"k:"+id),
			btn(i18n.T(lang, "mbt.btn_aud", menuAudienceLabel(lang, b.Audience)), p+"a:"+id)},
		{btn(i18n.T(lang, "mbt.btn_icon"), p+"i:"+id),
			btn(i18n.T(lang, "mbt.btn_style", styleIcon, style), p+"s:"+id)},
	}
	vis := []models.InlineKeyboardButton{btn(toggleLabel(i18n.T(lang, "mbt.btn_show"), !b.Hidden), p+"h:"+id)}
	if i > 0 {
		vis = append(vis, btn(toggleLabel(i18n.T(lang, "mbt.btn_same_row"), b.SameRow), p+"r:"+id))
	}
	rows = append(rows, vis)
	var move []models.InlineKeyboardButton
	if i > 0 {
		move = append(move, btn(i18n.T(lang, "mbt.btn_up"), p+"up:"+id))
	}
	if i+1 < len(cfg.Items) {
		move = append(move, btn(i18n.T(lang, "mbt.btn_down"), p+"dn:"+id))
	}
	if len(move) > 0 {
		rows = append(rows, move)
	}
	if confirm {
		body += i18n.T(lang, "mbt.del_confirm")
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "mbt.btn_del_ok"), p+"delok:"+id),
			btn(i18n.T(lang, "btn.cancel"), p+"c:"+id),
		})
	} else {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "mbt.btn_del"), p+"del:"+id)})
	}
	rows = append(rows, navBack(lang, p+"open"))
	a.sendIfaceKB(ctx, chatID, body, rows)
}

// editMenuButton меняет кнопку общей операцией. fn вернёт ключ отказа, если
// правка невозможна; found=false — кнопки уже нет. Сбой записи — ключ
// err.storage: молчаливый возврат в карточку читался бы как «сохранено».
func (a *App) editMenuButton(ctx context.Context, id string, fn func(c *model.MenuButtonsConfig, i int) string) (found bool, errKey string) {
	err := a.editMenuButtonCore(ctx, id, func(c *model.MenuButtonsConfig, i int) error {
		if key := fn(c, i); key != "" {
			return menuButtonRefusal{key}
		}
		return nil
	})
	setTelegramAuditError(ctx, err)
	switch {
	case errors.Is(err, errMenuButtonGone):
		return false, ""
	case err == nil:
		return true, ""
	case menuRefusalKey(err) != "":
		return true, menuRefusalKey(err)
	}
	return true, "err.storage"
}

func (a *App) onMenuButtons(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	op, id, _ := strings.Cut(val, ":")
	p := cbMenuButtons + ":"
	switch op {
	case "open", "":
		ui.adminInput, ui.mbtID, ui.mbtDraft = "", "", nil
		a.showMenuButtons(ctx, chatID)
	case "top":
		err := a.editMenuButtonsCfg(ctx, func(c *model.MenuButtonsConfig) error {
			c.Top = !c.Top
			return nil
		})
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "err.storage"))
			return
		}
		a.showMenuButtons(ctx, chatID)
	case "add":
		if len(a.menuButtonsCfg().Items) >= model.MenuButtonsMax {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.full", model.MenuButtonsMax))
			return
		}
		a.sendIfaceKB(ctx, chatID, i18n.T(lang, "mbt.ask_kind"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "mbt.kind_url"), p+"new:"+model.MenuButtonURL),
				btn(i18n.T(lang, "mbt.kind_webapp"), p+"new:"+model.MenuButtonWebApp)},
			navBack(lang, p+"open"),
		})
	case "new":
		kind := model.MenuButtonURL
		if id == model.MenuButtonWebApp {
			kind = model.MenuButtonWebApp
		}
		ui.mbtID = ""
		ui.mbtDraft = &model.MenuButton{Kind: kind}
		ui.adminInput = "mbt_new_text"
		a.askInput(ctx, chatID, i18n.T(lang, "mbt.ask_text", model.MenuButtonTextMax), p+"open")
	case "c":
		a.showMenuButtonCard(ctx, chatID, id, false)
	case "del":
		a.showMenuButtonCard(ctx, chatID, id, true)
	case "delok":
		// Первая кнопка ни к чему не цепляется: флаг «в ряд» с неё снимает
		// общая операция, иначе он сработал бы после следующей перестановки.
		err := a.deleteMenuButtonCore(ctx, id)
		setTelegramAuditError(ctx, err)
		switch {
		case errors.Is(err, errMenuButtonGone):
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
		case err != nil:
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "err.storage"))
		default:
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.deleted"))
		}
	case "i":
		if a.menuButtonsCfg().Index(id) < 0 {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
			return
		}
		ui.mbtDraft = nil
		ui.mbtID = id
		ui.adminInput = "mbt_icon"
		a.askInput(ctx, chatID, i18n.T(lang, "mbt.ask_icon"), p+"c:"+id)
	case "t", "u":
		if a.menuButtonsCfg().Index(id) < 0 {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
			return
		}
		ui.mbtDraft = nil
		ui.mbtID = id
		if op == "t" {
			ui.adminInput = "mbt_text"
			a.askInput(ctx, chatID, i18n.T(lang, "mbt.ask_text", model.MenuButtonTextMax), p+"c:"+id)
			return
		}
		ui.adminInput = "mbt_url"
		a.askInput(ctx, chatID, a.menuURLPrompt(lang, a.menuButtonKind(id)), p+"c:"+id)
	case "k", "a", "s", "h", "r", "up", "dn":
		found, errKey := a.editMenuButton(ctx, id, func(c *model.MenuButtonsConfig, i int) string {
			b := &c.Items[i]
			switch op {
			case "k":
				next := model.MenuButtonWebApp
				if b.IsWebApp() {
					next = model.MenuButtonURL
				}
				if err := setMenuButtonKind(b, next); err != nil {
					return menuRefusalKey(err)
				}
			case "a":
				b.Audience = nextAudience(b.Audience)
			case "s":
				b.Style = nextStyle(b.Style)
			case "h":
				b.Hidden = !b.Hidden
			case "r":
				if i > 0 {
					b.SameRow = !b.SameRow
				}
			case "up", "dn":
				j := i - 1
				if op == "dn" {
					j = i + 1
				}
				if j < 0 || j >= len(c.Items) {
					return ""
				}
				c.Items[i], c.Items[j] = c.Items[j], c.Items[i]
			}
			return ""
		})
		if !found {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
			return
		}
		if errKey != "" {
			a.noticeThen(ctx, chatID, i18n.T(lang, errKey), func() { a.showMenuButtonCard(ctx, chatID, id, false) })
			return
		}
		a.showMenuButtonCard(ctx, chatID, id, false)
	default:
		a.showMenuButtons(ctx, chatID)
	}
}

func (a *App) menuButtonKind(id string) string {
	cfg := a.menuButtonsCfg()
	if i := cfg.Index(id); i >= 0 {
		return cfg.Items[i].Kind
	}
	return model.MenuButtonURL
}

func (a *App) menuURLPrompt(lang, kind string) string {
	if kind == model.MenuButtonWebApp {
		return i18n.T(lang, "mbt.ask_url_webapp")
	}
	return i18n.T(lang, "mbt.ask_url")
}

// applyMenuButtonInput — ответ админа на вопрос о тексте или адресе кнопки.
// Неверный ввод не сбрасывает ожидание: админ просто присылает ещё раз или
// жмёт «Отмена».
func (a *App) applyMenuButtonInput(ctx context.Context, chatID int64, field, raw string) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	back := ui.inputBack
	retry := func(key string) {
		a.askInput(ctx, chatID, i18n.T(lang, key)+"\n\n"+a.menuRetryPrompt(lang, field, ui), back)
	}
	switch field {
	case "mbt_new_text", "mbt_new_url":
		d := ui.mbtDraft
		if d == nil {
			ui.adminInput = ""
			a.showMenuButtons(ctx, chatID)
			return
		}
		if field == "mbt_new_text" {
			t, ok := cleanMenuButtonText(raw)
			if !ok {
				retry("mbt.bad_text")
				return
			}
			d.Text = t
			ui.adminInput = "mbt_new_url"
			a.askInput(ctx, chatID, a.menuURLPrompt(lang, d.Kind), back)
			return
		}
		u, errKey := normalizeMenuButtonURL(d.Kind, raw)
		if errKey != "" {
			retry(errKey)
			return
		}
		d.URL = u
		newID, err := a.addMenuButtonCore(ctx, *d)
		setTelegramAuditError(ctx, err)
		ui.adminInput, ui.mbtDraft = "", nil
		switch {
		case errors.Is(err, errMenuButtonsFull):
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.full", model.MenuButtonsMax))
			return
		case err != nil:
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "err.storage"))
			return
		}
		a.showMenuButtonCard(ctx, chatID, newID, false)
	case "mbt_text", "mbt_url":
		id := ui.mbtID
		var t string
		if field == "mbt_text" {
			var ok bool
			if t, ok = cleanMenuButtonText(raw); !ok {
				retry("mbt.bad_text")
				return
			}
		} else {
			var errKey string
			if t, errKey = normalizeMenuButtonURL(a.menuButtonKind(id), raw); errKey != "" {
				retry(errKey)
				return
			}
		}
		found, errKey := a.editMenuButton(ctx, id, func(c *model.MenuButtonsConfig, i int) string {
			if field == "mbt_text" {
				c.Items[i].Text = t
			} else {
				c.Items[i].URL = t
			}
			return ""
		})
		ui.adminInput, ui.mbtID = "", ""
		if !found {
			a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
			return
		}
		if errKey != "" {
			a.noticeThen(ctx, chatID, i18n.T(lang, errKey), func() { a.showMenuButtonCard(ctx, chatID, id, false) })
			return
		}
		a.showMenuButtonCard(ctx, chatID, id, false)
	}
}

// menuRetryPrompt — тот же вопрос ещё раз, под пояснением ошибки.
func (a *App) menuRetryPrompt(lang, field string, ui *uiState) string {
	switch field {
	case "mbt_new_text", "mbt_text":
		return i18n.T(lang, "mbt.ask_text", model.MenuButtonTextMax)
	case "mbt_new_url":
		if ui.mbtDraft != nil {
			return a.menuURLPrompt(lang, ui.mbtDraft.Kind)
		}
	}
	return a.menuURLPrompt(lang, a.menuButtonKind(ui.mbtID))
}

// customEmojiID — премиум-эмодзи из сообщения; clear — прислали «-».
func customEmojiID(m *models.Message) (id string, clear bool) {
	if t := strings.TrimSpace(m.Text); t == "-" || t == "—" {
		return "", true
	}
	for _, e := range m.Entities {
		if e.Type == models.MessageEntityTypeCustomEmoji && e.CustomEmojiID != "" {
			return e.CustomEmojiID, false
		}
	}
	return "", false
}

// setMenuButtonIcon — ответ на вопрос об иконке: премиум-эмодзи из
// сообщения или «-», чтобы убрать.
//
// Перед сохранением иконка проверяется настоящей отправкой: без Premium у
// владельца Telegram её не примет, а узнать это заранее нечем. Проверочное
// сообщение сразу удаляется.
func (a *App) setMenuButtonIcon(ctx context.Context, chatID int64, m *models.Message) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	id := ui.mbtID
	back := ui.inputBack
	cfg := a.menuButtonsCfg()
	i := cfg.Index(id)
	if i < 0 {
		ui.adminInput, ui.mbtID = "", ""
		a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
		return
	}
	icon, clear := customEmojiID(m)
	if !clear {
		if icon == "" {
			a.askInput(ctx, chatID, i18n.T(lang, "mbt.bad_icon")+"\n\n"+i18n.T(lang, "mbt.ask_icon"), back)
			return
		}
		if !a.probeMenuButtonIcon(ctx, chatID, cfg.Items[i], icon) {
			a.askInput(ctx, chatID, i18n.T(lang, "mbt.icon_rejected")+"\n\n"+i18n.T(lang, "mbt.ask_icon"), back)
			return
		}
	}
	found, errKey := a.editMenuButton(ctx, id, func(c *model.MenuButtonsConfig, i int) string {
		c.Items[i].Icon = icon
		return ""
	})
	ui.adminInput, ui.mbtID = "", ""
	if !found {
		a.showMenuButtonsNote(ctx, chatID, i18n.T(lang, "mbt.gone"))
		return
	}
	if errKey != "" {
		a.noticeThen(ctx, chatID, i18n.T(lang, errKey), func() { a.showMenuButtonCard(ctx, chatID, id, false) })
		return
	}
	a.showMenuButtonCard(ctx, chatID, id, false)
}
