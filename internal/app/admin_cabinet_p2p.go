package app

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/storage"
)

func (a *App) AdminWebP2PSettings() model.AdminWebP2PSettings {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.AdminWebP2PSettings{Cards: []string{}}
	}
	c := a.botCfg.P2P
	return model.AdminWebP2PSettings{Enabled: c.Enabled, OpenForAll: c.OpenForAll, Rotate: c.Rotate, Cards: append([]string{}, c.Cards...), Currency: &c.Currency}
}

func (a *App) AdminWebSetP2PSettings(ctx context.Context, q model.AdminWebP2PSettings) error {
	if q.Currency != nil {
		v := strings.TrimSpace(*q.Currency)
		if v == "-" {
			v = ""
		}
		if !validCurrencyInput(v) {
			return errors.New("invalid currency")
		}
		q.Currency = &v
	}
	if len(q.Cards) > 100 {
		return errors.New("too many cards")
	}
	cards := make([]string, 0, len(q.Cards))
	for _, card := range q.Cards {
		card = strings.TrimSpace(card)
		if card == "" || len(card) > 1024 {
			return errors.New("invalid card")
		}
		cards = append(cards, card)
	}
	return a.editP2PSettings(ctx, func(cfg *model.P2PConfig) {
		cfg.Enabled, cfg.OpenForAll, cfg.Rotate, cfg.Cards = q.Enabled, q.OpenForAll, q.Rotate, cards
		if q.Currency != nil {
			cfg.Currency = *q.Currency
		}
	})
}

func (a *App) editP2PSettings(ctx context.Context, edit func(*model.P2PConfig)) error {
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
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	edit(&cfg.P2P)
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.P2P = cfg.P2P
	return nil
}

// adminP2PPendingLimit — сколько ждущих ручных платежей показывает веб.
const adminP2PPendingLimit = 100

func (a *App) AdminWebP2PPending(ctx context.Context) ([]model.AdminWebP2PRequest, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	reqs, err := st.ListP2PRequestsByStatus(ctx, model.P2PSubmitted, adminP2PPendingLimit)
	if err != nil {
		return nil, err
	}
	return a.adminP2PRows(ctx, st, reqs), nil
}

// adminP2PHistoryLimit — сколько решённых заявок показывает история.
const adminP2PHistoryLimit = 50

// AdminWebP2PHistory — последние решённые ручные платежи: одобренные и
// отклонённые, недавно решённые сверху.
func (a *App) AdminWebP2PHistory(ctx context.Context) ([]model.AdminWebP2PRequest, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	var reqs []model.P2PRequest
	for _, status := range []string{model.P2PApproved, model.P2PRejected} {
		list, err := st.ListP2PRequestsByStatus(ctx, status, adminP2PHistoryLimit)
		if err != nil {
			return nil, err
		}
		reqs = append(reqs, list...)
	}
	slices.SortStableFunc(reqs, func(x, y model.P2PRequest) int {
		return cmp.Or(cmp.Compare(y.DecidedAt, x.DecidedAt), cmp.Compare(y.ID, x.ID))
	})
	return a.adminP2PRows(ctx, st, reqs[:min(len(reqs), adminP2PHistoryLimit)]), nil
}

func (a *App) adminP2PRows(ctx context.Context, st storage.Storage, reqs []model.P2PRequest) []model.AdminWebP2PRequest {
	ids := make([]int64, len(reqs))
	for i := range reqs {
		ids[i] = reqs[i].TelegramID
	}
	ref := a.userRefs(ctx, st, ids)
	lang := i18n.ContextLanguage(ctx, a.botLang())
	names := map[string]string{}
	out := make([]model.AdminWebP2PRequest, 0, len(reqs))
	for _, r := range reqs {
		receipt := "none"
		if r.Screenshot == "web" {
			receipt = "telegram_only"
			if path := a.p2pReceiptPath(r.ID); path != "" {
				if _, err := os.Stat(path); err == nil && a.crypter != nil {
					receipt = "available"
				}
			}
		} else if r.Screenshot != "" {
			receipt = "available"
		}
		out = append(out, model.AdminWebP2PRequest{ID: strconv.FormatInt(r.ID, 10), User: ref(r.TelegramID), Price: r.Price, Months: r.Months, Purpose: r.Purpose,
			Status: r.Status, CreatedAt: r.CreatedAt, Receipt: receipt, IsTopUp: r.IsTopUp(), Currency: a.curFor(model.PayMethodP2P),
			PlanName: a.payPlanName(ctx, lang, r.Snapshot, names), Card: r.Card, Comment: r.Comment, DecidedAt: r.DecidedAt})
	}
	return out
}

func (a *App) AdminWebP2PAmount(ctx context.Context, id int64, value string) error {
	k, ok := parseRubInput(value)
	if !ok || k <= 0 {
		return errors.New("invalid amount")
	}
	_, err := a.setP2PAmountCore(ctx, id, k)
	return err
}

// AdminWebP2PApprove одобряет заявку, только если её сумма всё ещё та, что
// видел администратор: зачисляется ровно показанное.
func (a *App) AdminWebP2PApprove(ctx context.Context, id int64, price string) error {
	if id <= 0 || strings.TrimSpace(price) == "" {
		return errors.New("invalid request")
	}
	_, _, err := a.approveP2PPaymentCore(ctx, id, price)
	return err
}
func (a *App) AdminWebP2PReject(ctx context.Context, id int64, reason string) error {
	if id <= 0 || len(reason) > 4096 {
		return errors.New("invalid request")
	}
	return a.rejectP2PPaymentCore(ctx, id, reason)
}
func (a *App) AdminWebP2PReceipt(ctx context.Context, id int64) ([]byte, error) {
	if id <= 0 {
		return nil, errors.New("invalid request")
	}
	st := a.storeRef()
	if st == nil || a.msg == nil {
		return nil, errors.New("unavailable")
	}
	r, err := st.GetP2PRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Screenshot == "" {
		return nil, errors.New("receipt unavailable")
	}
	if r.Screenshot == "web" {
		return a.readP2PReceipt(id)
	}
	return a.msg.Download(ctx, r.Screenshot)
}
