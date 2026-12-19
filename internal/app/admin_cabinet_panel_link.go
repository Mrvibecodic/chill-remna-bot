package app

import (
	"context"
	"errors"
	"strings"
)

func (a *App) AdminWebLinkPreview(ctx context.Context, uid int64, input string) (string, string, error) {
	input = strings.TrimSpace(input)
	if uid == 0 || input == "" || len(input) > 256 || a.storeRef() == nil {
		return "", "", errors.New("invalid request")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil || u == nil {
		return "", "", errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return "", "", errors.New("panel unavailable")
	}
	pu, err := resolvePanelAccount(ctx, panel, input)
	if err != nil || pu == nil {
		return "", "", errors.New("account unavailable or ambiguous")
	}
	return pu.Ref.Key(), pu.Username, nil
}

func (a *App) AdminWebLink(ctx context.Context, uid int64, input, expected string) error {
	input = strings.TrimSpace(input)
	if uid == 0 || input == "" || len(input) > 256 || expected == "" || len(expected) > 256 || a.storeRef() == nil {
		return errors.New("invalid request")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil || u == nil {
		return errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	pu, err := resolvePanelAccount(ctx, panel, input)
	if err != nil || pu == nil || pu.Ref.Key() != expected {
		return errors.New("target changed or unavailable")
	}
	return a.linkPanelCore(ctx, panel, uid, pu)
}

func (a *App) AdminWebUnlinkPreview(ctx context.Context, uid int64) (string, string, error) {
	if uid == 0 || a.storeRef() == nil {
		return "", "", errors.New("invalid user")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil || u == nil {
		return "", "", errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return "", "", errors.New("panel unavailable")
	}
	pu, reason, err := a.adminUnlinkTarget(ctx, panel, uid)
	if err != nil || reason != "" || pu == nil {
		return "", "", errors.New("unlink unavailable")
	}
	return pu.Ref.Key(), pu.Username, nil
}

func (a *App) AdminWebUnlink(ctx context.Context, uid int64, expected string) error {
	if uid == 0 || expected == "" || len(expected) > 256 || a.storeRef() == nil {
		return errors.New("invalid request")
	}
	u, err := a.storeRef().GetUser(ctx, uid)
	if err != nil || u == nil {
		return errors.New("user unavailable")
	}
	panel := a.panelClient()
	if panel == nil {
		return errors.New("panel unavailable")
	}
	pu, reason, err := a.adminUnlinkTarget(ctx, panel, uid)
	if err != nil || reason != "" || pu == nil || pu.Ref.Key() != expected {
		return errors.New("target changed or unavailable")
	}
	return a.unlinkPanelCore(ctx, panel, uid, pu)
}
