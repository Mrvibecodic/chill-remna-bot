package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/platega"
)

func (a *App) AdminWebHeleketProbe(ctx context.Context) (int, []string, error) {
	return a.heleketProbeCore(ctx)
}

func (a *App) AdminWebGateway(kind string) (model.AdminGatewaySettings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out model.AdminGatewaySettings
	if a.botCfg == nil {
		return out, errors.New("unavailable")
	}
	switch kind {
	case "yookassa":
		c := a.botCfg.YooKassa
		out = model.AdminGatewaySettings{Enabled: c.Enabled, Identifier: c.ShopID, SecretSet: c.SecretKey != "", SecretHint: model.SecretHint(c.SecretKey), ReturnURL: c.ReturnURL, Currency: c.Currency, AutoPay: c.AutoPay, AutoPayDays: c.AutoPayDays}
	case "cryptobot":
		c := a.botCfg.CryptoBot
		out = model.AdminGatewaySettings{Enabled: c.Enabled, SecretSet: c.Token != "", SecretHint: model.SecretHint(c.Token), Asset: c.Asset}
	case "platega":
		c := a.botCfg.Platega
		out = model.AdminGatewaySettings{Enabled: c.Enabled, Identifier: c.MerchantID, SecretSet: c.Secret != "", SecretHint: model.SecretHint(c.Secret), ReturnURL: c.ReturnURL, Method: c.Method}
	case "heleket":
		c := a.botCfg.Heleket
		out = model.AdminGatewaySettings{Enabled: c.Enabled, Identifier: c.MerchantID, SecretSet: c.APIKey != "", SecretHint: model.SecretHint(c.APIKey), ReturnURL: c.ReturnURL, Asset: c.ToCurrency, Subtract: c.SubtractOrDefault(), Lifetime: c.LifetimeOrDefault() / 60}
	case "tribute":
		c := a.botCfg.Tribute
		out = model.AdminGatewaySettings{Enabled: c.Enabled, SecretSet: c.APIKey != "", SecretHint: model.SecretHint(c.APIKey), ReturnURL: c.PayURL}
	default:
		return out, errors.New("unknown gateway")
	}
	return out, nil
}
func (a *App) AdminWebSetGateway(ctx context.Context, kind string, q model.AdminGatewayUpdate) error {
	if kind != "yookassa" && kind != "cryptobot" && kind != "platega" && kind != "heleket" && kind != "tribute" {
		return errors.New("unknown gateway")
	}
	if q.ReturnURL != nil && strings.TrimSpace(*q.ReturnURL) != "" {
		u := strings.TrimSpace(*q.ReturnURL)
		valid := validGatewayReturnURL(u)
		if kind == "heleket" {
			valid = hlValidReturnURL(u)
		}
		if kind == "tribute" {
			valid = validButtonURL(u)
		}
		if !valid {
			return errors.New("invalid return URL")
		}
	}
	if q.Currency != nil && !validCurrencyInput(*q.Currency) {
		return errors.New("invalid currency")
	}
	if q.AutoPayDays != nil && (*q.AutoPayDays < 0 || *q.AutoPayDays > 14) {
		return errors.New("invalid auto pay days")
	}
	if q.Method != nil && *q.Method != platega.MethodCards && *q.Method != platega.MethodSBP && *q.Method != platega.MethodChoice {
		return errors.New("invalid method")
	}
	if q.Subtract != nil && (*q.Subtract < 0 || *q.Subtract > 100) {
		return errors.New("invalid commission")
	}
	if q.Lifetime != nil && (*q.Lifetime < model.HeleketMinLifetime/60 || *q.Lifetime > model.HeleketMaxLifetime/60) {
		return errors.New("invalid lifetime")
	}
	if kind == "heleket" && q.Asset != nil {
		asset := strings.ToUpper(strings.TrimSpace(*q.Asset))
		if asset != "" && !a.hlCryptoCode(ctx, asset) {
			return errors.New("invalid currency")
		}
	}
	for _, v := range []*string{q.Identifier, q.Secret, q.ReturnURL, q.Currency, q.Asset} {
		if v != nil && len(*v) > 4096 {
			return errors.New("value too long")
		}
	}
	return a.editGatewayConfig(ctx, kind, func(cfg *model.BotConfig) {
		applyGatewayUpdate(cfg, kind, q)
	})
}

