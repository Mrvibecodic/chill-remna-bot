package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Экспорт и импорт тарифа JSON-файлом: бэкап, клонирование между ботами и
// массовое заполнение списка допущенных.
//
// Формат намеренно самоописан (format + version): файл живёт дольше кода, и
// файл из более новой версии бота должен отклоняться внятным сообщением, а не
// молча терять поля.

const (
	planFileFormat = "remnabot-plan"
	// planFileVersion — новейшая версия файла, которую этот бот читает. Файл
	// без своих условий доп-подписки пишется версией 1: его читают и прежние
	// версии бота.
	planFileVersion       = 3
	planFileVersionBase   = 1
	planFileVersionAddSub = 2
	// planImportMaxBytes — предел размера файла импорта. Тариф с большим
	// списком допущенных занимает десятки килобайт; мегабайты — это не тариф.
	planImportMaxBytes = 256 << 10
	// planImportMaxAccess — предел записей списка в файле: применение идёт под
	// замком тарифов, и безразмерный список тормозил бы продажи на время
	// импорта.
	planImportMaxAccess = 5000
)

type planFile struct {
	Format  string           `json:"format"`
	Version int              `json:"version"`
	Plan    planFilePlan     `json:"plan"`
	Access  []planFileAccess `json:"access,omitempty"`
}

type planFilePlan struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Icon         string `json:"icon,omitempty"`
	Availability string `json:"availability,omitempty"`
	AddSub       string `json:"addsub,omitempty"`
	AddSubName   string `json:"addsub_name,omitempty"`
	AddSubDesc   string `json:"addsub_desc,omitempty"`
	// Свои трафик и сквады доп-подписки; нет поля — как в общих. Пишутся
	// только заданные: файл без них читает и предыдущая версия бота.
	AddSubTrafficGB *int                 `json:"addsub_traffic_gb,omitempty"`
	AddSubSquads    []string             `json:"addsub_squads,omitempty"`
	TrafficGB       int                  `json:"traffic_gb,omitempty"`
	DeviceLimit     int                  `json:"device_limit,omitempty"`
	Strategy        string               `json:"strategy,omitempty"`
	IntSquads       []string             `json:"int_squads,omitempty"`
	ExtSquad        string               `json:"ext_squad,omitempty"`
	Currency        string               `json:"currency,omitempty"`
	Durations       []model.PlanDuration `json:"durations,omitempty"`
	Kind            string               `json:"kind,omitempty"`
	Traffic         *model.PlanTraffic   `json:"traffic,omitempty"`
}

type planFileAccess struct {
	TelegramID int64  `json:"telegram_id,omitempty"`
	Email      string `json:"email,omitempty"`
}

type telegramPlanImport struct {
	plan     *model.Plan
	access   []model.PlanAccess
	expected []byte
	nonce    string
}

var errPlanImportChanged = errors.New("target changed since preview")

// exportPlan отправляет тариф файлом: pln:exp:<код>.
func (a *App) exportPlan(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	data, p, err := a.planExportData(ctx, code)
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	a.msg.SendDocument(ctx, chatID, "plan_"+p.Code+".json", data, i18n.T(lang, "plans.export_caption", planTitle(lang, p)))
}

