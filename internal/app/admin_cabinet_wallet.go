package app

import (
	"context"
	"errors"
	"strconv"

	"remnabot/internal/model"
)

func (a *App) AdminWebWallet(ctx context.Context) (model.AdminWebWallet, error) {
	var out model.AdminWebWallet
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	held, holders, err := st.BalanceHeld(ctx)
	if err != nil {
		return out, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return out, errors.New("configuration unavailable")
	}
	c := a.botCfg.Wallet
	if !c.Init {
		c.TopUp = true
	}
	out.TopUp = c.TopUp
	out.HideForecast = c.HideForecast
	out.HeldKopecks = strconv.FormatInt(held, 10)
	out.Holders = holders
	return out, nil
}

func (a *App) AdminWebSetWallet(ctx context.Context, topUp, hideForecast bool) error {
	return a.editWalletConfig(ctx, func(wallet *model.WalletConfig) {
		wallet.TopUp = topUp
		wallet.HideForecast = hideForecast
	})
}

func (a *App) editWalletConfig(ctx context.Context, edit func(*model.WalletConfig)) error {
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
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	cfg.NormalizeWallet()
	edit(&cfg.Wallet)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Wallet = cfg.Wallet
	return nil
}
