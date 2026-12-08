package app

import (
	"context"
	"errors"
	"slices"

	"remnabot/internal/model"
)

func (a *App) AdminWebReminders() model.RemindersConfig { return a.remindersCfg() }

func (a *App) AdminWebSetReminders(ctx context.Context, next model.RemindersConfig) error {
	if next.TrialDaysBefore < 0 || len(next.DaysList) > len(model.ReminderWindows) {
		return errors.New("invalid reminders")
	}
	seen := map[int]bool{}
	for _, day := range next.DaysList {
		if !slices.Contains(model.ReminderWindows, day) || seen[day] {
			return errors.New("invalid reminder day")
		}
		seen[day] = true
	}
	next.Init = true
	next.DaysList = append([]int(nil), next.DaysList...)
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
	cfg.Reminders = next
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Reminders = next
	return nil
}
