package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebUserCabinet() (model.AdminWebUserCabinet, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AdminWebUserCabinet{}, errors.New("configuration unavailable")
	}
	copy := *a.botCfg
	copy.NormalizeCabinet()
	c := copy.Cabinet
	return model.AdminWebUserCabinet{Enabled: c.Enabled, Path: c.Path, Approval: c.Approval, Title: c.Title, Description: c.Desc, Favicon: c.Favicon, AntiFP: c.AntiFP, TGLoginNew: c.TGLoginNew, ChatSrc: c.ChatSrc, ChatAll: c.ChatAll}, nil
}

func (a *App) AdminWebSetUserCabinet(ctx context.Context, in model.AdminWebUserCabinet) error {
	switch in.Approval {
	case model.CabinetApprovalOff, model.CabinetApprovalTG, model.CabinetApprovalEmail, model.CabinetApprovalAll:
	default:
		return errors.New("invalid approval")
	}
	if len(in.Path) > 256 || len(in.Title) > 500 || len(in.Description) > 4096 || len(in.Favicon) > 2048 {
		return errors.New("invalid settings")
	}
	if strings.TrimSpace(in.ChatSrc) != "" {
		src, ok := parseChatSrc(in.ChatSrc)
		if !ok {
			return errors.New("invalid chat script")
		}
		in.ChatSrc = src
	} else {
		in.ChatSrc = ""
		in.ChatAll = false
	}
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	if a.botCfg == nil || a.store == nil {
		a.mu.Unlock()
		return errors.New("configuration unavailable")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		a.mu.Unlock()
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		a.mu.Unlock()
		return errors.New("configuration unavailable")
	}
	cfg.NormalizeCabinet()
	c := &cfg.Cabinet
	c.Enabled, c.Path, c.Approval = in.Enabled, strings.TrimSpace(in.Path), in.Approval
	c.Title, c.Desc, c.Favicon = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), strings.TrimSpace(in.Favicon)
	c.AntiFP, c.TGLoginNew, c.ChatSrc, c.ChatAll = in.AntiFP, in.TGLoginNew, in.ChatSrc, in.ChatAll
	cfg.NormalizeCabinet()
	if model.AdminPathShadows(cfg.AdminCabinet.PagePath(), c.Path) {
		a.mu.Unlock()
		return errors.New("path overlaps the admin cabinet")
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		a.mu.Unlock()
		return err
	}
	a.botCfg.Cabinet = cfg.Cabinet
	a.mu.Unlock()
	if in.Enabled {
		a.ensureFlagsAsync(a.bgContext())
	}
	return nil
}

func (a *App) AdminWebRevokeUserCabinetSessions(ctx context.Context) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("configuration unavailable")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.Cabinet.SessionVer++
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Cabinet.SessionVer = cfg.Cabinet.SessionVer
	return nil
}
