package app

import (
	"context"
	"errors"
	"html"
	"io"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

func (a *App) AdminWebClientPreview(ctx context.Context) (model.AdminClientPreview, error) {
	var preview model.AdminClientPreview
	if a.cfg == nil || a.cfg.AdminID <= 0 {
		return preview, errors.New("administrator unavailable")
	}
	st := a.storeRef()
	if st == nil {
		return preview, errors.New("storage unavailable")
	}
	uid := a.cfg.AdminID
	user, err := st.GetUser(ctx, uid)
	if err != nil {
		return preview, err
	}
	lang := a.lang(uid)
	name := displayName(lang, "", "")
	if user != nil {
		name = displayName(lang, user.FirstName, user.Username)
	}
	preview.UserID = strconv.FormatInt(uid, 10)
	preview.Rows = [][]string{}
	var rows [][]models.InlineKeyboardButton
	var caption string
	legal := a.legalCfg()
	if docs := legal.Docs(); legal.GateStart && len(docs) > 0 && (user == nil || user.TermsAcceptedAt == "") {
		caption, rows, _ = a.legalPrompt(lang, docs)
		caption = stripHTMLTags(caption)
		preview.Consent = true
	} else {
		_, text, entities := a.welcomeContent(name)
		caption = text
		if len(entities) == 0 {
			caption = stripHTMLTags(caption)
		}
		rows = a.clientMenuRows(ctx, uid, a.botLang())
		welcome := a.AdminWebWelcome()
		preview.ImageURL = welcome.ImageURL
		preview.Image = welcome.TelegramImage || welcome.ImageURL == ""
	}
	preview.Caption = caption
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		labels := make([]string, 0, len(row))
		for column, button := range row {
			if button.CallbackData == "menu:buy" {
				preview.PlansButton = &model.AdminClientPreviewButton{Row: len(preview.Rows), Column: column}
			}
			labels = append(labels, button.Text)
		}
		preview.Rows = append(preview.Rows, labels)
	}
	return preview, nil
}

// AdminWebClientPreviewPlans only reads the storefront for the configured
// administrator. It does not open a Telegram callback or start a sale.
func (a *App) AdminWebClientPreviewPlans(ctx context.Context) (model.AdminClientPreviewPlans, error) {
	preview := model.AdminClientPreviewPlans{Items: []model.AdminClientPreviewPlan{}}
	if a.cfg == nil || a.cfg.AdminID <= 0 {
		return preview, errors.New("administrator unavailable")
	}
	st := a.storeRef()
	if st == nil {
		return preview, errors.New("storage unavailable")
	}
	uid := a.cfg.AdminID
	lang := a.lang(uid)
	if expiry, locked := a.trialBuyLock(ctx, uid); locked {
		preview.Message = previewPlain(i18n.T(lang, "buy.trial_locked", formatExpire(expiry, lang)))
		return preview, nil
	}
	user, err := st.GetUser(ctx, uid)
	if err != nil {
		return preview, err
	}
	legal := a.legalCfg()
	if docs := legal.Docs(); (legal.GateStart || legal.GateBuy) && len(docs) > 0 && (user == nil || user.TermsAcceptedAt == "") {
		caption, _, _ := a.legalPrompt(lang, docs)
		preview.Message = previewPlain(caption)
		return preview, nil
	}
	plans, anySellable, err := a.storefrontPlans(ctx, uid)
	if err != nil {
		return preview, err
	}
	if user != nil {
		if own := a.ownLinkPlan(ctx, planCodeOf(user.Snapshot)); own != nil {
			plans = append(plans, *own)
		}
	}
	if len(plans) == 0 {
		key := "buy.no_plans"
		if anySellable {
			key = "buy.not_available"
		}
		preview.Message = previewPlain(i18n.T(lang, key))
		return preview, nil
	}
	currency := a.pricing().Currency
	for i := range plans {
		preview.Items = append(preview.Items, a.clientPreviewPlan(lang, currency, &plans[i]))
	}
	return preview, nil
}

func (a *App) clientPreviewPlan(lang, currency string, plan *model.Plan) model.AdminClientPreviewPlan {
	result := model.AdminClientPreviewPlan{
		Title: planTitle(lang, plan), Description: strings.TrimSpace(plan.Description), Prices: []string{},
	}
	var terms []string
	if plan.IsTraffic() {
		t := trafficTerms(plan)
		result.Prices = append(result.Prices, a.trafficPriceLabel(plan, t.Price, t.Stars))
		terms = append(terms, i18n.T(lang, "buy.traffic", i18n.T(lang, "buy.tr_traffic", plan.TrafficGB)), i18n.T(lang, "buy.term_eternal"))
		if limit := plan.DeviceLimitFor(nil); limit > 0 {
			terms = append(terms, i18n.T(lang, "buy.devices", devicesValue(lang, devShown{n: limit})))
		}
	} else {
		cur := curSuffix(planCurrencyOr(plan, currency))
		for i := range plan.Durations {
			d := &plan.Durations[i]
			if d.Months <= 0 || d.Base == "" {
				continue
			}
			price := i18n.T(lang, "buy.plan_btn", d.Months, d.Base+cur)
			if discount := discountLabel(lang, plan, d); discount != "" {
				price += " " + discount
			}
			result.Prices = append(result.Prices, previewPlain(price))
		}
		terms = append(terms, planTermsText(lang, plan, nil))
	}
	if a.planAddSubOn(plan) {
		name, desc := a.addSubTexts(lang, plan)
		terms = append(terms, i18n.T(lang, "buy.addsub_line", html.EscapeString(name)))
		if desc != "" {
			terms = append(terms, html.EscapeString(desc))
		}
	}
	result.Terms = strings.TrimSpace(previewPlain(strings.Join(terms, "\n")))
	return result
}

func previewPlain(value string) string { return html.UnescapeString(stripHTMLTags(value)) }

func (a *App) AdminWebClientPreviewImage(ctx context.Context) ([]byte, error) {
	image, _, _ := a.welcomeContent("")
	const maxBytes = 5 << 20
	var data []byte
	var err error
	switch image := image.(type) {
	case *models.InputFileUpload:
		data, err = io.ReadAll(io.LimitReader(image.Data, maxBytes+1))
	case *models.InputFileString:
		// URL images are offered as links, never fetched by the bot.
		if a.msg == nil || strings.Contains(image.Data, "://") {
			return nil, errors.New("image unavailable")
		}
		data, err = a.msg.Download(ctx, image.Data)
	}
	if err != nil || len(data) == 0 || len(data) > maxBytes {
		return nil, errors.New("image unavailable")
	}
	return data, nil
}
