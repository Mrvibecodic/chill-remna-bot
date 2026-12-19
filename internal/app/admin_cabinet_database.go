package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) AdminWebDatabaseStatus() model.AdminDatabaseStatus {
	canProvision := a.ctl != nil && a.ctl.Available()
	a.mu.Lock()
	defer a.mu.Unlock()
	info := model.AdminDatabaseStatus{Stage: a.webDatabaseStage, PostgresProvisionAvailable: canProvision}
	if a.store != nil {
		info.Kind = a.store.Kind()
	}
	if a.cfg != nil {
		info.PostgresConfigured = a.cfg.DatabaseURL != ""
	}
	return info
}

func (a *App) AdminWebSwitchDatabase(expected, kind, dsn string) error {
	if expected == kind {
		return errors.New("invalid database choice")
	}
	dsn, err := a.adminDatabaseDSN(expected, kind, dsn)
	if err != nil {
		return err
	}
	return a.startAdminDatabaseTransition(expected, kind, dsn, nil)
}

func (a *App) adminDatabaseDSN(expected, kind, dsn string) (string, error) {
	if a.cfg == nil || (kind != model.DBSQLite && kind != model.DBPostgres) ||
		(expected != model.DBSQLite && expected != model.DBPostgres) {
		return "", errors.New("invalid database choice")
	}
	dsn = strings.TrimSpace(dsn)
	if kind == model.DBSQLite && dsn != "" {
		return "", errors.New("custom SQLite paths are not supported")
	}
	if dsn == "" {
		if kind == expected {
			return "", nil
		}
		dsn = a.dsnForEnv(kind)
		if dsn == "" {
			return "", errors.New("database destination unavailable")
		}
		return dsn, nil
	}
	u, err := url.Parse(dsn)
	if err != nil || len(dsn) > 2048 || u.Hostname() == "" ||
		(u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Fragment != "" {
		return "", errors.New("invalid PostgreSQL connection URL")
	}
	if kind == expected && dsn == a.storeDSN() {
		return "", nil
	}
	return dsn, nil
}

func (a *App) startAdminDatabaseTransition(expected, kind, dsn string, change *verifiedPanelChange) error {
	if !a.bkMu.TryLock() {
		return errors.New("database transition unavailable")
	}
	source := a.storeRef()
	if source == nil || source.Kind() != expected || a.paused() {
		a.bkMu.Unlock()
		return errors.New("database changed or maintenance in progress")
	}
	a.setWebDatabaseStage("waiting")
	a.restorePhase.Store(phaseWait)
	a.restoring.Store(true)
	a.spawn(func() {
		defer a.bkMu.Unlock()
		defer a.endRestore()
		ctx, cancel := context.WithTimeout(a.bgContext(), 10*time.Minute)
		defer cancel()
		if !a.waitQuiet(ctx) {
			a.finishWebDatabaseMigration(ctx, "busy")
			return
		}
		if a.storeRef() != source {
			a.finishWebDatabaseMigration(ctx, "changed")
			return
		}
		if change != nil {
			a.setWebDatabaseStage("checking_panel")
			checkCtx, stopCheck := context.WithTimeout(ctx, panelVerifyTimeout)
			a.joinPanelNetwork(checkCtx, change.next)
			change.client = a.newPanel(change.next)
			_, err := checkPanel(checkCtx, change.client)
			stopCheck()
			if err != nil {
				a.finishWebDatabaseMigration(ctx, "panel_failed")
				return
			}
			if change.provisionPostgres != nil {
				a.setWebDatabaseStage("provisioning")
				dsn, err = change.provisionPostgres(ctx)
				if err != nil || dsn == "" {
					a.finishWebDatabaseMigration(ctx, "provision_failed")
					return
				}
			}
		}
		if dsn != "" {
			a.setWebDatabaseStage("copying")
		}
		if err := a.switchStoreAndPanel(ctx, kind, dsn, change); err != nil {
			// The database driver can include connection credentials in errors.
			stage := "failed"
			if errors.Is(err, errDatabaseTargetCopied) {
				stage = "copied"
			}
			a.finishWebDatabaseMigration(ctx, stage)
			return
		}
		a.finishWebDatabaseMigration(ctx, "done")
	})
	return nil
}

type verifiedPanelChange struct {
	previous          model.PanelConfig
	next              model.PanelConfig
	client            *remnawave.Client
	provisionPostgres func(context.Context) (string, error)
}

func (a *App) AdminWebReconfigure(q model.AdminReconfigure) error {
	if !q.Confirm {
		return errors.New("reconfiguration requires confirmation")
	}
	var dsn string
	var provision func(context.Context) (string, error)
	if q.ProvisionPostgres {
		if q.Expected != model.DBSQLite || q.Kind != model.DBPostgres || strings.TrimSpace(q.DSN) != "" ||
			a.ctl == nil || !a.ctl.Available() {
			return errors.New("managed PostgreSQL unavailable")
		}
		provision = a.ctl.ProvisionPostgres
	} else {
		var err error
		dsn, err = a.adminDatabaseDSN(q.Expected, q.Kind, q.DSN)
		if err != nil {
			return err
		}
	}
	a.mu.Lock()
	if a.botCfg == nil || !a.botCfg.Installed {
		a.mu.Unlock()
		return errNotConfigured
	}
	previous := a.botCfg.Panel
	a.mu.Unlock()
	next, err := a.adminPanelCandidate(previous, q.Panel)
	if err != nil {
		return err
	}
	return a.startAdminDatabaseTransition(q.Expected, q.Kind, dsn, &verifiedPanelChange{
		previous: previous, next: next, provisionPostgres: provision,
	})
}

func (a *App) adminPanelCandidate(previous, next model.PanelConfig) (model.PanelConfig, error) {
	invalid := errors.New("invalid panel configuration")
	for _, value := range []string{next.BaseURL, next.APIToken, next.APIKey, next.Cookie} {
		if len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
			return model.PanelConfig{}, invalid
		}
	}
	next.APIKey = strings.TrimSpace(next.APIKey)
	next.Cookie = strings.TrimSpace(next.Cookie)
	switch next.Mode {
	case model.ModeLocal:
		if next.BaseURL != "" || next.InstallType != "" || next.APIKey != "" || next.Cookie != "" {
			return model.PanelConfig{}, invalid
		}
		next.BaseURL = remnawave.LocalBaseURL
	case model.ModeRemote:
		address, ok := normalizePanelURL(next.BaseURL)
		if !ok || address == remnawave.LocalBaseURL {
			return model.PanelConfig{}, invalid
		}
		next.BaseURL = address
		switch next.InstallType {
		case model.InstallDocs:
			if next.Cookie != "" || a.caddyKeyFromEnv() && next.APIKey != "" {
				return model.PanelConfig{}, invalid
			}
		case model.InstallEGames:
			if next.APIKey != "" {
				return model.PanelConfig{}, invalid
			}
		default:
			return model.PanelConfig{}, invalid
		}
	default:
		return model.PanelConfig{}, invalid
	}
	sameAddress := previous.Mode == next.Mode && (next.Mode == model.ModeLocal || previous.BaseURL == next.BaseURL)
	sameInstall := next.Mode == model.ModeLocal || previous.InstallType == next.InstallType || previous.InstallType == "" && next.InstallType == model.InstallDocs
	if sameAddress && sameInstall {
		if strings.TrimSpace(next.APIToken) == "" {
			next.APIToken = previous.APIToken
		}
		if next.InstallType == model.InstallDocs && next.APIKey == "" && !a.caddyKeyFromEnv() {
			next.APIKey = previous.APIKey
		}
		if next.InstallType == model.InstallEGames && next.Cookie == "" {
			next.Cookie = previous.Cookie
		}
	}
	token, ok := normalizePanelToken(next.APIToken)
	if !ok {
		return model.PanelConfig{}, invalid
	}
	next.APIToken = token
	return next, nil
}

// The current config and panel are published together while a.mu is held.
func (a *App) publishPanelChange(change *verifiedPanelChange) {
	if a.panel != nil {
		change.client.ImportLogs(a.panel.Logs())
	}
	a.botCfg.Panel = change.next
	a.panel = change.client
	a.subMu.Lock()
	a.subCache = nil
	a.subMu.Unlock()
	for _, ui := range a.ui {
		ui.panelSyncDone = false
	}
}

func (a *App) finishWebDatabaseMigration(ctx context.Context, stage string) {
	a.setWebDatabaseStage(stage)
	status := 409
	if stage == "done" {
		status = 200
	} else if stage == "copied" {
		status = 207
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := a.AdminWebRecordAudit(auditCtx, a.cfg.AdminID, "database:result", "", status); err != nil {
		a.log.Warn("database migration result not written to admin audit")
	}
}

func (a *App) setWebDatabaseStage(stage string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.webDatabaseStage = stage
}
