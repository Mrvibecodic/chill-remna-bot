package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
	"remnabot/internal/web"
)

func (a *App) AdminWebWelcome() model.AdminWebWelcome {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AdminWebWelcome{}
	}
	w := a.botCfg.Welcome
	entities := welcomeTelegramEntities(w)
	ranges := make([]model.AdminWelcomeEntity, 0, len(entities))
	for i, entity := range entities {
		index := i
		ranges = append(ranges, model.AdminWelcomeEntity{
			Type: string(entity.Type), Offset: entity.Offset, Length: entity.Length, URL: entity.URL, Original: &index,
		})
	}
	return model.AdminWebWelcome{Text: w.Text, ImageURL: w.ImageURL, TelegramImage: w.ImageFileID != "",
		HasFormatting: len(ranges) > 0, TextRevision: welcomeTextRevision(w), Entities: ranges}
}

func (a *App) AdminWebUploadWelcome(ctx context.Context, data []byte) error {
	if a.cfg == nil || a.cfg.AdminID == 0 || a.msg == nil || len(data) == 0 || len(data) > 5<<20 {
		return errors.New("upload unavailable")
	}
	typ, ok := web.SniffImage(data)
	if !ok || (typ != "image/png" && typ != "image/jpeg" && typ != "image/webp") {
		return errors.New("invalid image")
	}
	_, fileID := a.msg.SendPhotoCacheable(ctx, a.cfg.AdminID, "", data, "Изображение приветствия из админки", nil)
	if fileID == "" {
		return errors.New("telegram upload failed")
	}
	return a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
		w.ImageFileID, w.ImageURL = fileID, ""
		return nil
	})
}

func (a *App) editWelcome(ctx context.Context, edit func(*model.WelcomeConfig) error) error {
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
	welcome := a.botCfg.Welcome
	if err := edit(&welcome); err != nil {
		return err
	}
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	cfg.Welcome = welcome
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.Welcome = cfg.Welcome
	return nil
}

func (a *App) AdminWebSetWelcome(ctx context.Context, field, value string) error {
	switch field {
	case "text":
		if utf8.RuneCountInString(value) > 4096 {
			return errors.New("text too long")
		}
		return a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
			if w.Text != value {
				w.Text, w.Entities = value, nil
			}
			return nil
		})
	case "image_url":
		value = strings.TrimSpace(value)
		if len(value) > 2048 {
			return errors.New("URL too long")
		}
		if value != "" {
			var ok bool
			value, ok = normalizeDocURL(value)
			if !ok {
				return errors.New("invalid URL")
			}
		}
		return a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
			w.ImageURL, w.ImageFileID = value, ""
			return nil
		})
	default:
		return errors.New("invalid field")
	}
}

func welcomeTelegramEntities(w model.WelcomeConfig) []models.MessageEntity {
	var entities []models.MessageEntity
	if json.Unmarshal(w.Entities, &entities) != nil {
		return nil
	}
	return entities
}

func welcomeTextRevision(w model.WelcomeConfig) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(w.Text))
	_, _ = hash.Write([]byte{0})
	_, _ = hash.Write(w.Entities)
	return hex.EncodeToString(hash.Sum(nil))
}

func (a *App) AdminWebSetWelcomeFormatted(ctx context.Context, value, revision string, ranges []model.AdminWelcomeEntity) error {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 4096 || len(ranges) > 256 {
		return errors.New("welcome text or formatting too long")
	}
	return a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
		if welcomeTextRevision(*w) != revision {
			return model.ErrAdminWelcomeChanged
		}
		originals := welcomeTelegramEntities(*w)
		if value == w.Text && sameWelcomeEntities(originals, ranges) {
			return nil
		}
		entities, err := welcomeEntities(value, w.Text, originals, ranges)
		if err != nil {
			return err
		}
		var encoded json.RawMessage
		if len(entities) > 0 {
			encoded, err = json.Marshal(entities)
			if err != nil {
				return err
			}
		}
		w.Text, w.Entities = value, encoded
		return nil
	})
}

