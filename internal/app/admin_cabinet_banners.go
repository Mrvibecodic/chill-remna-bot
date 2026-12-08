package app

import (
	"context"
	"errors"

	"remnabot/internal/assets"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

func (a *App) AdminWebBanners() []model.AdminWebBanner {
	sections := assets.UserSections()
	out := make([]model.AdminWebBanner, 0, len(sections))
	for _, s := range sections {
		out = append(out, model.AdminWebBanner{Key: s.Key, Label: assets.LabelByKey(s.Key, a.botLang())})
	}
	return out
}

func (a *App) AdminWebBannerImage(ctx context.Context, key string) ([]byte, error) {
	if !assets.IsUserSection(key) {
		return nil, errors.New("invalid section")
	}
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	if id, ok, err := st.LoadMediaFileID(ctx, key); err != nil {
		return nil, err
	} else if ok && id != "" {
		data, err := a.msg.Download(ctx, id)
		if err == nil && len(data) <= 5<<20 {
			if _, ok := web.SniffImage(data); ok {
				return data, nil
			}
		}
	}
	data := assets.Bytes(key)
	if len(data) == 0 {
		return nil, errors.New("image unavailable")
	}
	return data, nil
}

func (a *App) AdminWebBannerUpload(ctx context.Context, key string, data []byte) error {
	if !assets.IsUserSection(key) || a.cfg == nil || a.cfg.AdminID == 0 || a.msg == nil || len(data) == 0 || len(data) > 5<<20 {
		return errors.New("invalid image")
	}
	typ, ok := web.SniffImage(data)
	if !ok || (typ != "image/png" && typ != "image/jpeg" && typ != "image/webp") {
		return errors.New("invalid image")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	_, id := a.msg.SendPhotoCacheable(ctx, a.cfg.AdminID, "", data, "Изображение раздела из админки", nil)
	if id == "" {
		return errors.New("telegram upload failed")
	}
	return st.SaveMediaFileID(ctx, key, id)
}

func (a *App) AdminWebBannerReset(ctx context.Context, key string) error {
	if !assets.IsUserSection(key) {
		return errors.New("invalid section")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	return st.DeleteMediaFileID(ctx, key)
}
