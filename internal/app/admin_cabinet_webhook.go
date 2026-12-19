package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebWebhookGuide() model.AdminWebhookGuide {
	container, port, host, paths := a.webhookGuideValues()
	return model.AdminWebhookGuide{
		Container: container, Port: port, Host: host, Paths: paths,
		Caddy: fmt.Sprintf("%s {\n    reverse_proxy %s:%s\n}", host, container, port),
		Nginx: fmt.Sprintf("location / {\n    proxy_pass http://%s:%s;\n    proxy_set_header Host $host;\n    proxy_set_header X-Forwarded-Proto $scheme;\n    proxy_set_header X-Forwarded-For $remote_addr;\n    client_max_body_size 51m;\n}", container, port),
	}
}

func (a *App) AdminWebWebhook() model.AdminWebWebhook {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AdminWebWebhook{}
	}
	w := a.botCfg.Webhook
	return model.AdminWebWebhook{ListenAddr: w.ListenAddr, PublicBaseURL: w.PublicBaseURL, EffectiveBaseURL: a.publicBaseURLLocked(), Domain: w.Domain, TLS: w.TLS, SecretSet: w.RemnawaveSecret != "", SecretHint: model.SecretHint(w.RemnawaveSecret)}
}

func (a *App) AdminWebSetWebhook(ctx context.Context, base, domain string, tls bool, secret *string) error {
	base, domain = strings.TrimSpace(base), strings.TrimSpace(domain)
	if len(base) > 2048 || len(domain) > 512 || (secret != nil && len(*secret) > 2048) {
		return errors.New("invalid settings")
	}
	if base != "" {
		base = normalizeBaseURL(base)
		if !validBaseURL(base) {
			return errors.New("invalid public URL")
		}
	}
	if domain != "" {
		domain = cleanDomain(domain)
		if domain == "" {
			return errors.New("invalid domain")
		}
	}
	return a.editWebhookSettings(ctx, func(w *model.WebhookConfig) {
		w.PublicBaseURL, w.Domain, w.TLS = base, domain, tls
		if secret != nil {
			w.RemnawaveSecret = strings.TrimSpace(*secret)
		}
	})
}

func (a *App) editWebhookSettings(ctx context.Context, edit func(*model.WebhookConfig)) error {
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
	edit(&cfg.Webhook)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Webhook = cfg.Webhook
	return nil
}

func (a *App) AdminWebSetWebhookPort(ctx context.Context, addr string) error {
	return a.startWebhookPortChange(ctx, addr, "web")
}

func (a *App) startWebhookPortChange(ctx context.Context, addr, source string) error {
	addr, ok := normalizeListenAddr(addr)
	if !ok {
		return errors.New("invalid address")
	}
	if a.cfg == nil || a.cfg.AdminID == 0 || !a.webhookApplyActive.CompareAndSwap(false, true) {
		return errors.New("operation unavailable")
	}
	if !a.enterWork() {
		a.webhookApplyActive.Store(false)
		return errRestoring
	}
	if err := a.editWebhookSettings(ctx, func(w *model.WebhookConfig) { w.ListenAddr = addr }); err != nil {
		a.leaveWork()
		a.webhookApplyActive.Store(false)
		return err
	}
	a.spawn(func() {
		defer a.leaveWork()
		defer a.webhookApplyActive.Store(false)
		bg := a.bgContext()
		status := a.applyBotPort(bg, a.cfg.AdminID)
		a.recordBackgroundAdminAudit(bg, a.cfg.AdminID, source, "wh:port_result", status)
	})
	return nil
}

func (a *App) AdminWebApplyWebhook() error {
	if a.cfg == nil || a.cfg.AdminID == 0 || a.ctl == nil || !a.ctl.Available() {
		return errors.New("operation unavailable")
	}
	a.mu.Lock()
	ready := a.botCfg != nil && a.botCfg.Webhook.TLS && a.botCfg.Webhook.Domain != ""
	a.mu.Unlock()
	if !ready || !a.webhookApplyActive.CompareAndSwap(false, true) {
		return errors.New("operation unavailable")
	}
	if !a.enterWork() {
		a.webhookApplyActive.Store(false)
		return errRestoring
	}
	a.spawn(func() {
		defer a.leaveWork()
		defer a.webhookApplyActive.Store(false)
		bg := a.bgContext()
		status := a.applyWebhookServer(bg, a.cfg.AdminID)
		a.recordBackgroundAdminAudit(bg, a.cfg.AdminID, "web", "wh:apply_result", status)
	})
	return nil
}