func applyGatewayUpdate(cfg *model.BotConfig, kind string, q model.AdminGatewayUpdate) {
	switch kind {
	case "yookassa":
		c := &cfg.YooKassa
		if q.Enabled != nil {
			c.Enabled = *q.Enabled
		}
		if q.Identifier != nil {
			c.ShopID = strings.TrimSpace(*q.Identifier)
		}
		if q.Secret != nil {
			c.SecretKey = strings.TrimSpace(*q.Secret)
		}
		if q.ReturnURL != nil {
			c.ReturnURL = strings.TrimSpace(*q.ReturnURL)
		}
		if q.Currency != nil {
			c.Currency = strings.TrimSpace(*q.Currency)
		}
		if q.AutoPay != nil {
			c.AutoPay = *q.AutoPay
		}
		if q.AutoPayDays != nil {
			c.AutoPayDays = *q.AutoPayDays
		}
	case "cryptobot":
		c := &cfg.CryptoBot
		if q.Enabled != nil {
			c.Enabled = *q.Enabled
		}
		if q.Secret != nil {
			c.Token = strings.TrimSpace(*q.Secret)
		}
		if q.Asset != nil {
			c.Asset = strings.ToUpper(strings.TrimSpace(*q.Asset))
		}
	case "platega":
		c := &cfg.Platega
		if q.Enabled != nil {
			c.Enabled = *q.Enabled
		}
		if q.Identifier != nil {
			c.MerchantID = strings.TrimSpace(*q.Identifier)
		}
		if q.Secret != nil {
			c.Secret = strings.TrimSpace(*q.Secret)
		}
		if q.ReturnURL != nil {
			c.ReturnURL = strings.TrimSpace(*q.ReturnURL)
		}
		if q.Method != nil {
			c.Method = *q.Method
		}
	case "heleket":
		c := &cfg.Heleket
		if q.Enabled != nil {
			c.Enabled = *q.Enabled
		}
		if q.Identifier != nil {
			c.MerchantID = strings.TrimSpace(*q.Identifier)
		}
		if q.Secret != nil {
			c.APIKey = strings.TrimSpace(*q.Secret)
		}
		if q.ReturnURL != nil {
			c.ReturnURL = strings.TrimSpace(*q.ReturnURL)
		}
		if q.Asset != nil {
			c.ToCurrency = strings.ToUpper(strings.TrimSpace(*q.Asset))
		}
		if q.Subtract != nil {
			v := *q.Subtract
			c.Subtract = &v
		}
		if q.Lifetime != nil {
			c.Lifetime = *q.Lifetime * 60
		}
	case "tribute":
		c := &cfg.Tribute
		if q.Enabled != nil {
			c.Enabled = *q.Enabled
		}
		if q.Secret != nil {
			c.APIKey = strings.TrimSpace(*q.Secret)
		}
		if q.ReturnURL != nil {
			c.PayURL = strings.TrimSpace(*q.ReturnURL)
		}
	}
}

func (a *App) editGatewayConfig(ctx context.Context, kind string, apply func(*model.BotConfig)) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errStorageUnavailable
	}
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	apply(cfg)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	switch kind {
	case "yookassa":
		a.botCfg.YooKassa = cfg.YooKassa
	case "cryptobot":
		a.botCfg.CryptoBot = cfg.CryptoBot
	case "platega":
		a.botCfg.Platega = cfg.Platega
	case "heleket":
		a.botCfg.Heleket = cfg.Heleket
	case "tribute":
		a.botCfg.Tribute = cfg.Tribute
	}
	return nil
}

func (a *App) telegramGatewaySaved(ctx context.Context, chatID int64, err error) bool {
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "err.storage"))
		return false
	}
	return true
}
