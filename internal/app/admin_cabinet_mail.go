package app

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebMail() model.AdminWebMail {
	cfg := model.BotConfig{Mail: a.mailCfg()}
	cfg.NormalizeMail()
	m := cfg.Mail
	return model.AdminWebMail{Enabled: m.Enabled, Mode: m.Mode, From: m.From, FromName: m.FromName, Host: m.Host, Port: m.Port, User: m.User, TLS: m.TLS, APIURL: m.APIURL, PasswordSet: m.Password != "", APIKeySet: m.APIKey != "", APIKeyHint: model.SecretHint(m.APIKey), Ready: m.MailReady()}
}

func (a *App) AdminWebTestMail(ctx context.Context) error {
	return a.sendMailTest(ctx, a.mailCfg(), a.botLang())
}

func (a *App) AdminWebSetMail(ctx context.Context, q model.AdminWebMail, password, apiKey *string) error {
	if q.Mode != model.MailModeSMTP && q.Mode != model.MailModeAPI {
		return errors.New("invalid mode")
	}
	if q.TLS != model.MailTLSStartTLS && q.TLS != model.MailTLSImplicit && q.TLS != model.MailTLSNone {
		return errors.New("invalid TLS")
	}
	if q.Port < 1 || q.Port > 65535 {
		return errors.New("invalid port")
	}
	for _, v := range []string{q.From, q.FromName, q.Host, q.User, q.APIURL} {
		if len(v) > 2048 {
			return errors.New("invalid value")
		}
	}
	if (password != nil && len(*password) > 2048) || (apiKey != nil && len(*apiKey) > 2048) {
		return errors.New("invalid secret")
	}
	if q.APIURL != "" {
		u, err := url.Parse(strings.TrimSpace(q.APIURL))
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return errors.New("invalid API URL")
		}
	}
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
	m := &cfg.Mail
	prev := *m
	m.Enabled, m.Mode, m.From, m.FromName, m.Host, m.Port, m.User, m.TLS, m.APIURL = q.Enabled, q.Mode, q.From, q.FromName, q.Host, q.Port, q.User, q.TLS, q.APIURL
	dropMovedMailSecrets(prev, m)
	if password != nil {
		m.Password = strings.TrimSpace(*password)
	}
	if apiKey != nil {
		m.APIKey = strings.TrimSpace(*apiKey)
	}
	cfg.NormalizeMail()
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Mail = cfg.Mail
	return nil
}

// dropMovedMailSecrets снимает пароль SMTP и ключ API, если сменился сервер,
// которому они предназначались.
func dropMovedMailSecrets(prev model.MailConfig, m *model.MailConfig) {
	if mailHostKey(prev.Host) != mailHostKey(m.Host) {
		m.Password = ""
	}
	if mailAPIHostKey(prev.APIURL) != mailAPIHostKey(m.APIURL) {
		m.APIKey = ""
	}
}

func mailHostKey(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func mailAPIHostKey(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return strings.ToLower(u.Scheme) + "://" + strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") + ":" + u.Port()
}
