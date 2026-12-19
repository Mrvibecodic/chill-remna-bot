package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/rsimport"
)

type webRSPreview struct {
	owner, nonce string
	data         *rsimport.Data
	expires      time.Time
}

func (a *App) AdminWebRSPreview(data []byte, owner string) (model.AdminWebRSPreview, error) {
	var out model.AdminWebRSPreview
	if len(data) == 0 || len(data) > maxDumpBytes || owner == "" {
		return out, errors.New("invalid upload")
	}
	if !a.webRSCheckMu.TryLock() {
		return out, errors.New("preview busy")
	}
	defer a.webRSCheckMu.Unlock()
	d, err := rsimport.Load(bytes.NewReader(data))
	if err != nil {
		return out, err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return out, err
	}
	nonce := hex.EncodeToString(random[:])
	a.webRSMu.Lock()
	defer a.webRSMu.Unlock()
	if a.webRS != nil && time.Now().Before(a.webRS.expires) && a.webRS.owner != owner {
		return out, errors.New("preview busy")
	}
	a.webRS = &webRSPreview{owner: owner, nonce: nonce, data: d, expires: time.Now().Add(10 * time.Minute)}
	time.AfterFunc(10*time.Minute, func() {
		a.webRSMu.Lock()
		defer a.webRSMu.Unlock()
		if a.webRS != nil && a.webRS.nonce == nonce {
			a.webRS = nil
		}
	})
	out = model.AdminWebRSPreview{Nonce: nonce, TotalUsers: d.TotalUsers, Users: len(d.Users), SkippedWeb: d.SkippedWeb, WithSub: d.WithSub, TrialSubs: d.TrialSubs, NoPlanSubs: d.NoPlanSubs, WithBalance: d.WithBalance, Referrals: d.Referrals, Promos: len(d.Promos), Payments: len(d.Payments), Warnings: d.Warnings, Plans: []model.AdminWebRSPlan{}}
	for _, p := range d.Plans {
		out.Plans = append(out.Plans, model.AdminWebRSPlan{ID: strconv.FormatInt(p.ID, 10), Name: p.Name, Deleted: p.Deleted, Subscriptions: p.Subs, TrafficGB: p.Terms.TrafficGB, Devices: p.Terms.Devices, Strategy: p.Terms.Strategy, InternalSquads: append([]string(nil), p.Terms.Squads...), ExternalSquad: p.Terms.ExtSquad})
	}
	return out, nil
}

func (a *App) AdminWebRSApply(ctx context.Context, nonce, owner string, links map[string]string) error {
	if a.cfg == nil || a.cfg.AdminID == 0 {
		return errors.New("administrator unavailable")
	}
	plans, err := a.rsPlanMap(ctx)
	if err != nil {
		return err
	}
	a.webRSMu.Lock()
	defer a.webRSMu.Unlock()
	p := a.webRS
	if p == nil || owner == "" || p.owner != owner || p.nonce != nonce || !time.Now().Before(p.expires) {
		return errors.New("preview expired")
	}
	parsed := map[int64]string{}
	for raw, code := range links {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || rsPlanIndex(p.data, id) < 0 || (code != rsimport.LinkSkip && plans[code] == nil) {
			return errors.New("invalid mapping")
		}
		parsed[id] = code
	}
	if !a.rsImportActive.CompareAndSwap(false, true) {
		return errors.New("import busy")
	}
	if !a.enterWork() {
		a.rsImportActive.Store(false)
		return errRestoring
	}
	p.data.Links = parsed
	a.webRS = nil
	a.spawn(func() {
		defer a.rsImportActive.Store(false)
		defer a.leaveWork()
		bg := a.bgContext()
		rep := a.applyRSImport(bg, p.data)
		a.recordBackgroundAdminAudit(bg, a.cfg.AdminID, "web", "rsimp:result", rep.auditStatus())
		a.notify(bg, a.cfg.AdminID, a.rsReportText(a.botLang(), p.data, rep))
	})
	return nil
}
