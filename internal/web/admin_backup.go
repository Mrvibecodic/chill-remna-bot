package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"time"

	"remnabot/internal/model"
)

type adminBackupProvider interface {
	AdminWebBackup() model.AdminWebBackup
	AdminWebBackupSchedule(context.Context, int) error
	AdminWebBackupPassword(context.Context, string) error
	AdminWebBackupDownload(context.Context) ([]byte, string, error)
	AdminWebBackupSend() error
	AdminWebBackupDestination(context.Context, string, *string) error
	AdminWebRestorePreview(context.Context, []byte, string, string) (model.AdminWebRestorePreview, error)
	AdminWebRestoreApply(string, string) error
}

type adminRestoreAutoPayProvider interface {
	AdminWebRestoreAutoPay(context.Context, string) (bool, error)
}

func (s *Server) handleAdminRestoreAutoPay(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Token   string `json:"token"`
		Confirm bool   `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Token == "" || len(q.Token) > 128 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminRestoreAutoPayProvider](s, w)
	if !ok {
		return
	}
	synced, err := p.AdminWebRestoreAutoPay(r.Context(), q.Token)
	if err != nil {
		http.Error(w, "restore changed or operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "synced": synced})
}

func (s *Server) handleAdminBackupSend(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebBackupSend() != nil {
		http.Error(w, "backup unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleAdminBackupDestination(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 2048)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		ChatID  *string `json:"chat_id"`
		Token   *string `json:"token"`
		Confirm bool    `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || q.ChatID == nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebBackupDestination(r.Context(), *q.ChatID, q.Token) != nil {
		http.Error(w, "destination check failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Дедлайны большой загрузки в кабинете. Общие ReadTimeout и WriteTimeout
// отсчитываются от заголовков запроса: архив в десятки мегабайт по медленному
// каналу не успевал дочитаться, а ответ — уйти, ещё до разбора файла.
const (
	adminUploadReadWindow = 10 * time.Minute
	adminUploadWorkWindow = 2 * time.Minute
)

// extendAdminUpload раздвигает дедлайны на время загрузки. Ошибки
// игнорируются: где управление дедлайном не поддерживается, остаются общие.
func extendAdminUpload(w http.ResponseWriter) *http.ResponseController {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(adminUploadReadWindow)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline.Add(adminUploadWorkWindow))
	return rc
}

// adminUploadRead — файл дочитан: на разбор и ответ остаётся своё окно,
// отсчитанное от конца загрузки.
func adminUploadRead(rc *http.ResponseController) {
	_ = rc.SetWriteDeadline(time.Now().Add(adminUploadWorkWindow))
}

func (s *Server) handleAdminRestorePreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	rc := extendAdminUpload(w)
	r.Body = http.MaxBytesReader(w, r.Body, (50<<20)+8192)
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var file []byte
	var password string
	seenFile, seenPass := false, false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		switch part.FormName() {
		case "file":
			if seenFile {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			seenFile = true
			file, err = io.ReadAll(io.LimitReader(part, (50<<20)+1))
			if err == nil && len(file) > 50<<20 {
				err = io.ErrUnexpectedEOF
			}
		case "password":
			if seenPass {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			seenPass = true
			var b []byte
			b, err = io.ReadAll(io.LimitReader(part, 513))
			if len(b) > 512 {
				err = io.ErrUnexpectedEOF
			}
			password = string(b)
		default:
			err = io.ErrUnexpectedEOF
		}
		part.Close()
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	if !seenFile || !seenPass {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	adminUploadRead(rc)
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	result, err := p.AdminWebRestorePreview(r.Context(), file, password, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "invalid backup or password", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdminRestoreApply(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	var q struct {
		Nonce   string `json:"nonce"`
		Confirm bool   `json:"confirm"`
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	var extra any
	if err != nil || d.Decode(&q) != nil || d.Decode(&extra) != io.EOF || len(q.Nonce) != 32 || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebRestoreApply(q.Nonce, adminPlanIOOwner(r)) != nil {
		http.Error(w, "restore unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleAdminBackupDownload(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	// Сборка архива большой базы и отдача десятков мегабайт по медленному
	// каналу не укладываются в общий WriteTimeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(adminUploadReadWindow))
	file, name, err := p.AdminWebBackupDownload(r.Context())
	if err != nil {
		http.Error(w, "backup unavailable", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file)
}

func (s *Server) handleAdminBackup(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebBackup())
}

func (s *Server) handleAdminBackupEdit(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 2048)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Hours    *int    `json:"hours"`
		Password *string `json:"password"`
	}
	if decodeAdminJSON(body, &q) != nil || (q.Hours == nil) == (q.Password == nil) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminBackupProvider](s, w)
	if !ok {
		return
	}
	if q.Hours != nil {
		err = p.AdminWebBackupSchedule(r.Context(), *q.Hours)
	} else {
		err = p.AdminWebBackupPassword(r.Context(), *q.Password)
	}
	if err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
