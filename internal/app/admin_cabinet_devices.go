package app

import (
	"context"
	"errors"

	"remnabot/internal/model"
)

func (a *App) AdminWebDevices() model.DevicesConfig { return a.devicesConfig() }

func (a *App) AdminWebSetDevices(ctx context.Context, next model.DevicesConfig) error {
	return a.editDeviceDisplay(ctx, func(d *model.DevicesConfig) { *d = next })
}

func (a *App) editDeviceDisplay(ctx context.Context, edit func(*model.DevicesConfig)) error {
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
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	cfg.NormalizeDevices()
	edit(&cfg.Devices)
	cfg.Devices.Init, cfg.Devices.UAInit = true, true
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Devices = cfg.Devices
	return nil
}
