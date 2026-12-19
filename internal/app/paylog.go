package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func (a *App) payLog(ctx context.Context, method, extID string, telegramID int64, stage, format string, args ...any) {
	detail := fmt.Sprintf(format, args...)
	// В stdout эта запись больше не дублируется. Журнал платежей целиком
	// лежит в базе — с поиском по человеку и по номеру платежа, выгрузкой в
	// CSV и сроком хранения 90 дней. Дубль в логе процесса не давал админу
	// ничего сверх этого, зато выкладывал номер человека, сумму и номер
	// платежа открытым текстом любому, у кого есть доступ к докеру, — без
	// ротации и с уходом в любой сборщик логов.
	//
	// Отладочный уровень оставлен: LOG_LEVEL=debug возвращает прежний вид.
	if a.log != nil {
		a.log.Debug("paylog", "method", method, "ext_id", extID, "tg_id", telegramID, "stage", stage, "detail", detail)
	}
	if a.store == nil {
		return
	}
	_ = a.store.AddPayLog(ctx, &model.PayLogEntry{
		ExtID:      extID,
		TelegramID: telegramID,
		Method:     method,
		Stage:      stage,
		Detail:     detail,
	})
}

// payLogThrottled пишет запись не чаще раза в 10 минут на ключ. Применяется к
// отказам НЕаутентифицированных вебхуков: сканер, долбящий /webhook/*, иначе
// заливал бы payment_log тысячами одинаковых строк на 90 дней ретенции.
func (a *App) payLogThrottled(ctx context.Context, key, method, extID string, telegramID int64, stage, format string, args ...any) {
	const interval = 10 * time.Minute
	now := time.Now()
	a.thrMu.Lock()
	if a.thrLast == nil {
		a.thrLast = map[string]time.Time{}
	}
	last, seen := a.thrLast[key]
	allow := !seen || now.Sub(last) >= interval
	if allow {
		a.thrLast[key] = now
	}
	a.thrMu.Unlock()
	if allow {
		a.payLog(ctx, method, extID, telegramID, stage, format, args...)
	}
}

func (a *App) adminSendPayLog(ctx context.Context, chatID int64, query string) {
	lang := a.lang(chatID)
	query = strings.TrimSpace(query)
	if query == "" || a.store == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "paylog.empty", query))
		return
	}
	const payLogQueryLimit = 2000
	entries, err := a.findPaymentLog(ctx, query)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	if len(entries) == 0 {
		a.sendHome(ctx, chatID, i18n.T(lang, "paylog.empty", query))
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "payment log · query=%s · entries=%d · generated=%s\n\n", query, len(entries), time.Now().UTC().Format(time.RFC3339))
	for _, e := range entries {
		fmt.Fprintf(&sb, "%s [%s] ext=%s tg=%d %s: %s\n", e.CreatedAt, e.Method, e.ExtID, e.TelegramID, e.Stage, e.Detail)
	}
	name := "paylog_" + sanitizeFileName(query) + ".log"
	caption := i18n.T(lang, "paylog.caption", query, len(entries))
	if len(entries) == payLogQueryLimit {
		caption += "\n" + i18n.T(lang, "paylog.limit_hit", payLogQueryLimit)
	}
	a.msg.SendDocument(ctx, chatID, name, []byte(sb.String()), caption)
}

func (a *App) findPaymentLog(ctx context.Context, query string) ([]model.PayLogEntry, error) {
	var tg int64
	if n, err := strconv.ParseInt(query, 10, 64); err == nil {
		tg = n
	}
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	return st.PayLogs(ctx, query, tg, 2000)
}

func (a *App) AdminWebPaymentLog(ctx context.Context, query string) ([]model.PayLogEntry, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 256 || a.storeRef() == nil {
		return nil, errors.New("invalid query or unavailable storage")
	}
	return a.findPaymentLog(ctx, query)
}

func sanitizeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "query"
	}
	return b.String()
}

// payErrorStages — этапы, означающие сбой оплаты. Держим списком, а не по
// подстроке «error»: «sign_mismatch» и «precheckout_rejected» ошибками тоже
// являются, а «verified» — нет.
var payErrorStages = map[string]bool{
	"error":                true,
	"invoice_error":        true,
	"verify_error":         true,
	"sign_error":           true,
	"sign_mismatch":        true,
	"checkout_error":       true,
	"topup_error":          true,
	"finalize_error":       true,
	"panel_error":          true,
	"reconcile_error":      true,
	"reconcile_giveup":     true,
	"autocharge_error":     true,
	"autopay_disabled":     true,
	"precheckout_rejected": true,
	"pack_refused":         true,
	"ref_gb_error":         true,
}

