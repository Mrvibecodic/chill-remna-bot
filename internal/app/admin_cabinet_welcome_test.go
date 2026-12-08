package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/go-telegram/bot/models"
	"remnabot/internal/model"
)

func TestAdminWelcomePreservesTelegramEntitiesAcrossEdits(t *testing.T) {
	ctx := context.Background()
	const before = "Привет 😀 Jane"
	originals := []models.MessageEntity{
		{Type: models.MessageEntityTypeBold, Offset: 0, Length: 6},
		{Type: models.MessageEntityTypeCustomEmoji, Offset: 7, Length: 2, CustomEmojiID: "fixture-premium-emoji"},
		{Type: models.MessageEntityTypeTextMention, Offset: 10, Length: 4, User: &models.User{ID: 9007199254740993, FirstName: "Jane"}},
	}
	raw, err := json.Marshal(originals)
	if err != nil {
		t.Fatal(err)
	}
	store := &adminConfigStore{}
	a := &App{store: store, botCfg: &model.BotConfig{Welcome: model.WelcomeConfig{Text: before, Entities: raw, ImageFileID: "fixture-image"}}}
	preview := a.AdminWebWelcome()
	if !preview.HasFormatting || len(preview.Entities) != len(originals) || len(preview.TextRevision) != 64 {
		t.Fatalf("missing editor state: %+v", preview)
	}
	if err := a.AdminWebSetWelcomeFormatted(ctx, before, preview.TextRevision, preview.Entities); err != nil {
		t.Fatal(err)
	}
	if string(a.botCfg.Welcome.Entities) != string(raw) || a.AdminWebWelcome().TextRevision != preview.TextRevision {
		t.Fatal("unchanged save modified Telegram entities")
	}
	if err := a.AdminWebSetWelcome(ctx, "text", before); err != nil || string(a.botCfg.Welcome.Entities) != string(raw) {
		t.Fatalf("old client resaving the same text lost Telegram entities: %v", err)
	}
	for i := range preview.Entities {
		preview.Entities[i].Offset++
	}
	preview.Entities = append(preview.Entities,
		model.AdminWelcomeEntity{Type: "italic", Offset: 1, Length: 2},
		model.AdminWelcomeEntity{Type: "text_link", Offset: 16, Length: 4, URL: "https://example.test/docs"},
	)
	const after = "XПривет 😀 Jane docs"
	if err := a.AdminWebSetWelcomeFormatted(ctx, after, preview.TextRevision, preview.Entities); err != nil {
		t.Fatal(err)
	}
	loaded := welcomeTelegramEntities(a.botCfg.Welcome)
	want := []models.MessageEntity{
		{Type: models.MessageEntityTypeBold, Offset: 1, Length: 6},
		{Type: models.MessageEntityTypeItalic, Offset: 1, Length: 2},
		{Type: models.MessageEntityTypeCustomEmoji, Offset: 8, Length: 2, CustomEmojiID: "fixture-premium-emoji"},
		{Type: models.MessageEntityTypeTextMention, Offset: 11, Length: 4, User: originals[2].User},
		{Type: models.MessageEntityTypeTextLink, Offset: 16, Length: 4, URL: "https://example.test/docs"},
	}
	if !reflect.DeepEqual(loaded, want) || a.botCfg.Welcome.Text != after || a.botCfg.Welcome.ImageFileID != "fixture-image" {
		t.Fatalf("wrong welcome after edit: %+v", a.botCfg.Welcome)
	}
	if err := a.AdminWebSetWelcomeFormatted(ctx, before, preview.TextRevision, []model.AdminWelcomeEntity{}); !errors.Is(err, model.ErrAdminWelcomeChanged) {
		t.Fatalf("stale edit error: %v", err)
	}
	current := a.AdminWebWelcome()
	store.err = errors.New("fixture save failed")
	if err := a.AdminWebSetWelcomeFormatted(ctx, current.Text, current.TextRevision, []model.AdminWelcomeEntity{}); err == nil {
		t.Fatal("failed write reported success")
	}
	if !reflect.DeepEqual(welcomeTelegramEntities(a.botCfg.Welcome), want) {
		t.Fatal("failed write changed the active welcome")
	}
	store.err = nil
	if err := a.AdminWebSetWelcomeFormatted(ctx, current.Text, current.TextRevision, []model.AdminWelcomeEntity{}); err != nil || len(a.botCfg.Welcome.Entities) != 0 {
		t.Fatalf("explicitly clearing formatting failed: %v", err)
	}
}

func TestAdminWelcomeRejectsInvalidEntityRanges(t *testing.T) {
	ctx := context.Background()
	const value = "😀ABCDE"
	a := &App{store: &adminConfigStore{}, botCfg: &model.BotConfig{}}
	revision := a.AdminWebWelcome().TextRevision
	for _, test := range []struct {
		name   string
		ranges []model.AdminWelcomeEntity
	}{
		{"inside-surrogate", []model.AdminWelcomeEntity{{Type: "bold", Offset: 1, Length: 2}}},
		{"end-splits-surrogate", []model.AdminWelcomeEntity{{Type: "bold", Offset: 0, Length: 1}}},
		{"overflow", []model.AdminWelcomeEntity{{Type: "bold", Offset: 2, Length: int(^uint(0) >> 1)}}},
		{"unsupported-metadata", []model.AdminWelcomeEntity{{Type: "custom_emoji", Offset: 0, Length: 2}}},
		{"unsafe-link", []model.AdminWelcomeEntity{{Type: "text_link", Offset: 2, Length: 2, URL: "javascript:alert(1)"}}},
		{"crossing", []model.AdminWelcomeEntity{{Type: "bold", Offset: 2, Length: 3}, {Type: "italic", Offset: 3, Length: 3}}},
		{"code-nesting", []model.AdminWelcomeEntity{{Type: "code", Offset: 2, Length: 3}, {Type: "bold", Offset: 3, Length: 1}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := a.AdminWebSetWelcomeFormatted(ctx, value, revision, test.ranges); err == nil {
				t.Fatal("invalid formatting accepted")
			}
			if a.AdminWebWelcome().TextRevision != revision {
				t.Fatal("invalid formatting changed the saved welcome")
			}
		})
	}
}
