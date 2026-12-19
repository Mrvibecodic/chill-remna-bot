package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminUserOpsProvider interface {
	AdminWebExtendUser(ctx context.Context, uid int64, ref, expected string, days int) (string, error)
	AdminWebResetUserTraffic(context.Context, int64) error
	AdminWebUserDevices(context.Context, int64) (model.AdminUserDevices, error)
	AdminWebResetUserDevices(context.Context, int64) error
	AdminWebMessageUser(context.Context, int64, string) (bool, error)
	AdminWebSetUserBalance(ctx context.Context, uid, expected, next int64) error
}

type adminPendingCountsProvider interface {
	AdminWebPendingCounts(context.Context) (model.AdminPendingCounts, error)
}

// adminUserID — номер пользователя из адреса; 0 и мусор — 400.
func adminUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return 0, false
	}
	return uid, true
}

// adminUserOp — общее начало действий с пользователем: доступ, номер, тело.
func (s *Server) adminUserOp(w http.ResponseWriter, r *http.Request, limit int64, body any) (adminUserOpsProvider, int64, bool) {
	p, ok := adminAccess[adminUserOpsProvider](s, w, r, true)
	if !ok {
		return nil, 0, false
	}
	uid, ok := adminUserID(w, r)
	if !ok {
		return nil, 0, false
	}
	raw, err := readAllLimited(r, limit)
	if err != nil || decodeAdminJSON(raw, body) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return nil, 0, false
	}
	return p, uid, true
}

// adminRefused отвечает на отказ в тексте сообщения причиной для страницы;
// false — ошибка другая.
func adminRefused(w http.ResponseWriter, err error) bool {
	var refusal model.MessageRefusal
	if !errors.As(err, &refusal) {
		return false
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{"refused": refusal.Code, "limit": refusal.Limit})
	return true
}

type adminConfirm struct {
	Confirm bool `json:"confirm"`
}

func (s *Server) handleAdminUserExtend(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Ref      string `json:"ref"`
		Expected string `json:"expected"`
		Days     int    `json:"days"`
		Confirm  bool   `json:"confirm"`
	}
	p, uid, ok := s.adminUserOp(w, r, 2048, &q)
	if !ok {
		return
	}
	if !q.Confirm || q.Ref == "" || len(q.Ref) > 256 || q.Expected == "" || q.Days < 1 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	expiry, err := p.AdminWebExtendUser(r.Context(), uid, q.Ref, q.Expected, q.Days)
	if err != nil {
		http.Error(w, "expiry changed or update failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"expiry": expiry})
}

func (s *Server) handleAdminUserTrafficReset(w http.ResponseWriter, r *http.Request) {
	s.adminUserConfirmed(w, r, adminUserOpsProvider.AdminWebResetUserTraffic)
}

func (s *Server) handleAdminUserDevicesReset(w http.ResponseWriter, r *http.Request) {
	s.adminUserConfirmed(w, r, adminUserOpsProvider.AdminWebResetUserDevices)
}

// adminUserConfirmed — действие без параметров, подтверждённое на странице.
func (s *Server) adminUserConfirmed(w http.ResponseWriter, r *http.Request, act func(adminUserOpsProvider, context.Context, int64) error) {
	var q adminConfirm
	p, uid, ok := s.adminUserOp(w, r, 1024, &q)
	if !ok {
		return
	}
	if !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := act(p, r.Context(), uid); err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUserDevices(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminUserOpsProvider](s, w, r, false)
	if !ok {
		return
	}
	uid, ok := adminUserID(w, r)
	if !ok {
		return
	}
	devices, err := p.AdminWebUserDevices(r.Context(), uid)
	if err != nil {
		http.Error(w, "unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

func (s *Server) handleAdminUserMessage(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Text    string `json:"text"`
		Confirm bool   `json:"confirm"`
	}
	p, uid, ok := s.adminUserOp(w, r, adminMessageBody, &q)
	if !ok {
		return
	}
	if !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	plain, err := p.AdminWebMessageUser(r.Context(), uid, q.Text)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "plain": plain})
	case adminRefused(w, err):
	case errors.Is(err, model.ErrUserUnreachable):
		writeJSON(w, http.StatusConflict, map[string]bool{"unreachable": true})
	default:
		http.Error(w, "send failed", http.StatusBadGateway)
	}
}

func (s *Server) handleAdminUserBalance(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Expected string `json:"expected_kopecks"`
		Next     string `json:"kopecks"`
		Confirm  bool   `json:"confirm"`
	}
	p, uid, ok := s.adminUserOp(w, r, 1024, &q)
	if !ok {
		return
	}
	expected, e1 := strconv.ParseInt(q.Expected, 10, 64)
	next, e2 := strconv.ParseInt(q.Next, 10, 64)
	if !q.Confirm || e1 != nil || e2 != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	err := p.AdminWebSetUserBalance(r.Context(), uid, expected, next)
	if errors.Is(err, model.ErrBalanceChanged) {
		writeJSON(w, http.StatusConflict, map[string]bool{"changed": true})
		return
	}
	if err != nil {
		http.Error(w, "update failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminPendingCounts(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminPendingCountsProvider](s, w, r, false)
	if !ok {
		return
	}
	counts, err := p.AdminWebPendingCounts(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, counts)
}
