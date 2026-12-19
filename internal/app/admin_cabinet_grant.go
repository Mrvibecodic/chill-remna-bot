package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminGrantPreview struct {
	selection grantSel
	expires   time.Time
	owner     string
}

func (a *App) AdminWebGrantOptions(ctx context.Context, uid int64) (model.AdminGrantOptions, error) {
	options := model.AdminGrantOptions{Plans: []model.AdminGrantPlan{}, Packs: []model.AdminGrantPack{}, MaxDays: grantMaxDays}
	st := a.storeRef()
	if uid == 0 || st == nil {
		return options, errors.New("user unavailable")
	}
	user, err := st.GetUser(ctx, uid)
	if err != nil || user == nil {
		return options, errors.New("user unavailable")
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	if refusal := a.grantRefusal(ctx, lang, uid); refusal != "" {
		options.Refusal = stripHTMLTags(refusal)
		return options, nil
	}
	plans, err := a.plansOnSale(ctx)
	if err != nil {
		return options, err
	}
	for i := range plans {
		plan := &plans[i]
		options.Plans = append(options.Plans, model.AdminGrantPlan{
			Code: plan.Code, Title: planTitle(lang, plan), Traffic: plan.IsTraffic(), Months: a.grantTerms(plan),
		})
	}
	if owner := a.trafficOwner(ctx, uid); owner != nil {
		for _, pack := range trafficTerms(owner).Packs {
			if packSells(&pack) {
				options.Packs = append(options.Packs, model.AdminGrantPack{Plan: owner.Code, ID: pack.ID, GB: pack.GB})
			}
		}
	}
	return options, nil
}

// AdminWebGrantPreview locks the displayed tariff conditions to a random,
// short-lived one-time identifier. Confirmation rechecks the conditions.
func (a *App) AdminWebGrantPreview(ctx context.Context, uid int64, code, pack string, months, days int, owner string) (model.AdminGrantPreview, error) {
	var out model.AdminGrantPreview
	if owner == "" || uid == 0 || code == "" || len(code) > 128 || months < 0 || days < 0 || days > grantMaxDays || (months > 0 && days > 0) || (pack != "" && (!model.ValidPackID(pack) || months != 0 || days != 0)) {
		return out, errors.New("invalid grant")
	}
	st := a.storeRef()
	if st == nil {
		return out, errors.New("storage unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return out, err
	}
	if u == nil {
		return out, errors.New("user not found")
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	if msg := a.grantRefusal(ctx, lang, uid); msg != "" {
		return out, errors.New(msg)
	}
	sel := grantSel{uid: uid, code: code, pack: pack, months: months, days: days}
	snap, p, err := a.grantSnap(ctx, &sel)
	if err != nil {
		return out, err
	}
	if !snap.IsTraffic() && months == 0 && days == 0 {
		return out, errors.New("term required")
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return out, err
	}
	sel.nonce = hex.EncodeToString(random[:])
	sel.fp = snap.Fingerprint()
	sel.gb = snap.PackGB
	if snap.IsTraffic() {
		sel.eternal = true
	}
	out.Nonce = sel.nonce
	out.Snapshot = snap
	out.CurrentExpiry = u.SubExpireAt
	if !snap.IsTraffic() {
		extra := a.switchCreditDays(ctx, uid, snap)
		out.EstimatedExpiry = grantEstimate(u.SubExpireAt, months, days, extra, u.Snapshot.IsTraffic()).Format(time.RFC3339)
	}
	out.Warnings = a.grantWarnings(ctx, lang, u, p, snap)
	for i := range out.Warnings {
		out.Warnings[i] = stripHTMLTags(out.Warnings[i])
	}
	now := time.Now()
	a.adminGrantMu.Lock()
	defer a.adminGrantMu.Unlock()
	if a.adminGrants == nil {
		a.adminGrants = map[string]adminGrantPreview{}
	}
	for key, pending := range a.adminGrants {
		if !now.Before(pending.expires) {
			delete(a.adminGrants, key)
		}
	}
	if len(a.adminGrants) >= 256 {
		return model.AdminGrantPreview{}, errors.New("too many previews")
	}
	a.adminGrants[sel.nonce] = adminGrantPreview{selection: sel, expires: now.Add(10 * time.Minute), owner: owner}
	return out, nil
}

func (a *App) AdminWebGrantCommit(ctx context.Context, uid int64, nonce, owner string) (model.AdminGrantResult, error) {
	var out model.AdminGrantResult
	a.adminGrantMu.Lock()
	pending, ok := a.adminGrants[nonce]
	matches := ok && owner != "" && pending.owner == owner && pending.selection.uid == uid
	if matches {
		delete(a.adminGrants, nonce)
	}
	a.adminGrantMu.Unlock()
	if !matches || !time.Now().Before(pending.expires) {
		return out, errors.New("preview expired")
	}
	lang := i18n.ContextLanguage(ctx, a.botLang())
	if msg := a.grantRefusal(ctx, lang, uid); msg != "" {
		return out, errors.New(msg)
	}
	sel := pending.selection
	snap, p, err := a.grantSnap(ctx, &sel)
	if err != nil {
		return out, err
	}
	if snap.Fingerprint() != sel.fp || snap.PackGB != sel.gb {
		return out, errors.New("tariff changed")
	}
	r, err := a.runGrant(ctx, sel, snap, p)
	if err != nil {
		return out, err
	}
	warnings := r.account.warnings(lang)
	if r.historyUnconfirmed {
		warnings = append(warnings, i18n.T(lang, "grant.res_history_unconfirmed"))
	}
	for i := range warnings {
		warnings[i] = stripHTMLTags(warnings[i])
	}
	return model.AdminGrantResult{
		ExpireAt: r.expireAt, AutopayMoved: r.autoPayMoved, ListState: int(r.list),
		ClientState: int(r.client), Warnings: warnings, Partial: r.partial(),
	}, nil
}
