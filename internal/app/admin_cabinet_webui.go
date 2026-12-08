package app

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"remnabot/internal/model"
	"remnabot/internal/web"
)

func (a *App) AdminWebUI() model.AdminWebUI {
	c := a.webUICfg()
	return model.AdminWebUI{Design: c.Design, Theme: c.Theme, Name: c.Name, Accent: c.Accent, HideBest: c.HideBest, LogoURL: c.LogoURL, LogoDarkURL: c.LogoDarkURL, LogoUploaded: c.LogoFile != "" || len(c.LogoData) > 0, LogoDarkUploaded: c.LogoDarkFile != "" || len(c.LogoDarkData) > 0}
}

func (a *App) AdminWebSetUI(ctx context.Context, q model.AdminWebUI, clearLogo, clearDark bool) error {
	q.Name, q.Accent = strings.TrimSpace(q.Name), strings.TrimSpace(q.Accent)
	q.LogoURL, q.LogoDarkURL = strings.TrimSpace(q.LogoURL), strings.TrimSpace(q.LogoDarkURL)
	if q.Design != model.WebDesignClassic && q.Design != model.WebDesignMinimal {
		return errors.New("invalid design")
	}
	if q.Theme != model.WebThemeAuto && q.Theme != model.WebThemeLight && q.Theme != model.WebThemeDark {
		return errors.New("invalid theme")
	}
	if utf8.RuneCountInString(q.Name) > webNameMax || (q.Accent != "" && model.NormalizeHexColor(q.Accent) == "") || (q.LogoURL != "" && !validLogoURL(q.LogoURL)) || (q.LogoDarkURL != "" && !validLogoURL(q.LogoDarkURL)) {
		return errors.New("invalid settings")
	}
	return a.editWebUI(ctx, func(w *model.WebUIConfig) {
		w.Design, w.Theme, w.Name, w.Accent, w.HideBest = q.Design, q.Theme, q.Name, model.NormalizeHexColor(q.Accent), q.HideBest
		if clearLogo {
			w.LogoURL, w.LogoFile = "", ""
			w.LogoData = nil
		} else if w.LogoURL != q.LogoURL {
			w.LogoURL, w.LogoFile = q.LogoURL, ""
			w.LogoData = nil
		}
		if clearDark {
			w.LogoDarkURL, w.LogoDarkFile = "", ""
			w.LogoDarkData = nil
		} else if w.LogoDarkURL != q.LogoDarkURL {
			w.LogoDarkURL, w.LogoDarkFile = q.LogoDarkURL, ""
			w.LogoDarkData = nil
		}
	})
}

func (a *App) AdminWebUploadLogo(ctx context.Context, dark bool, data []byte) error {
	if len(data) == 0 || len(data) > brandLogoMax {
		return errors.New("invalid image size")
	}
	if _, ok := web.SniffImage(data); !ok {
		return errors.New("invalid image")
	}
	copyData := append([]byte(nil), data...)
	return a.editWebUI(ctx, func(w *model.WebUIConfig) {
		if dark {
			w.LogoDarkData = copyData
			w.LogoDarkURL, w.LogoDarkFile = "", ""
		} else {
			w.LogoData = copyData
			w.LogoURL, w.LogoFile = "", ""
		}
	})
}
