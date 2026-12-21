package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"remnabot/internal/model"
)

func (a *App) AdminWebUpdates() (model.AdminWebUpdates, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AdminWebUpdates{}, errors.New("configuration unavailable")
	}
	c := a.botCfg.UpdateCheck
	channel := "stable"
	if c.Channel == "dev" {
		channel = "dev"
	}
	current := ""
	if a.cfg != nil {
		current = a.cfg.Commit
	}
	return model.AdminWebUpdates{Enabled: c.Enabled, Channel: channel, ChannelChosen: c.ChannelChosen,
		Current: current, Running: a.updateActive.Load(), Last: a.lastUpdate.Load()}, nil
}

// AdminWebKeepSessions — бот останавливается для обновления (маркер ещё на
// месте): сеансы админки переносятся в новый процесс.
func (a *App) AdminWebKeepSessions() bool {
	if a.cfg == nil || a.cfg.DataDir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(a.cfg.DataDir, "update.pending"))
	return err == nil
}

func (a *App) AdminWebCheckUpdate(ctx context.Context) (model.AdminWebUpdateCheck, error) {
	var result model.AdminWebUpdateCheck
	settings, err := a.AdminWebUpdates()
	if err != nil || !settings.ChannelChosen || a.cfg == nil {
		return result, errors.New("update channel unavailable")
	}
	branch := channelBranch(settings.Channel)
	latest, err := a.latestBuiltSHA(ctx, branch)
	if err != nil || latest == "" {
		return result, errors.New("update check unavailable")
	}
	result.Current, result.Latest = a.cfg.Commit, latest
	result.UpToDate = matchSHA(result.Current, latest)
	result.Changes = []string{}
	if !result.UpToDate {
		commits, _ := a.fetchCommits(ctx, branch)
		news := sliceBetween(commits, result.Current, latest)
		if len(news) == 0 && len(commits) > 0 {
			news = commits[:1]
		}
		if len(news) > 15 {
			news = news[:15]
		}
		for _, commit := range news {
			result.Changes = append(result.Changes, firstLine(commit.Commit.Message))
		}
	}
	return result, nil
}

func (a *App) AdminWebStartUpdate(ctx context.Context) error {
	if a.cfg == nil || a.cfg.AdminID == 0 || !a.channelChosen() || a.paused() {
		return errors.New("update unavailable")
	}
	if !a.startWebUpdate(ctx) {
		return errors.New("update unavailable or running")
	}
	return nil
}

func (a *App) AdminWebSetUpdates(ctx context.Context, enabled bool, channel string) error {
	if channel != "stable" && channel != "dev" {
		return errors.New("invalid channel")
	}
	return a.editUpdateCheck(ctx, func(c *model.UpdateCheckConfig) {
		if c.Channel != channel || !c.ChannelChosen {
			c.LastSeenAt, c.SeenFrom = "", ""
		}
		c.Enabled, c.Init, c.Channel, c.ChannelChosen = enabled, true, channel, true
	})
}

func (a *App) editUpdateCheck(ctx context.Context, edit func(*model.UpdateCheckConfig)) error {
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
	edit(&cfg.UpdateCheck)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.UpdateCheck = cfg.UpdateCheck
	return nil
}
