package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebPanel() model.AdminWebPanel {
	s := a.panelSecrets()
	a.mu.Lock()
	var installType string
	if a.botCfg != nil {
		installType = a.botCfg.Panel.InstallType
	}
	a.mu.Unlock()
	return model.AdminWebPanel{URL: s.baseURL, Local: s.local, InstallType: installType, TokenSet: s.token != "", APIKeySet: s.apiKey != "", CookieSet: s.cookie != "", TokenHint: model.SecretHint(s.token), APIKeyHint: model.SecretHint(s.apiKey), CookieHint: model.SecretHint(s.cookie), APIKeyFromEnv: s.fromEnv, SubscriptionDomain: a.subOverride()}
}

func (a *App) AdminWebPanelCheck(ctx context.Context) (int, error) {
	p := a.panelClient()
	if p == nil {
		return 0, errors.New("panel unavailable")
	}
	c, cancel := context.WithTimeout(ctx, panelVerifyTimeout)
	defer cancel()
	return checkPanel(c, p)
}

func (a *App) AdminWebPanelConnection(ctx context.Context, field, raw, rawToken, expected string, force bool) (string, error) {
	if len(raw) > 4096 || len(rawToken) > 4096 {
		return "", errors.New("invalid value")
	}
	var value, token string
	var ok bool
	switch field {
	case "url":
		value, ok = normalizePanelURL(raw)
		field = "panel_url"
		if ok && rawToken != "" {
			token, ok = normalizePanelToken(rawToken)
		}
	case "token":
		if rawToken != "" {
			return "", errors.New("invalid field")
		}
		value, ok = normalizePanelToken(raw)
		field = "panel_token"
	default:
		return "", errors.New("invalid field")
	}
	if !ok {
		return "", errors.New("invalid value")
	}
	a.mu.Lock()
	if a.botCfg == nil {
		a.mu.Unlock()
		return "", errNotConfigured
	}
	cand := a.botCfg.Panel
	a.mu.Unlock()
	previous := cand
	stamp := panelStamp(previous)
	if force && !hmac.Equal([]byte(expected), []byte(stamp)) {
		return "", model.ErrPanelChanged
	}
	applyConnField(&cand, field, value)
	if token != "" {
		cand.APIToken = token
	} else if field == "panel_url" && panelHostChanged(previous, value) {
		return "", model.ErrPanelTokenRequired
	}
	a.joinPanelNetwork(ctx, cand)
	if !force {
		c, cancel := context.WithTimeout(ctx, panelVerifyTimeout)
		_, err := checkPanel(c, a.newPanel(cand))
		cancel()
		if err != nil {
			return stamp, model.ErrPanelVerification
		}
	}
	return "", a.commitPanelCandidate(ctx, previous, cand)
}

func (a *App) AdminWebPanelSecret(ctx context.Context, field, raw string) error {
	value := strings.TrimSpace(raw)
	if len(value) > 4096 {
		return errors.New("invalid value")
	}
	if field != "api_key" && field != "cookie" {
		return errors.New("invalid field")
	}
	if field == "api_key" && value != "" && a.caddyKeyFromEnv() {
		return errors.New("key supplied by environment")
	}
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	if a.botCfg == nil || a.store == nil {
		a.mu.Unlock()
		return errNotConfigured
	}
	rawCfg, err := a.botCfg.SnapshotJSON()
	if err != nil {
		a.mu.Unlock()
		return err
	}
	cfg, err := model.ConfigFromJSON(rawCfg)
	if err != nil || cfg == nil {
		a.mu.Unlock()
		return errNotConfigured
	}
	if field == "api_key" {
		cfg.Panel.APIKey = value
	} else {
		cfg.Panel.Cookie = value
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		a.mu.Unlock()
		return err
	}
	a.botCfg.Panel = cfg.Panel
	a.mu.Unlock()
	a.rebuildPanel()
	return nil
}

var errPanelChanged = model.ErrPanelChanged

var panelStampKey = func() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}()

func panelStamp(p model.PanelConfig) string {
	raw, _ := json.Marshal(p)
	m := hmac.New(sha256.New, panelStampKey)
	m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}
