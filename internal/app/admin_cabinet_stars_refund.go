package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/go-telegram/bot"

	"remnabot/internal/model"
	"remnabot/internal/storage"
)

func (a *App) AdminWebStarsRefundOffers(ctx context.Context) ([]model.AdminStarsRefundOffer, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errors.New("storage unavailable")
	}
	entries, err := st.PendingStarsRefundOffers(ctx)
	if err != nil {
		return nil, err
	}
	offers := []model.AdminStarsRefundOffer{}
	for _, entry := range entries {
		amount, err := strconv.Atoi(entry.Detail)
		if err != nil || amount <= 0 || entry.TelegramID <= 0 {
			continue
		}
		stage, err := st.StarsRefundStage(ctx, entry.ExtID)
		if err != nil {
			return nil, err
		}
		if stage == model.StarsRefundCompleted {
			continue
		}
		offers = append(offers, model.AdminStarsRefundOffer{
			UserID: strconv.FormatInt(entry.TelegramID, 10), ChargeID: entry.ExtID,
			Amount: amount, CreatedAt: entry.CreatedAt, Uncertain: stage == model.StarsRefundStarted,
		})
	}
	return offers, nil
}

func (a *App) AdminWebRefundStars(ctx context.Context, uid int64, chargeID string, amount int) error {
	if amount <= 0 {
		return errors.New("invalid amount")
	}
	return a.refundStarsCore(ctx, uid, chargeID, amount)
}

// A positive expected amount means the browser must match a recorded offer.
// Telegram buttons created before offers were persisted remain valid.
func (a *App) refundStarsCore(ctx context.Context, uid int64, chargeID string, expected int) error {
	st := a.storeRef()
	if uid <= 0 || chargeID == "" || len(chargeID) > 256 || st == nil || a.msg == nil {
		return errors.New("refund unavailable")
	}
	lock := &a.finalizeLk[extLockIndex(chargeID)]
	lock.Lock()
	defer lock.Unlock()
	stage, err := st.StarsRefundStage(ctx, chargeID)
	if err != nil || stage != "" {
		return errors.New("refund already recorded or requires verification")
	}

	if expected > 0 {
		paid, err := st.StarsRefundBlockedByPayment(ctx, chargeID)
		if err != nil || paid {
			return errors.New("payment already processed")
		}
		offer, err := st.StarsRefundOffer(ctx, chargeID)
		if err != nil || offer == nil || offer.TelegramID != uid || offer.Detail != strconv.Itoa(expected) {
			return errors.New("refund offer changed or unavailable")
		}
	}

	// Persist before contacting Telegram: the connection can break after the
	// refund was accepted. A repeat or delayed payment delivery must stop.
	if err := st.AddPayLog(ctx, &model.PayLogEntry{
		Method: model.PayMethodStars, ExtID: chargeID, TelegramID: uid, Stage: model.StarsRefundStarted,
	}); err != nil {
		return err
	}
	refundErr := a.msg.RefundStars(ctx, uid, chargeID)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if refundErr == nil {
		return storeStarsRefunded(writeCtx, st, uid, chargeID, "")
	}
	var rateLimit *bot.TooManyRequestsError
	if errors.As(refundErr, &rateLimit) {
		// Telegram explicitly declined the request. A later attempt is safe.
		logErr := st.AddPayLog(writeCtx, &model.PayLogEntry{
			Method: model.PayMethodStars, ExtID: chargeID, TelegramID: uid,
			Stage: model.StarsRefundRateLimited, Detail: refundErr.Error(),
		})
		return errors.Join(refundErr, logErr)
	}
	a.payLog(writeCtx, model.PayMethodStars, chargeID, uid, "refund_error", "%v", refundErr)
	return refundErr
}

// The caller holds the charge lock shared with issuance and other refund paths.
func storeStarsRefunded(ctx context.Context, st storage.Storage, uid int64, chargeID, detail string) error {
	stage, err := st.StarsRefundStage(ctx, chargeID)
	if err == nil && stage != model.StarsRefundCompleted {
		err = st.AddPayLog(ctx, &model.PayLogEntry{
			Method: model.PayMethodStars, ExtID: chargeID, TelegramID: uid,
			Stage: model.StarsRefundCompleted, Detail: detail,
		})
	}
	return errors.Join(err, st.SetPaymentStatus(ctx, model.PayMethodStars, chargeID, model.PaymentRefunded))
}
