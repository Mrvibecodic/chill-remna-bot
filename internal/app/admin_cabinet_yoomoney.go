package app

import (
	"context"
	"errors"
	"remnabot/internal/model"
	"remnabot/internal/yoomoney"
	"strings"
)

func (a *App) AdminWebYooMoney() model.AdminYooMoneySettings {
	c := a.ymConfig()
	return model.AdminYooMoneySettings{Enabled: c.Enabled, Receiver: c.Receiver, NotifySecretSet: c.NotifySecret != "", NotifySecretHint: model.SecretHint(c.NotifySecret), TokenSet: c.Token != "", TokenHint: model.SecretHint(c.Token), ClientID: c.ClientID, ClientSecretSet: c.ClientSecret != "", ClientSecretHint: model.SecretHint(c.ClientSecret), PayType: yoomoney.PayTypeOrDefault(c.PayType), ReturnURL: c.ReturnURL}
}
func (a *App) AdminWebYooMoneyAuthURL() (string, error) {
	c := a.ymConfig()
	base := a.publicBaseURL()
	if base == "" || c.ClientID == "" || c.Receiver == "" {
		return "", errors.New("configuration incomplete")
	}
	return base + "/webhook/yoomoney/auth?s=" + a.ymArmAuth(), nil
}
func (a *App) AdminWebYooMoneyVerify(ctx context.Context) (string, error) {
	account, msg := a.ymWalletCheck(ctx, a.botLang(), a.ymConfig())
	if msg != "" {
		return "", errors.New("wallet verification failed")
	}
	return account, nil
}
func (a *App) AdminWebSetYooMoney(ctx context.Context, q model.AdminYooMoneyUpdate) error {
	old := a.ymConfig()
	next := old
	if q.Enabled != nil {
		next.Enabled = *q.Enabled
	}
	if q.Receiver != nil {
		v := strings.TrimSpace(*q.Receiver)
		if !validYMReceiver(v) {
			return errors.New("invalid receiver")
		}
		next.Receiver = v
	}
	validSecret := func(v string) bool {
		return v != "" && !hasInvisible(v) && !strings.ContainsAny(v, " \t\n") && len(v) <= 512
	}
	for _, v := range []*string{q.NotifySecret, q.Token, q.ClientID, q.ClientSecret} {
		if v != nil && !validSecret(strings.TrimSpace(*v)) {
			return errors.New("invalid value")
		}
	}
	if q.NotifySecret != nil {
		next.NotifySecret = strings.TrimSpace(*q.NotifySecret)
	}
	if q.Token != nil {
		next.Token = strings.TrimSpace(*q.Token)
	}
	if q.ClientID != nil {
		next.ClientID = strings.TrimSpace(*q.ClientID)
	}
	if q.ClientSecret != nil {
		next.ClientSecret = strings.TrimSpace(*q.ClientSecret)
	}
	if q.PayType != nil {
		if *q.PayType != yoomoney.PayTypeCard && *q.PayType != yoomoney.PayTypeWallet {
			return errors.New("invalid payment type")
		}
		next.PayType = *q.PayType
	}
	if q.ReturnURL != nil {
		v := strings.TrimSpace(*q.ReturnURL)
		if v != "" && !validGatewayReturnURL(v) {
			return errors.New("invalid return URL")
		}
		next.ReturnURL = v
	}
	if next.Enabled {
		if !next.Ready() {
			return errors.New("not ready")
		}
		if !old.Enabled || next.Receiver != old.Receiver || next.Token != old.Token {
			if _, msg := a.ymWalletCheck(ctx, a.botLang(), next); msg != "" {
				return errors.New("wallet verification failed")
			}
		}
	}
	return a.saveYooMoneyConfig(ctx, old, next)
}

func (a *App) saveYooMoneyConfig(ctx context.Context, old, next model.YooMoneyConfig) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("storage unavailable")
	}
	if a.botCfg.YooMoney != old {
		return errors.New("settings changed")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.YooMoney = next
	if err = a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.YooMoney = next
	return nil
}