const (
	// Пределы выгрузки. На нагруженном боте журнал растёт быстрее всех таблиц,
	// поэтому и сводка, и файл ограничены — но усечение всегда объявляется, а
	// общее число берётся из БД, а не из длины среза.
	payErrSummaryLimit = 5000
	payErrFileLimit    = 20000
	payErrFileMaxBytes = 6 << 20 // файл больше этого бесполезен для разбора
)

func payErrorStageList() []string {
	out := make([]string, 0, len(payErrorStages))
	for st := range payErrorStages {
		out = append(out, st)
	}
	sort.Strings(out)
	return out
}

// payWindowSince переводит окно в днях в границу времени. 0 — без границы.
func payWindowSince(days int) string {
	if days <= 0 {
		return ""
	}
	return time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339)
}

// showPayErrors показывает СВОДКУ по сбоям, а не вываливает файл: на живом боте
// в файле легко оказывается сто тысяч строк, а ответ на вопрос «что сломалось»
// обычно виден по разбивке способ+этап. Файл — отдельными кнопками с окном.
func (a *App) showPayErrors(ctx context.Context, chatID int64, days int) {
	lang := a.lang(chatID)
	summary, err := a.paymentErrorSummary(ctx, days)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "paylog.btn_win_1"), "pay:errf:1"), btn(i18n.T(lang, "paylog.btn_win_7"), "pay:errf:7")},
		{btn(i18n.T(lang, "paylog.btn_win_all"), "pay:errf:0")},
		navBack(lang, "menu:payments"),
	}
	if summary.Total == 0 {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "paylog.no_errors"), [][]models.InlineKeyboardButton{navBack(lang, "menu:payments")})
		return
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "paylog.errors_summary", days, summary.Total, payErrSummaryText(summary)), rows)
}

func (a *App) AdminWebPaymentErrorSummary(ctx context.Context) (model.PaymentErrorSummary, error) {
	return a.paymentErrorSummary(ctx, 7)
}

func (a *App) paymentErrorSummary(ctx context.Context, days int) (model.PaymentErrorSummary, error) {
	entries, total, err := a.paymentErrorRows(ctx, days, payErrSummaryLimit)
	if err != nil {
		return model.PaymentErrorSummary{}, err
	}
	type key struct{ method, stage string }
	cnt := map[key]int{}
	for _, e := range entries {
		cnt[key{e.Method, e.Stage}]++
	}
	items := make([]model.PaymentErrorCount, 0, len(cnt))
	for k, count := range cnt {
		items = append(items, model.PaymentErrorCount{Method: k.method, Stage: k.stage, Count: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		if items[i].Method != items[j].Method {
			return items[i].Method < items[j].Method
		}
		return items[i].Stage < items[j].Stage
	})
	return model.PaymentErrorSummary{Days: days, Rows: len(entries), Total: total, Items: items}, nil
}

func (a *App) paymentErrorRows(ctx context.Context, days, limit int) ([]model.PayLogEntry, int64, error) {
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	return st.PayLogsFiltered(ctx, payErrorStageList(), payWindowSince(days), limit)
}

// payErrSummaryText — разбивка «способ · этап · сколько», по убыванию.
func payErrSummaryText(summary model.PaymentErrorSummary) string {
	var sb strings.Builder
	sb.WriteString("<pre>")
	for i, item := range summary.Items {
		if i >= 15 {
			fmt.Fprintf(&sb, "…ещё %d сочетаний\n", len(summary.Items)-i)
			break
		}
		fmt.Fprintf(&sb, "%-10s %-20s %d\n", escapeName(methodLabel(item.Method)), item.Stage, item.Count)
	}
	sb.WriteString("</pre>")
	if int64(summary.Rows) < summary.Total {
		fmt.Fprintf(&sb, "\n⚠️ Сводка построена по последним %d записям из %d.", summary.Rows, summary.Total)
	}
	return sb.String()
}

// exportPayErrors отдаёт файлом сбои за выбранное окно.
func (a *App) exportPayErrors(ctx context.Context, chatID int64, days int) {
	lang := a.lang(chatID)
	report, rows, total, err := a.paymentErrorReport(ctx, days)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	if total == 0 {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "paylog.no_errors"),
			[][]models.InlineKeyboardButton{navBack(lang, "menu:payments")})
		return
	}
	a.msg.SendDocument(ctx, chatID, "payment_errors.log", report, i18n.T(lang, "paylog.errors_caption", rows, total))
}

