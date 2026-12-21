package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Сведения веб-админки: список пользователей с отбором и выгрузкой,
// активность и приглашённые пользователя, отборы платежей и журнала,
// история ручных платежей, имена в строках журналов.

type adminUsersListProvider interface {
	AdminWebUsersList(context.Context, model.AdminUsersQuery) ([]model.AdminWebUser, int, error)
	AdminWebUsersCSV(context.Context, model.AdminUsersQuery) ([]byte, int, int, error)
}

type adminUserInsightsProvider interface {
	AdminWebUserActivity(context.Context, int64) (model.AdminUserActivity, error)
	AdminWebUserReferrals(context.Context, int64, int) ([]model.AdminUserReferral, int, error)
}

type adminPaymentsFilterProvider interface {
	AdminWebPaymentsFiltered(context.Context, model.PaymentFilter, int) ([]model.AdminWebPayment, int, bool, error)
}

type adminAuditFilterProvider interface {
	AdminWebAuditFiltered(context.Context, model.AdminAuditFilter, int) ([]model.AdminAuditEntry, int, error)
}

type adminP2PHistoryProvider interface {
	AdminWebP2PHistory(context.Context) ([]model.AdminWebP2PRequest, error)
}

type adminUserRefsProvider interface {
	AdminWebUserRefs(context.Context, []int64) map[int64]model.AdminUserRef
}

// adminLangCtx — контекст с языком страницы: названия тарифов и подписи
// приходят на нём.
func adminLangCtx(r *http.Request) context.Context {
	return i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language"))
}

// writeQueryError — негодный отбор (400) или сбой (503).
func writeQueryError(w http.ResponseWriter, err error) {
	if errors.Is(err, model.ErrAdminBadQuery) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	http.Error(w, "unavailable", http.StatusServiceUnavailable)
}

// queryPage — номер страницы из запроса; false — номер негодный.
func queryPage(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 0, true
	}
	page, err := strconv.Atoi(raw)
	return page, err == nil && page >= 0 && page <= 100000
}

func usersQuery(r *http.Request) model.AdminUsersQuery {
	v := r.URL.Query()
	return model.AdminUsersQuery{Query: v.Get("query"), Filter: v.Get("filter"), Plan: v.Get("plan"), Sort: v.Get("sort")}
}

func (s *Server) handleAdminUsersExport(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminUsersListProvider](s, w)
	if !ok {
		return
	}
	data, rows, total, err := p.AdminWebUsersCSV(adminLangCtx(r), usersQuery(r))
	if err != nil {
		writeQueryError(w, err)
		return
	}
	writeAdminPaymentLogFile(w, "users.csv", "text/csv; charset=utf-8", data, rows, int64(total))
}

func (s *Server) handleAdminUserActivity(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserInsightsProvider](s, w)
	if !ok {
		return
	}
	out, err := p.AdminWebUserActivity(r.Context(), id)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAdminUserReferrals(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	page, pageOK := queryPage(r)
	if err != nil || id == 0 || !pageOK {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserInsightsProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebUserReferrals(r.Context(), id, page)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if items == nil {
		items = []model.AdminUserReferral{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

// paymentFilter — отбор списка платежей из запроса; filtered — задан хоть
// один отбор, кроме пользователя.
func paymentFilter(r *http.Request) (f model.PaymentFilter, filtered bool) {
	v := r.URL.Query()
	f = model.PaymentFilter{Status: v.Get("status"), Method: v.Get("method"), Kind: v.Get("kind"), From: v.Get("from"), To: v.Get("to")}
	return f, f.Status != "" || f.Method != "" || f.Kind != "" || f.From != "" || f.To != ""
}

func (s *Server) handleAdminPaymentsFiltered(w http.ResponseWriter, r *http.Request, f model.PaymentFilter, page int) {
	p, ok := adminProvider[adminPaymentsFilterProvider](s, w)
	if !ok {
		return
	}
	items, total, truncated, err := p.AdminWebPaymentsFiltered(adminLangCtx(r), f, page)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if items == nil {
		items = []model.AdminWebPayment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "truncated": truncated})
}

// auditFilter — отбор журнала действий из запроса; filtered — задан хоть один.
func auditFilter(r *http.Request) (f model.AdminAuditFilter, filtered, valid bool) {
	v := r.URL.Query()
	f = model.AdminAuditFilter{Source: v.Get("source"), From: v.Get("from"), To: v.Get("to")}
	for _, pair := range []struct {
		raw string
		dst *int64
	}{{v.Get("actor"), &f.ActorID}, {v.Get("user"), &f.UserID}} {
		if pair.raw == "" {
			continue
		}
		id, err := strconv.ParseInt(strings.TrimSpace(pair.raw), 10, 64)
		if err != nil || id == 0 {
			return f, true, false
		}
		*pair.dst = id
	}
	return f, f.Source != "" || f.From != "" || f.To != "" || f.ActorID != 0 || f.UserID != 0, true
}

func (s *Server) handleAdminAuditFiltered(w http.ResponseWriter, r *http.Request, f model.AdminAuditFilter, page int) {
	p, ok := adminProvider[adminAuditFilterProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebAuditFiltered(r.Context(), f, page)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if items == nil {
		items = []model.AdminAuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

func (s *Server) handleAdminP2PHistory(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminP2PHistoryProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebP2PHistory(adminLangCtx(r))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if items == nil {
		items = []model.AdminWebP2PRequest{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// userRefs — имена пользователей для строк журнала; без провайдера —
// только номера.
func (s *Server) userRefs(ctx context.Context, ids []int64) map[int64]model.AdminUserRef {
	if p, ok := s.handlers.(adminUserRefsProvider); ok {
		return p.AdminWebUserRefs(ctx, ids)
	}
	return map[int64]model.AdminUserRef{}
}