func (a *App) planExportData(ctx context.Context, code string) ([]byte, *model.Plan, error) {
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		return nil, nil, planGoneOr(err)
	}
	access, aerr := a.planAccessList(ctx, code)
	if aerr != nil {
		return nil, nil, aerr
	}
	f := planFile{
		Format:  planFileFormat,
		Version: planFileVersionBase,
		Plan: planFilePlan{
			Code: p.Code, Name: p.Name, Description: p.Description, Icon: p.Icon,
			Availability: p.Availability,
			AddSub:       p.AddSub, AddSubName: p.AddSubName, AddSubDesc: p.AddSubDesc,
			AddSubTrafficGB: p.AddSubTrafficGB, AddSubSquads: p.AddSubSquads,
			TrafficGB: p.TrafficGB, DeviceLimit: p.DeviceLimit,
			Strategy: p.Strategy, IntSquads: p.IntSquads, ExtSquad: p.ExtSquad,
			Currency: p.Currency, Durations: p.Durations,
		},
	}
	if p.AddSubTrafficGB != nil || len(p.AddSubSquads) > 0 {
		f.Version = planFileVersionAddSub
	}
	if p.IsTraffic() {
		f.Version = planFileVersion
		f.Plan.Kind, f.Plan.Traffic, f.Plan.Durations = p.Kind, p.Traffic, nil
	}
	for _, e := range access {
		f.Access = append(f.Access, planFileAccess{TelegramID: e.TelegramID, Email: e.Email})
	}
	data, jerr := json.MarshalIndent(&f, "", "  ")
	if jerr != nil {
		return nil, nil, jerr
	}
	return data, p, nil
}