func (a *App) AdminWebPaymentErrorReport(ctx context.Context, days int) ([]byte, int, int64, error) {
	if days != 0 && days != 1 && days != 7 {
		return nil, 0, 0, errors.New("invalid period")
	}
	return a.paymentErrorReport(ctx, days)
}

func (a *App) paymentErrorReport(ctx context.Context, days int) ([]byte, int, int64, error) {
	entries, total, err := a.paymentErrorRows(ctx, days, payErrFileLimit)
	if err != nil {
		return nil, 0, 0, err
	}
	report, rows := buildPayErrorReport(entries, total, days, time.Now().UTC().Format(time.RFC3339))
	return []byte(report), rows, total, nil
}

// buildPayErrorReport собирает отчёт по сбоям: сами записи плюс сводка по
// способам оплаты, чтобы сразу было видно, какой шлюз сыплется.
func buildPayErrorReport(entries []model.PayLogEntry, total int64, days int, generated string) (string, int) {
	window := "всё время"
	if days > 0 {
		window = fmt.Sprintf("последние %d сут", days)
	}
	var body strings.Builder
	written := 0
	truncated := false
	byMethod := map[string]int{}
	for _, e := range entries {
		if !payErrorStages[e.Stage] {
			continue
		}
		byMethod[e.Method]++
		if body.Len() < payErrFileMaxBytes {
			written++
			fmt.Fprintf(&body, "%s [%s] ext=%s tg=%d %s: %s\n", e.CreatedAt, e.Method, e.ExtID, e.TelegramID, e.Stage, e.Detail)
		} else if !truncated {
			truncated = true
			body.WriteString("… файл обрезан по размеру, сводка ниже посчитана по всем отобранным записям\n")
		}
	}
	var header strings.Builder
	fmt.Fprintf(&header, "payment errors · окно=%s · всего подходит=%d · в файле=%d · generated=%s\n",
		window, total, written, generated)
	if int64(written) < total {
		fmt.Fprintf(&header, "ВНИМАНИЕ: показаны последние %d из %d записей — сузьте окно, чтобы увидеть остальные.\n", written, total)
	}
	if written == 0 {
		return header.String(), 0
	}
	body.WriteString("\nпо способам оплаты:\n")
	methods := make([]string, 0, len(byMethod))
	for m := range byMethod {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	for _, m := range methods {
		fmt.Fprintf(&body, "  %s: %d\n", m, byMethod[m])
	}
	return header.String() + "\n" + body.String(), written
}

// exportPayLogCSV sends the full payment log (all sources, all stages, including
// incomplete) as a CSV document for offline analysis.
func (a *App) exportPayLogCSV(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	data, rows, total, err := a.AdminWebPaymentLogCSV(ctx)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	caption := i18n.T(lang, "paylog.csv_caption", rows)
	if int64(rows) < total {
		caption += "\n" + i18n.T(lang, "paylog.truncated", rows, total)
	}
	a.msg.SendDocument(ctx, chatID, "payments_log.csv", data, caption)
}

func (a *App) AdminWebPaymentLogCSV(ctx context.Context) ([]byte, int, int64, error) {
	st := a.storeRef()
	if st == nil {
		return nil, 0, 0, errors.New("storage unavailable")
	}
	entries, total, err := st.PayLogsFiltered(ctx, nil, "", 50000)
	if err != nil {
		return nil, 0, 0, err
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "created_at", "method", "stage", "ext_id", "telegram_id", "detail"})
	for _, e := range entries {
		_ = w.Write([]string{
			strconv.FormatInt(e.ID, 10), e.CreatedAt, csvLogText(e.Method), csvLogText(e.Stage), csvLogText(e.ExtID),
			strconv.FormatInt(e.TelegramID, 10), csvLogText(e.Detail),
		})
	}
	w.Flush()
	return buf.Bytes(), len(entries), total, w.Error()
}

// Provider values can begin with spreadsheet formula characters.
func csvLogText(value string) string {
	start := strings.TrimLeft(value, " \t\n\r")
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") ||
		strings.HasPrefix(value, "\n") || start != "" && strings.ContainsRune("=+-@", rune(start[0])) {
		return "'" + value
	}
	return value
}