func sameWelcomeEntities(originals []models.MessageEntity, ranges []model.AdminWelcomeEntity) bool {
	if len(originals) != len(ranges) {
		return false
	}
	for i, entity := range ranges {
		orig := originals[i]
		if entity.Original == nil || *entity.Original != i || entity.Type != string(orig.Type) ||
			entity.Offset != orig.Offset || entity.Length != orig.Length || entity.URL != orig.URL {
			return false
		}
	}
	return true
}

func welcomeEntities(value, oldValue string, originals []models.MessageEntity, ranges []model.AdminWelcomeEntity) ([]models.MessageEntity, error) {
	newUnits, oldUnits := utf16.Encode([]rune(value)), utf16.Encode([]rune(oldValue))
	entities := make([]models.MessageEntity, 0, len(ranges))
	usedOriginals := make(map[int]bool)
	for _, edit := range ranges {
		if !validWelcomeRange(newUnits, edit.Offset, edit.Length) {
			return nil, errors.New("invalid welcome entity range")
		}
		kind := models.MessageEntityType(edit.Type)
		entity := models.MessageEntity{Type: kind}
		if edit.Original != nil {
			index := *edit.Original
			if index < 0 || index >= len(originals) || usedOriginals[index] {
				return nil, errors.New("invalid original welcome entity")
			}
			usedOriginals[index] = true
			original := originals[index]
			if original.Type != kind || original.URL != edit.URL {
				return nil, errors.New("original welcome entity changed")
			}
			if !welcomeEditableRange(kind) && (!validWelcomeRange(oldUnits, original.Offset, original.Length) ||
				!slices.Equal(oldUnits[original.Offset:original.Offset+original.Length], newUnits[edit.Offset:edit.Offset+edit.Length])) {
				return nil, errors.New("original welcome entity text changed")
			}
			entity = original
		} else if kind == models.MessageEntityTypeTextLink {
			if len(edit.URL) > 2048 {
				return nil, errors.New("welcome link too long")
			}
			url, valid := normalizeDocURL(edit.URL)
			if !valid {
				return nil, errors.New("invalid welcome link")
			}
			entity.URL = url
		} else if edit.URL != "" || (!welcomeInlineStyle(kind) && kind != models.MessageEntityTypeCode) {
			return nil, errors.New("unsupported welcome entity")
		}
		entity.Offset, entity.Length = edit.Offset, edit.Length
		entities = append(entities, entity)
	}
	sort.SliceStable(entities, func(i, j int) bool {
		if entities[i].Offset != entities[j].Offset {
			return entities[i].Offset < entities[j].Offset
		}
		return entities[i].Length > entities[j].Length
	})
	for i, a := range entities {
		end := a.Offset + a.Length
		for _, b := range entities[i+1:] {
			if b.Offset >= end {
				break
			}
			if b.Offset+b.Length > end || !welcomeEntitiesCanNest(a.Type, b.Type) ||
				(a.Type == b.Type && a.Offset == b.Offset && a.Length == b.Length) {
				return nil, errors.New("overlapping welcome formatting")
			}
		}
	}
	return entities, nil
}

func validWelcomeRange(units []uint16, offset, length int) bool {
	if offset < 0 || offset >= len(units) || length <= 0 || length > len(units)-offset {
		return false
	}
	split := func(i int) bool { return i < len(units) && units[i] >= 0xdc00 && units[i] <= 0xdfff }
	return !split(offset) && !split(offset+length)
}

func welcomeInlineStyle(kind models.MessageEntityType) bool {
	switch kind {
	case models.MessageEntityTypeBold, models.MessageEntityTypeItalic, models.MessageEntityTypeUnderline,
		models.MessageEntityTypeStrikethrough, models.MessageEntityTypeSpoiler:
		return true
	default:
		return false
	}
}

func welcomeEditableRange(kind models.MessageEntityType) bool {
	return welcomeInlineStyle(kind) || kind == models.MessageEntityTypeTextLink || kind == models.MessageEntityTypeCode
}

func welcomeEntitiesCanNest(a, b models.MessageEntityType) bool {
	if a == models.MessageEntityTypeCode || a == models.MessageEntityTypePre ||
		b == models.MessageEntityTypeCode || b == models.MessageEntityTypePre {
		return false
	}
	return welcomeInlineStyle(a) || welcomeInlineStyle(b)
}