// askPlanImport — экран «пришлите файл»: pln:imp.
func (a *App) askPlanImport(ctx context.Context, chatID int64) {
	ui := a.getUI(chatID)
	ui.awaitPlanImport = true
	// Взаимоисключение с ожиданием дампа remnashop: два взведённых ожидания
	// файла — это чей-то файл не в том разборе.
	ui.awaitRSDump = false
	ui.awaitBackup = false
	ui.awaitBlocklist = false
	lang := a.lang(chatID)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_ask"),
		[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
}

// errPlanFile — файл не является тарифом этого формата.
var errPlanFile = errors.New("файл не разобран")

// parsePlanFile разбирает и проверяет файл тарифа. Возвращает готовый к записи
// тариф (без Order/Enabled/FromConfig — их решает применение) и список
// допущенных.
func parsePlanFile(data []byte) (*model.Plan, []model.PlanAccess, error) {
	// Версия проверяется до строгого разбора: файл более новой версии с
	// незнакомыми полями иначе отклонялся бы невнятным «unknown field».
	var head struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(data, &head); err == nil && head.Format == planFileFormat && head.Version > planFileVersion {
		return nil, nil, fmt.Errorf("%w: файл из более новой версии бота (version=%d)", errPlanFile, head.Version)
	}
	var f planFile
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errPlanFile, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, nil, fmt.Errorf("%w: лишние данные", errPlanFile)
	}
	if f.Format != planFileFormat {
		return nil, nil, fmt.Errorf("%w: это не файл тарифа", errPlanFile)
	}
	if f.Version > planFileVersion {
		return nil, nil, fmt.Errorf("%w: файл из более новой версии бота (version=%d)", errPlanFile, f.Version)
	}
	p := &model.Plan{
		Code: strings.TrimSpace(f.Plan.Code), Name: strings.TrimSpace(f.Plan.Name),
		Description: f.Plan.Description, Icon: strings.TrimSpace(f.Plan.Icon),
		Availability: f.Plan.Availability,
		AddSub:       f.Plan.AddSub, AddSubName: strings.TrimSpace(f.Plan.AddSubName), AddSubDesc: f.Plan.AddSubDesc,
		AddSubTrafficGB: f.Plan.AddSubTrafficGB, AddSubSquads: f.Plan.AddSubSquads,
		TrafficGB:   f.Plan.TrafficGB,
		DeviceLimit: f.Plan.DeviceLimit, Strategy: f.Plan.Strategy,
		IntSquads: f.Plan.IntSquads, ExtSquad: f.Plan.ExtSquad,
		Currency: f.Plan.Currency, Durations: f.Plan.Durations,
		Kind: f.Plan.Kind, Traffic: f.Plan.Traffic,
	}
	if !model.ValidPlanCode(p.Code) {
		return nil, nil, fmt.Errorf("%w: недопустимый код тарифа %q", errPlanFile, p.Code)
	}
	if p.AddSubTrafficGB != nil && (*p.AddSubTrafficGB < 0 || *p.AddSubTrafficGB > addSubMaxGB) {
		return nil, nil, fmt.Errorf("%w: трафик доп-подписки вне 0…%d GB", errPlanFile, addSubMaxGB)
	}
	if n := len([]rune(p.AddSubName)); n > planNameMaxLen {
		return nil, nil, fmt.Errorf("%w: название опции длиннее %d символов", errPlanFile, planNameMaxLen)
	}
	if n := len([]rune(p.AddSubDesc)); n > planDescMaxLen {
		return nil, nil, fmt.Errorf("%w: описание опции длиннее %d символов", errPlanFile, planDescMaxLen)
	}
	if p.Name == "" {
		return nil, nil, fmt.Errorf("%w: у тарифа нет имени", errPlanFile)
	}
	if n := len([]rune(p.Name)); n > planNameMaxLen {
		return nil, nil, fmt.Errorf("%w: имя длиннее %d символов", errPlanFile, planNameMaxLen)
	}
	if n := len([]rune(p.Description)); n > planDescMaxLen {
		return nil, nil, fmt.Errorf("%w: описание длиннее %d символов", errPlanFile, planDescMaxLen)
	}
	if n := len([]rune(p.Icon)); n > planIconMaxLen {
		return nil, nil, fmt.Errorf("%w: значок длиннее %d символов", errPlanFile, planIconMaxLen)
	}
	if err := checkPlanFileKind(p); err != nil {
		return nil, nil, err
	}
	seen := map[int]bool{}
	for i := range p.Durations {
		d := &p.Durations[i]
		if d.Months <= 0 && d.Days <= 0 {
			return nil, nil, fmt.Errorf("%w: длительность без срока", errPlanFile)
		}
		if d.Months > 0 {
			if seen[d.Months] {
				return nil, nil, fmt.Errorf("%w: длительность %d мес повторяется", errPlanFile, d.Months)
			}
			seen[d.Months] = true
		}
		if d.Stars < 0 {
			return nil, nil, fmt.Errorf("%w: отрицательная цена в звёздах", errPlanFile)
		}
		// Цены — числа, как и при вводе с экранов (setPlanPrice): импорт не
		// должен быть обходом валидации — тариф с ценой «9 900» или «abc»
		// висел бы в витрине, но не продавался.
		for _, pv := range []*string{&d.Base, &d.P2P, &d.YooKassa} {
			*pv = normPriceStr(strings.TrimSpace(*pv))
			if *pv == "" {
				continue
			}
			if k, ok := rubToKopecks(*pv); !ok || k <= 0 {
				return nil, nil, fmt.Errorf("%w: цена %q не разобрана как число", errPlanFile, *pv)
			}
		}
	}
	p.Normalize()

	if len(f.Access) > planImportMaxAccess {
		return nil, nil, fmt.Errorf("%w: список допущенных длиннее %d записей", errPlanFile, planImportMaxAccess)
	}
	var access []model.PlanAccess
	for _, e := range f.Access {
		email := model.NormalizeEmail(e.Email)
		if (e.TelegramID == 0) == (email == "") {
			// Запись без адресата или с двумя сразу — файл правили руками.
			return nil, nil, fmt.Errorf("%w: запись списка допущенных должна содержать либо telegram_id, либо email", errPlanFile)
		}
		access = append(access, model.PlanAccess{PlanCode: p.Code, TelegramID: e.TelegramID, Email: email})
	}
	return p, access, nil
}

var errPlanImportKind = errors.New("вид тарифа в файле не совпадает")

