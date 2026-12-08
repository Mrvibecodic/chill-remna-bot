package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/model"
)

func (a *App) AdminWebLegal() model.LegalConfig { return a.legalCfg() }

func (a *App) AdminWebSetLegal(ctx context.Context, next model.LegalConfig) error {
	for _, doc := range []*model.LegalDoc{&next.Terms, &next.Privacy} {
		doc.Text = strings.TrimSpace(doc.Text)
		doc.URL = strings.TrimSpace(doc.URL)
		if len(doc.Text) > 100000 {
			return errors.New("document too long")
		}
		if doc.URL != "" {
			url, ok := normalizeDocURL(doc.URL)
			if !ok {
				return errors.New("invalid url")
			}
			doc.URL = url
		}
	}
	return a.editLegalSettings(ctx, func(l *model.LegalConfig) { *l = next })
}

func (a *App) editLegalSettings(ctx context.Context, edit func(*model.LegalConfig)) error {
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
	// Migration fields are internal and must never be controlled by the client.
	first := !cfg.Legal.Any()
	edit(&cfg.Legal)
	if first && cfg.Legal.Any() {
		cfg.Legal.InMenu = true
		cfg.Legal.GateBuy = true
	}
	cfg.Legal.Migrated = true
	cfg.Legal.Mirror = cfg.Legal.Terms.Text
	cfg.Contact.TermsText = cfg.Legal.Terms.Text
	cfg.NormalizeLegal()
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Legal = cfg.Legal
	a.botCfg.Contact = cfg.Contact
	return nil
}

func (a *App) AdminWebResetLegalConsent(ctx context.Context) error {
	if a.restoring.Load() {
		return errRestoring
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	return st.ResetTermsAccepted(ctx)
}
