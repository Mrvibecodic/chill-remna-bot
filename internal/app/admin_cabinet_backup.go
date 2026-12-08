package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/backupfile"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type webRestorePreview struct {
	owner, nonce string
	pending      *bkPending
}

func (a *App) AdminWebRestorePreview(ctx context.Context, file []byte, password, owner string) (model.AdminWebRestorePreview, error) {
	var result model.AdminWebRestorePreview
	if len(file) == 0 || len(file) > 50<<20 || len(password) > backupPassMax*4 || owner == "" || !backupfile.IsBackup(file) {
		return result, errors.New("invalid file")
	}
	if !a.webRestoreCheckMu.TryLock() {
		return result, errors.New("restore preview busy")
	}
	defer a.webRestoreCheckMu.Unlock()
	gz, err := backupfile.Open(file, password)
	if err != nil {
		return result, errors.New("invalid file or password")
	}
	st := a.storeRef()
	if st == nil {
		return result, errors.New("storage unavailable")
	}
	info, err := st.CheckBackup(ctx, gunzipOpener(gz))
	if err != nil {
		return result, err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return result, err
	}
	nonce := hex.EncodeToString(random[:])
	now := time.Now()
	a.webRestoreMu.Lock()
	defer a.webRestoreMu.Unlock()
	if a.webRestore != nil && now.Sub(a.webRestore.pending.at) < bkPendTTL && a.webRestore.owner != owner {
		return result, errors.New("restore preview busy")
	}
	preview := &webRestorePreview{owner: owner, nonce: nonce, pending: &bkPending{at: now, gz: gz, password: password, info: info}}
	a.webRestore = preview
	time.AfterFunc(bkPendTTL, func() {
		a.webRestoreMu.Lock()
		defer a.webRestoreMu.Unlock()
		if a.webRestore != nil && a.webRestore.nonce == nonce {
			a.webRestore = nil
		}
	})
	return model.AdminWebRestorePreview{Nonce: nonce, CreatedAt: info.CreatedAt, App: info.App, DB: info.DB, Rows: info.Rows}, nil
}

func (a *App) AdminWebRestoreApply(nonce, owner string) error {
	a.webRestoreMu.Lock()
	defer a.webRestoreMu.Unlock()
	p := a.webRestore
	if p == nil || owner == "" || p.owner != owner || p.nonce != nonce || time.Since(p.pending.at) >= bkPendTTL {
		return errors.New("preview expired")
	}
	if a.cfg == nil || a.cfg.AdminID == 0 || !a.bkMu.TryLock() {
		return errors.New("restore unavailable")
	}
	if a.paused() {
		a.bkMu.Unlock()
		return errors.New("restore busy")
	}
	a.webRestore = nil
	a.restorePhase.Store(phaseWait)
	a.adminRestoreEpoch.Add(1)
	a.restoring.Store(true)
	chatID := a.cfg.AdminID
	a.spawn(func() {
		defer a.bkMu.Unlock()
		a.runRestore(a.bgContext(), chatID, p.pending, "web")
	})
	return nil
}

func (a *App) AdminWebBackup() model.AdminWebBackup {
	c := a.backupCfg()
	out := model.AdminWebBackup{Hours: c.Hours, ChatID: strconv.FormatInt(c.ChatID, 10), PasswordSet: c.Password != "", BotSet: c.BotToken != "", BotHint: model.SecretHint(c.BotToken), BotName: c.BotName, LastAt: c.LastAt}
	if g := a.restoreGuard(); g != nil {
		out.AutoPayHeld, out.RestoreSynced = g.AutoPayHeld, g.Synced
		if g.AutoPayHeld {
			if _, valid := g.RestoreAt(); valid {
				out.RestoreToken = apOnData(g)
			}
		}
	}
	return out
}

func (a *App) AdminWebRestoreAutoPay(ctx context.Context, token string) (bool, error) {
	if len(token) > 128 {
		return false, errors.New("invalid token")
	}
	return a.restoreAutoPayEnable(ctx, token)
}

func (a *App) AdminWebBackupSchedule(ctx context.Context, hours int) error {
	valid := hours == 0
	for _, h := range model.BackupIntervals {
		if hours == h {
			valid = true
		}
	}
	if !valid {
		return errors.New("invalid interval")
	}
	return a.editBackupState(ctx, func(c *model.BackupConfig) { c.Hours = hours })
}

func (a *App) AdminWebBackupPassword(ctx context.Context, password string) error {
	password = strings.TrimSpace(password)
	n := len([]rune(password))
	if n < backupPassMin || n > backupPassMax {
		return errors.New("invalid password")
	}
	return a.editBackupState(ctx, func(c *model.BackupConfig) { c.Password = password })
}

func (a *App) AdminWebBackupDestination(ctx context.Context, rawID string, token *string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
	if err != nil || id > 0 {
		return errors.New("invalid destination")
	}
	if a.cfg == nil || a.cfg.AdminID == 0 {
		return errors.New("administrator unavailable")
	}
	if token != nil {
		v := strings.TrimSpace(*token)
		if v != "" && !botTokenRe.MatchString(v) {
			return errors.New("invalid token")
		}
		token = &v
	}
	_, _, err = a.updateBackupDest(ctx, destChange{chat: &id, token: token}, a.botLang())
	return err
}

func (a *App) AdminWebBackupDownload(ctx context.Context) ([]byte, string, error) {
	password := a.backupCfg().Password
	if password == "" {
		return nil, "", errors.New("backup password required")
	}
	if !a.bkMu.TryLock() {
		return nil, "", errors.New("backup busy")
	}
	defer a.bkMu.Unlock()
	file, info, err := a.makeBackup(ctx, password)
	if err != nil {
		return nil, "", err
	}
	return file, backupFileName(info), nil
}

func (a *App) AdminWebBackupSend() error {
	bc := a.backupCfg()
	if bc.Password == "" || a.cfg == nil || a.cfg.AdminID == 0 {
		return errors.New("backup not configured")
	}
	if !a.bkMu.TryLock() {
		return errors.New("backup busy")
	}
	a.spawn(func() {
		defer a.bkMu.Unlock()
		ctx := a.bgContext()
		if err := a.sendBackupFile(ctx, a.configuredDest(bc), bc.Password, "bk.caption_title"); err != nil {
			a.recordBackgroundAdminAudit(ctx, a.cfg.AdminID, "web", "bk:send_result", telegramAuditFailed)
			a.notify(ctx, a.cfg.AdminID, i18n.T(a.botLang(), "bk.fail", a.errText(err, bc.BotToken)))
			return
		}
		a.markBackupSent(ctx, time.Now())
		a.recordBackgroundAdminAudit(ctx, a.cfg.AdminID, "web", "bk:send_result", telegramAuditOK)
		a.notify(ctx, a.cfg.AdminID, i18n.T(a.botLang(), "bk.sent"))
	})
	return nil
}