func checkPlanFileKind(p *model.Plan) error {
	switch p.Kind {
	case "":
		if p.Traffic != nil {
			return fmt.Errorf("%w: условия трафика у срочного тарифа", errPlanFile)
		}
		return nil
	case model.PlanKindTraffic:
	default:
		return fmt.Errorf("%w: неизвестный вид тарифа %q", errPlanFile, p.Kind)
	}
	if p.Code == model.PlanCodeBase {
		return fmt.Errorf("%w: «Базовый» не может быть трафик-тарифом", errPlanFile)
	}
	if len(p.Durations) > 0 {
		return fmt.Errorf("%w: у трафик-тарифа не бывает сроков", errPlanFile)
	}
	if p.TrafficGB < 0 || p.TrafficGB > model.PlanTrafficMaxGB {
		return fmt.Errorf("%w: трафик тарифа вне 0…%d GB", errPlanFile, model.PlanTrafficMaxGB)
	}
	t := p.Traffic
	if t == nil {
		return nil
	}
	price, err := parsePlanPrice(t.Price)
	if err != nil {
		return fmt.Errorf("%w: цена %q не разобрана как число", errPlanFile, t.Price)
	}
	t.Price = price
	if t.Stars < 0 {
		return fmt.Errorf("%w: отрицательная цена в звёздах", errPlanFile)
	}
	if t.AddSubStrategy != "" && !model.ValidStrategy(t.AddSubStrategy) {
		return fmt.Errorf("%w: неизвестный сброс доп-подписки %q", errPlanFile, t.AddSubStrategy)
	}
	if t.RefGB < 0 || t.RefGB > model.PlanTrafficMaxGB {
		return fmt.Errorf("%w: реферальный бонус вне 0…%d GB", errPlanFile, model.PlanTrafficMaxGB)
	}
	if t.RefTo != "" && !model.ValidRefTo(t.RefTo) {
		return fmt.Errorf("%w: неизвестный получатель реферального бонуса %q", errPlanFile, t.RefTo)
	}
	if len(t.Packs) > model.PlanPacksMax {
		return fmt.Errorf("%w: пакетов больше %d", errPlanFile, model.PlanPacksMax)
	}
	ids := map[string]bool{}
	for i := range t.Packs {
		pk := &t.Packs[i]
		if !model.ValidPackID(pk.ID) || ids[pk.ID] {
			return fmt.Errorf("%w: пакет с неверным или повторным ID %q", errPlanFile, pk.ID)
		}
		ids[pk.ID] = true
		if pk.GB <= 0 || pk.GB > model.PlanTrafficMaxGB {
			return fmt.Errorf("%w: объём пакета вне 1…%d GB", errPlanFile, model.PlanTrafficMaxGB)
		}
		price, err := parsePlanPrice(pk.Price)
		if err != nil {
			return fmt.Errorf("%w: цена пакета %q не разобрана как число", errPlanFile, pk.Price)
		}
		pk.Price = price
		if pk.Stars < 0 || !packSells(pk) {
			return fmt.Errorf("%w: у пакета + %d GB нет цены", errPlanFile, pk.GB)
		}
	}
	return nil
}

// handlePlanImportDoc принимает файл тарифа, показывает предпросмотр и ждёт
// подтверждения.
func (a *App) handlePlanImportDoc(ctx context.Context, m *models.Message) {
	chatID := m.Chat.ID
	lang := a.lang(chatID)
	if m.Document.FileSize > planImportMaxBytes {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_too_big"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	data, err := a.msg.Download(ctx, m.Document.FileID)
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_bad", escapeName(err.Error())),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	p, access, perr := parsePlanFile(data)
	if perr != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_bad", escapeName(perr.Error())),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	existing, expected, err := a.planImportTarget(ctx, p)
	if errors.Is(err, errPlanImportKind) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_kind"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "err.storage"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	nonce := hex.EncodeToString(random[:])
	a.getUI(chatID).planImport = &telegramPlanImport{p, access, expected, nonce}

	kind := i18n.T(lang, "plans.import_new")
	if existing != nil {
		kind = i18n.T(lang, "plans.import_overwrite", planTitleHTML(lang, existing))
	}
	if p.Code == model.PlanCodeBase {
		// Импорт «Базового» — это ещё и разворот синхронизации: файл станет
		// истиной, зеркало перепишет сетку цен в конфиге.
		kind += "\n\n" + i18n.T(lang, "plans.import_base_warn")
	}
	terms := i18n.T(lang, "plans.durations_short", planDurationsOnSale(p))
	if p.IsTraffic() {
		terms = i18n.T(lang, "plans.traffic_short", len(trafficTerms(p).Packs))
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_preview",
		planTitleHTML(lang, p), p.Code, availModeName(lang, p.Availability),
		terms, len(access), kind),
		[][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "plans.btn_import_yes"), "pln:impok:"+nonce)},
			navBack(lang, "pln:list"),
		})
}

