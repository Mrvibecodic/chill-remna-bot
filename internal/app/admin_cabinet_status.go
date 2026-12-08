package app

import (
	"context"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebSystemStatus(ctx context.Context) model.AdminSystemStatus {
	var out model.AdminSystemStatus
	a.mu.Lock()
	out.Configured = a.installed()
	panel := a.panel
	if out.Configured {
		out.Database = a.botCfg.DBKind
		out.PanelMode = a.botCfg.Panel.Mode
		out.Methods = enabledMethods(a.botCfg)
	}
	a.mu.Unlock()
	out.Resources = resourceStats()
	if !out.Configured || panel == nil {
		return out
	}
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	count, err := panel.SystemStats(check)
	if err == nil {
		out.PanelAvailable, out.PanelUsers = true, count
	}
	return out
}
