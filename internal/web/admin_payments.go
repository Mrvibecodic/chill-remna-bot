package web

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminResendSubscriptionProvider interface {
	AdminWebResendSubscription(context.Context, int64) error
}

type adminResendReceiptProvider interface {
	AdminWebResendReceipt(context.Context, int64) error
}

func (s *Server) handleAdminResendReceipt(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 1024)
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminResendReceiptProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebResendReceipt(r.Context(), id) != nil {
		http.Error(w, "notification unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminResendSubscription(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 1024)
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminResendSubscriptionProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebResendSubscription(r.Context(), id) != nil {
		http.Error(w, "notification unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type adminPaymentsProvider interface {
	AdminWebPayments(context.Context, int, int64) ([]model.AdminWebPayment, int, error)
}

type adminPaymentsExternalProvider interface {
	AdminWebPaymentsByExternalID(context.Context, int, string) ([]model.AdminWebPayment, int, error)
}

type adminPaymentDetailProvider interface {
	AdminWebPayment(context.Context, int64) (*model.AdminWebPaymentDetail, error)
}

type adminUserPaymentsProvider interface {
	AdminWebUserPayments(context.Context, int64, int) (model.AdminWebUserPayments, error)
}

type adminPaymentLogProvider interface {
	AdminWebPaymentLog(context.Context, string) ([]model.PayLogEntry, error)
}

type adminPaymentLogCSVProvider interface {
	AdminWebPaymentLogCSV(context.Context) ([]byte, int, int64, error)
}

type adminPaymentErrorProvider interface {
	AdminWebPaymentErrorSummary(context.Context) (model.PaymentErrorSummary, error)
	AdminWebPaymentErrorReport(context.Context, int) ([]byte, int, int64, error)
}

func (s *Server) handleAdminPaymentErrorSummary(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPaymentErrorProvider](s, w)
	if !ok {
		return
	}
	summary, err := p.AdminWebPaymentErrorSummary(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleAdminPaymentErrorReport(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || (days != 0 && days != 1 && days != 7) {
		http.Error(w, "invalid period", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPaymentErrorProvider](s, w)
	if !ok {
		return
	}
	data, rows, total, err := p.AdminWebPaymentErrorReport(r.Context(), days)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeAdminPaymentLogFile(w, "payment_errors.log", "text/plain; charset=utf-8", data, rows, total)
}

func (s *Server) handleAdminPaymentLogExport(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminPaymentLogCSVProvider](s, w)
	if !ok {
		return
	}
	data, rows, total, err := p.AdminWebPaymentLogCSV(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeAdminPaymentLogFile(w, "payments_log.csv", "text/csv; charset=utf-8", data, rows, total)
}

func writeAdminPaymentLogFile(w http.ResponseWriter, filename, contentType string, data []byte, rows int, total int64) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Log-Rows", strconv.Itoa(rows))
	w.Header().Set("X-Log-Total", strconv.FormatInt(total, 10))
	_, _ = w.Write(data)
}

func (s *Server) handleAdminPaymentLog(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" || len(query) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPaymentLogProvider](s, w)
	if !ok {
		return
	}
	entries, err := p.AdminWebPaymentLog(r.Context(), query)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	items := make([]map[string]string, 0, len(entries))
	for _, e := range entries {
		items = append(items, map[string]string{"id": strconv.FormatInt(e.ID, 10), "user_id": strconv.FormatInt(e.TelegramID, 10), "external_id": e.ExtID, "method": e.Method, "stage": e.Stage, "detail": e.Detail, "created_at": e.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "limit_reached": len(entries) == 2000})
}

func (s *Server) handleAdminUserPayments(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	p, ok := adminProvider[adminUserPaymentsProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebUserPayments(adminLangCtx(r), uid, page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleAdminPayment(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPaymentDetailProvider](s, w)
	if !ok {
		return
	}
	ctx := i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language"))
	detail, err := p.AdminWebPayment(ctx, id)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if detail == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminPayments(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	externalID := strings.TrimSpace(r.URL.Query().Get("external_id"))
	if externalID != "" {
		if len(externalID) > 256 || r.URL.Query().Get("user_id") != "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		p, ok := adminProvider[adminPaymentsExternalProvider](s, w)
		if !ok {
			return
		}
		items, total, err := p.AdminWebPaymentsByExternalID(adminLangCtx(r), page, externalID)
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
		return
	}
	var userID int64
	if raw := r.URL.Query().Get("user_id"); raw != "" {
		var err error
		userID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || userID == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	if f, filtered := paymentFilter(r); filtered {
		f.UserID = userID
		s.handleAdminPaymentsFiltered(w, r, f, page)
		return
	}
	p, ok := adminProvider[adminPaymentsProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebPayments(adminLangCtx(r), page, userID)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}