// applyPlanImport — подтверждение импорта: pln:impok:<nonce>.
//
// Новый тариф создаётся ВЫКЛЮЧЕННЫМ и встаёт в конец списка (как createPlan) —
// безопасный дефолт. При перезаписи существующего сохраняются его включённость,
// порядок и время создания: файл описывает условия, а не место в витрине.
// Список допущенных заменяется списком из файла целиком.
func (a *App) applyPlanImport(ctx context.Context, chatID int64, nonce string) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	draft := ui.planImport
	if draft == nil || draft.nonce != nonce {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_changed"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	ui.planImport = nil
	p := draft.plan
	err := a.applyPlanImportChecked(ctx, p, draft.access, draft.expected)
	if errors.Is(err, model.ErrPlanChangePartial) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_partial"),
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "plans.btn_open_imported"), "pln:open:"+p.Code)},
				navBack(lang, "pln:list"),
			})
		return
	}
	setTelegramAuditError(ctx, err)
	if errors.Is(err, errPlanImportChanged) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_changed"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	if errors.Is(err, errPlanImportKind) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_kind"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	if err != nil {
		a.planEditFailed(ctx, chatID, p.Code, err)
		return
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.import_done", planTitleHTML(lang, p)),
		[][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "plans.btn_open_imported"), "pln:open:"+p.Code)},
			navBack(lang, "pln:list"),
		})
}

func (a *App) applyPlanImportChecked(ctx context.Context, p *model.Plan, access []model.PlanAccess, expected []byte) error {
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	err := func() error {
		a.plansMu.Lock()
		defer a.plansMu.Unlock()
		existing, err := a.planByCode(ctx, p.Code)
		if err != nil {
			return err
		}
		if expected != nil {
			actual, err := a.planImportState(ctx, p.Code, existing)
			if err != nil {
				return err
			}
			if !bytes.Equal(actual, expected) {
				return errPlanImportChanged
			}
		}
		if existing != nil && existing.Kind != p.Kind {
			return errPlanImportKind
		}
		if existing != nil {
			p.Enabled = existing.Enabled
			p.Order = existing.Order
			// Ключ ссылки в файл не пишется (это секрет, а не условия тарифа):
			// импорт поверх тарифа разосланную ссылку не ломает.
			p.LinkKey = existing.LinkKey
			p.CreatedAt = existing.CreatedAt
		} else {
			p.Enabled = false
			order, oerr := a.nextPlanOrder(ctx)
			if oerr != nil {
				return oerr
			}
			p.Order = order
		}
		// Импортированный тариф ведёт себя как правленный редактором. Для
		// «Базового» это означает разворот синхронизации: файл — истина,
		// зеркало перепишет сетку в конфиге (syncPlansConfig ниже).
		p.FromConfig = false
		if err := a.savePlan(ctx, p); err != nil {
			return err
		}
		if err := st.ClearPlanAccess(ctx, p.Code); err != nil {
			return errors.Join(model.ErrPlanChangePartial, err)
		}
		for i := range access {
			if err := st.GrantPlanAccess(ctx, p.Code, access[i].TelegramID, access[i].Email); err != nil {
				return errors.Join(model.ErrPlanChangePartial, err)
			}
		}
		return nil
	}()
	if err != nil && !errors.Is(err, model.ErrPlanChangePartial) {
		return err
	}
	if p.Code == model.PlanCodeBase {
		// Сетка в конфиге — зеркало «Базового»: после импорта её надо догнать,
		// иначе продажи до ближайшего сохранения конфига идут по старым ценам.
		if _, serr := a.syncPlansConfig(ctx); serr != nil {
			a.log.Warn("зеркало сетки после импорта не записано", "err", serr)
			return errors.Join(model.ErrPlanChangePartial, err, serr)
		}
	}
	return err
}
