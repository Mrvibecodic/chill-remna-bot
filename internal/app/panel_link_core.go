package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

type panelLinkConflict struct{ code, name string }

func (e *panelLinkConflict) Error() string { return fmt.Sprintf("%s: %s", e.code, e.name) }

type panelInputAmbiguous struct{ byID, byName string }

func (e *panelInputAmbiguous) Error() string { return "ambiguous panel account" }

func resolvePanelAccount(ctx context.Context, panel *remnawave.Client, input string) (*remnawave.PanelUser, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, nil
	}
	if looksLikeUUID(input) {
		return panel.FindByRef(ctx, input)
	}
	if !looksLikeUserID(input) {
		return panel.FindByUsername(ctx, input)
	}
	byName, nameErr := panel.FindByUsername(ctx, input)
	if byName != nil && byName.UUID != "" {
		// Older panels address users by UUID and reject a numeric path.
		return byName, nil
	}
	byID, idErr := panel.FindByRef(ctx, input)
	if idErr != nil || nameErr != nil {
		return nil, firstErr(idErr, nameErr)
	}
	if byID != nil && byName != nil && byID.Username != byName.Username {
		return nil, &panelInputAmbiguous{byID.Username, byName.Username}
	}
	if byID != nil {
		return byID, nil
	}
	return byName, nil
}

// errPanelLinkAddon — выбранная учётка — доп-подписка: основной её делать нельзя.
var errPanelLinkAddon = errors.New("addon account")

// linkPanelCore enforces ownership checks and performs the same link for both
// administrator interfaces. A failure after the panel update may be partial.
func (a *App) linkPanelCore(ctx context.Context, panel *remnawave.Client, uid int64, pu *remnawave.PanelUser) error {
	if panel == nil || pu == nil || uid == 0 || a.storeRef() == nil {
		return errors.New("unavailable")
	}
	// Привязки идут по одной, а учётка перечитывается уже под замком: иначе
	// две привязки одной свободной учётки к разным людям обе прошли бы
	// проверки по снимку, снятому до первой, и обе ответили бы успехом.
	a.panelLinkMu.Lock()
	defer a.panelLinkMu.Unlock()
	fresh, err := panel.FindByRef(ctx, pu.Ref.Key())
	if err != nil {
		return err
	}
	if fresh == nil || fresh.Ref.Key() != pu.Ref.Key() {
		return errors.New("account unavailable")
	}
	// Вызывающий показывает админу учётку по этому же указателю — пусть и
	// он видит её свежей.
	*pu = *fresh
	if pu.Tag == remnawave.BotTagAdd {
		return errPanelLinkAddon
	}
	if uid > 0 {
		if pu.TelegramID != 0 && pu.TelegramID != uid {
			return errors.New("telegram owner differs")
		}
		if owner := a.emailOwner(ctx, pu.Email); owner != 0 && owner != uid {
			return errors.New("email owner differs")
		}
		if err := panel.LinkTelegramID(ctx, pu.Ref, uid, true); err != nil {
			return err
		}
		a.markPanelLinked(ctx, uid, pu.ExpireAt)
		a.log.Info("panel sync: manual link", "tg_id", uid, "panel_user", pu.Username, "panel_ref", pu.Ref.Key())
		a.notify(ctx, uid, i18n.T(a.lang(uid), "sync.linked", formatExpire(pu.ExpireAt, a.lang(uid))))
		return nil
	}
	st := a.storeRef()
	wu, err := st.GetWebUserByTgID(ctx, uid)
	if err != nil || wu == nil || model.NormalizeEmail(wu.Email) == "" {
		return errors.New("email unavailable")
	}
	email := model.NormalizeEmail(wu.Email)
	if pu.TelegramID > 0 {
		return errors.New("telegram owner differs")
	}
	if pu.Email != "" && !strings.EqualFold(strings.TrimSpace(pu.Email), email) {
		return errors.New("email owner differs")
	}
	mine, err := panel.FindByTelegramID(ctx, uid)
	if err != nil {
		return err
	}
	if mine != nil && mine.Ref.Key() != pu.Ref.Key() {
		return &panelLinkConflict{"user already linked", mine.Username}
	}
	others, err := panel.UsersByEmail(ctx, email)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.Ref.Key() != pu.Ref.Key() && o.Tag != remnawave.BotTagAdd {
			return &panelLinkConflict{"email already linked", o.Username}
		}
	}
	if err := panel.LinkEmail(ctx, pu.Ref, email, pu.TelegramID < 0); err != nil {
		return err
	}
	if wu.VerifiedAt == "" {
		if err := st.SetWebUserVerified(ctx, uid, ""); err != nil {
			return errors.New("panel linked but email verification failed")
		}
	}
	a.markPanelLinked(ctx, uid, pu.ExpireAt)
	a.log.Info("panel sync: manual link by email", "tg_id", uid, "panel_user", pu.Username, "panel_ref", pu.Ref.Key())
	return nil
}
