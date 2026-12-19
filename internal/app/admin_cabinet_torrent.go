package app

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/model"
)

func (a *App) AdminWebTorrentCounts(ctx context.Context) (int, int, error) {
	st := a.storeRef()
	if st == nil {
		return 0, 0, errors.New("storage unavailable")
	}
	total, err := st.CountTorrentReportsAll(ctx, "")
	if err != nil {
		return 0, 0, err
	}
	recent, err := st.CountTorrentReportsAll(ctx, time.Now().UTC().Add(-torrentRepeatWindow).Format(time.RFC3339))
	if err != nil {
		return 0, 0, err
	}
	return total, recent, nil
}

func (a *App) AdminWebTorrentUnblock(ctx context.Context, ip string) error {
	ip = strings.TrimSpace(ip)
	if net.ParseIP(ip) == nil {
		return errors.New("invalid address")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	if err := panel.UnblockIP(ctx, ip); err != nil {
		return err
	}
	if !a.closeTorrentBlocks(ctx, ip) {
		return model.ErrTorrentUnblockPartial
	}
	return nil
}

func (a *App) AdminWebTorrentTest(ctx context.Context) error {
	if a.cfg == nil || a.cfg.AdminID <= 0 || a.msg == nil || !a.sendTorrentUnblock(ctx, a.cfg.AdminID) {
		return errors.New("telegram delivery failed")
	}
	return nil
}

func (a *App) AdminWebTorrentIgnore(ctx context.Context, uid int64) (int, bool, error) {
	if uid <= 0 {
		return 0, false, errors.New("invalid user")
	}
	panel := a.panelClient()
	if panel == nil {
		return 0, false, errors.New("panel unavailable")
	}
	return panel.TorrentIgnoreUser(ctx, uid)
}

func (a *App) AdminWebTorrent() model.AdminWebTorrent {
	c := a.torrentCfg()
	return model.AdminWebTorrent{NotifyAdmin: c.NotifyAdmin, NotifyUser: c.NotifyUser, StrikeLimit: c.StrikeLimit, WebhookConfigured: a.rwSecret() != "", UnblockText: c.UnblockText, HasFormatting: len(c.UnblockEntities) > 0 && string(c.UnblockEntities) != "null" && string(c.UnblockEntities) != "[]"}
}

func (a *App) AdminWebTorrentText(ctx context.Context, text string) error {
	if len([]rune(text)) > 4096 {
		return errors.New("text too long")
	}
	return a.saveAdminTorrent(ctx, func(torrent *model.TorrentConfig) {
		torrent.UnblockText = text
		torrent.UnblockEntities = nil
	})
}

func (a *App) AdminWebSetTorrent(ctx context.Context, admin, user bool, limit int) error {
	if limit < 0 {
		return errors.New("invalid limit")
	}
	return a.saveAdminTorrent(ctx, func(torrent *model.TorrentConfig) {
		torrent.NotifyAdmin, torrent.NotifyUser, torrent.StrikeLimit = admin, user, limit
	})
}

func (a *App) saveAdminTorrent(ctx context.Context, change func(*model.TorrentConfig)) error {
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
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	cfg.NormalizeTorrent()
	change(&cfg.Torrent)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Torrent = cfg.Torrent
	return nil
}

func (a *App) AdminWebTorrentReports(ctx context.Context, page int) ([]model.AdminWebTorrentReport, int, error) {
	if page < 0 || page > 100000 {
		return nil, 0, errors.New("invalid page")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	reports, total, err := st.TorrentReports(ctx, torrentLogPageSize, page*torrentLogPageSize)
	if err != nil {
		return nil, 0, err
	}
	items := make([]model.AdminWebTorrentReport, 0, len(reports))
	counts := make(map[string]int)
	since := time.Now().UTC().Add(-torrentRepeatWindow).Format(time.RFC3339)
	for _, r := range reports {
		key := strconv.FormatInt(r.TelegramID, 10) + "|" + r.Username
		count, ok := counts[key]
		if !ok {
			count, err = st.CountTorrentReports(ctx, r.TelegramID, r.Username, since)
			if err != nil {
				return nil, 0, err
			}
			counts[key] = count
		}
		items = append(items, model.AdminWebTorrentReport{UserID: strconv.FormatInt(r.TelegramID, 10), Username: r.Username, IP: r.IP, Node: r.Node, BlockSeconds: r.BlockSeconds, CreatedAt: r.CreatedAt, Last30Days: count})
	}
	return items, total, nil
}

func (a *App) AdminWebUserTorrentReports(ctx context.Context, uid int64, page int) ([]model.AdminWebTorrentReport, int, error) {
	if uid == 0 || page < 0 || page > 100000 {
		return nil, 0, errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	reports, total, err := st.UserTorrentReports(ctx, uid, "", torrentLogPageSize, page*torrentLogPageSize)
	if err != nil {
		return nil, 0, err
	}
	items := make([]model.AdminWebTorrentReport, 0, len(reports))
	for _, r := range reports {
		items = append(items, model.AdminWebTorrentReport{UserID: strconv.FormatInt(r.TelegramID, 10), Username: r.Username, IP: r.IP, Node: r.Node, BlockSeconds: r.BlockSeconds, CreatedAt: r.CreatedAt})
	}
	return items, total, nil
}
