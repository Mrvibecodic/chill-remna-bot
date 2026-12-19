package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminBroadcastPreview struct {
	draft    model.AdminBroadcastDraft
	segments bcastSegs
	owner    string
	audience broadcastAudienceHash
	expires  time.Time
}

func (a *App) AdminWebBroadcastPreview(ctx context.Context, draft model.AdminBroadcastDraft, owner string) (model.AdminBroadcastPreview, error) {
	var out model.AdminBroadcastPreview
	draft.Text = strings.TrimSpace(draft.Text)
	if len(draft.Segments) > 100 || owner == "" {
		return out, errors.New("invalid broadcast")
	}
	if err := checkBroadcastDraft(&draft); err != nil {
		return out, err
	}
	if a.storeRef() == nil {
		return out, errors.New("storage unavailable")
	}
	plans, err := a.planList(ctx)
	if err != nil {
		return out, err
	}
	known := map[string]bool{bcastSegTrial: true, bcastSegNone: true, bcastSegSoon: true, bcastSegGrace: true}
	for _, p := range plans {
		known[bcastSegPlan+p.Code] = true
	}
	segs := bcastSegs{}
	for _, seg := range draft.Segments {
		if !known[seg] {
			return out, errors.New("invalid segment")
		}
		segs[seg] = true
	}
	ids, err := a.bcastSendAudience(ctx, segs)
	if err != nil {
		return out, err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return out, err
	}
	nonce := hex.EncodeToString(random[:])
	now := time.Now()
	a.adminBroadcastMu.Lock()
	defer a.adminBroadcastMu.Unlock()
	if a.adminBroadcasts == nil {
		a.adminBroadcasts = map[string]adminBroadcastPreview{}
	}
	for k, v := range a.adminBroadcasts {
		// Картинка в памяти одна на сессию: прежний просмотр с ней не нужен.
		if !now.Before(v.expires) || (v.owner == owner && len(v.draft.Image) > 0) {
			delete(a.adminBroadcasts, k)
		}
	}
	if len(a.adminBroadcasts) >= 64 {
		return out, errors.New("too many previews")
	}
	a.adminBroadcasts[nonce] = adminBroadcastPreview{
		draft: draft, segments: segs, owner: owner, audience: hashBroadcastAudience(ids), expires: now.Add(10 * time.Minute),
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	return model.AdminBroadcastPreview{Nonce: nonce, Count: len(ids), Audience: bcastSegsLabel(lang, segs, plans)}, nil
}

func (a *App) AdminWebBroadcastStart(ctx context.Context, nonce, owner string) error {
	a.adminBroadcastMu.Lock()
	p, ok := a.adminBroadcasts[nonce]
	owned := ok && owner != "" && p.owner == owner
	if owned {
		delete(a.adminBroadcasts, nonce)
	}
	a.adminBroadcastMu.Unlock()
	if !owned || !time.Now().Before(p.expires) {
		return errors.New("preview expired")
	}
	if a.paused() || a.storeRef() == nil {
		return errors.New("service unavailable")
	}
	if !a.reserveBroadcast() {
		return errors.New("broadcast already running")
	}
	plans, err := a.planList(ctx)
	if err != nil {
		a.bcastRunning.Store(false)
		return err
	}
	for k := range p.segments {
		if strings.HasPrefix(k, bcastSegPlan) {
			found := false
			for _, plan := range plans {
				if k == bcastSegPlan+plan.Code {
					found = true
					break
				}
			}
			if !found {
				a.bcastRunning.Store(false)
				return errors.New("segment removed")
			}
		}
	}
	a.runBroadcast(&bcastJob{
		Admin: a.cfg.AdminID, Text: p.draft.Text, Origin: "web", Label: bcastSegsLabel(a.botLang(), p.segments, plans),
		HasImage: len(p.draft.Image) > 0, image: p.draft.Image, ButtonText: p.draft.ButtonText, ButtonURL: p.draft.ButtonURL,
	}, p.segments, &p.audience)
	return nil
}

// AdminWebBroadcastTest отправляет рассылку одному администратору — ровно в
// том виде, в каком её получат люди. plain — Telegram не принял разметку.
func (a *App) AdminWebBroadcastTest(ctx context.Context, draft model.AdminBroadcastDraft) (plain bool, err error) {
	if a.msg == nil || a.cfg == nil || a.cfg.AdminID == 0 {
		return false, errors.New("unavailable")
	}
	draft.Text = strings.TrimSpace(draft.Text)
	if err := checkBroadcastDraft(&draft); err != nil {
		return false, err
	}
	admin := &model.User{TelegramID: a.cfg.AdminID}
	if st := a.storeRef(); st != nil {
		if u, err := st.GetUser(ctx, a.cfg.AdminID); err == nil && u != nil {
			admin = u
		}
	}
	res, err := a.msg.SendPost(ctx, a.cfg.AdminID, telegramPost{
		Text:  a.applyPremium(a.expandBroadcastVars(draft.Text, admin, a.lang(a.cfg.AdminID))),
		Image: draft.Image, Rows: linkButtonRows(draft.ButtonText, draft.ButtonURL),
	})
	return res.Plain, err
}

func (a *App) AdminWebBroadcastStop() error {
	a.adminBroadcastMu.Lock()
	defer a.adminBroadcastMu.Unlock()
	if !a.bcastRunning.Load() {
		return errors.New("not running")
	}
	a.bcastStop.Store(true)
	return nil
}

func (a *App) AdminWebBroadcastStatus() model.AdminBroadcastStatus {
	out := model.AdminBroadcastStatus{Running: a.bcastRunning.Load()}
	if !out.Running {
		a.adminBroadcastMu.Lock()
		defer a.adminBroadcastMu.Unlock()
		return a.adminBroadcastLast
	}
	if b, err := os.ReadFile(a.bcastPath(bcastJobFile)); err == nil {
		var job bcastJob
		if json.Unmarshal(b, &job) == nil {
			out.Total = len(job.IDs)
			out.Started = job.Started
		}
	}
	if b, err := os.ReadFile(a.bcastPath(bcastPosFile)); err == nil {
		var pos bcastPos
		if json.Unmarshal(b, &pos) == nil {
			out.Processed = pos.Next
			out.Sent = pos.Sent
			out.Failed = pos.Failed
			out.Gone = pos.Gone
		}
	}
	return out
}
