package web

import (
	"context"
	"errors"
	"io"
	"net/http"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminBroadcastProvider interface {
	AdminWebBroadcastPreview(context.Context, model.AdminBroadcastDraft, string) (model.AdminBroadcastPreview, error)
	AdminWebBroadcastTest(context.Context, model.AdminBroadcastDraft) (bool, error)
	AdminWebBroadcastStart(context.Context, string, string) error
	AdminWebBroadcastStop() error
	AdminWebBroadcastStatus() model.AdminBroadcastStatus
}

func (s *Server) handleAdminBroadcastStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBroadcastProvider](s, w, r, false)
	if ok {
		writeJSON(w, http.StatusOK, p.AdminWebBroadcastStatus())
	}
}

// adminMessageBody — тело с текстом сообщения: 4096 знаков кириллицей с
// разметкой и экранированием JSON.
const adminMessageBody = 64 << 10

// adminBroadcastImage — предел картинки рассылки (тот же проверяет бот).
const adminBroadcastImage = 5 << 20

// readAdminBroadcast читает рассылку из формы: draft — JSON с текстом, группами
// и кнопкой, image — картинка.
func readAdminBroadcast(w http.ResponseWriter, r *http.Request) (model.AdminBroadcastDraft, error) {
	var out model.AdminBroadcastDraft
	rc := extendAdminUpload(w)
	r.Body = http.MaxBytesReader(w, r.Body, adminBroadcastImage+adminMessageBody+8192)
	mr, err := r.MultipartReader()
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, err
		}
		name := part.FormName()
		limit := map[string]int64{"draft": adminMessageBody, "image": adminBroadcastImage}[name]
		if limit == 0 || seen[name] {
			return out, errors.New("unexpected form field")
		}
		seen[name] = true
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return out, err
		}
		if int64(len(data)) > limit {
			if name == "image" {
				return out, model.MessageRefusal{Code: model.MessageBadImage}
			}
			return out, errors.New("draft too large")
		}
		if name == "image" {
			out.Image = data
			continue
		}
		var q struct {
			Text       string   `json:"text"`
			Segments   []string `json:"segments"`
			ButtonText string   `json:"button_text"`
			ButtonURL  string   `json:"button_url"`
		}
		if err := decodeAdminJSON(data, &q); err != nil {
			return out, err
		}
		out.Text, out.Segments, out.ButtonText, out.ButtonURL = q.Text, q.Segments, q.ButtonText, q.ButtonURL
	}
	if !seen["draft"] {
		return out, errors.New("no draft")
	}
	adminUploadRead(rc)
	return out, nil
}

func (s *Server) handleAdminBroadcastPreview(w http.ResponseWriter, r *http.Request) {
	p, draft, ok := s.adminBroadcastDraft(w, r)
	if !ok {
		return
	}
	ctx := i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language"))
	out, err := p.AdminWebBroadcastPreview(ctx, draft, adminPlanIOOwner(r))
	if err != nil {
		if !adminRefused(w, err) {
			http.Error(w, "preview failed", http.StatusBadRequest)
		}
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAdminBroadcastTest отправляет рассылку одному администратору.
func (s *Server) handleAdminBroadcastTest(w http.ResponseWriter, r *http.Request) {
	p, draft, ok := s.adminBroadcastDraft(w, r)
	if !ok {
		return
	}
	plain, err := p.AdminWebBroadcastTest(r.Context(), draft)
	if err != nil {
		if !adminRefused(w, err) {
			http.Error(w, "send failed", http.StatusBadGateway)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "plain": plain})
}

func (s *Server) adminBroadcastDraft(w http.ResponseWriter, r *http.Request) (adminBroadcastProvider, model.AdminBroadcastDraft, bool) {
	p, ok := adminAccess[adminBroadcastProvider](s, w, r, true)
	if !ok {
		return nil, model.AdminBroadcastDraft{}, false
	}
	draft, err := readAdminBroadcast(w, r)
	if err != nil {
		if !adminRefused(w, err) {
			http.Error(w, "bad request", http.StatusBadRequest)
		}
		return nil, draft, false
	}
	return p, draft, true
}

func (s *Server) handleAdminBroadcastStart(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBroadcastProvider](s, w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Nonce string `json:"nonce"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || len(req.Nonce) != 32 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := p.AdminWebBroadcastStart(r.Context(), req.Nonce, adminPlanIOOwner(r)); err != nil {
		http.Error(w, "cannot start", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
func (s *Server) handleAdminBroadcastStop(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBroadcastProvider](s, w, r, true)
	if !ok {
		return
	}
	if err := p.AdminWebBroadcastStop(); err != nil {
		http.Error(w, "not running", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
