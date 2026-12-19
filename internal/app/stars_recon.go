package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
)

// Сверка оплат звёздами по истории транзакций бота.
//
// Зачем. У всех остальных способов есть строка в очереди счетов и внешний
// идентификатор, по которому счёт можно переспросить у провайдера. У звёзд ни
// того, ни другого: идентификатор появляется только в момент оплаты, а метода
// «оплачен ли этот счёт» в Bot API нет вовсе. При этом Telegram подтверждает
// получение апдейта СРАЗУ, не дожидаясь, пока бот его обработает, — а выдача
// ходит в панель до трёх запросов по 15 секунд. Перезапуск в это окно убивал
// оплату навсегда: звёзды списаны, подписки нет, следа в журнале нет.
//
// Единственный способ догнать такую оплату — постфактум, по getStarTransactions.
// Там есть всё нужное: идентификатор (он же ключ идемпотентности и он же
// telegram_payment_charge_id), плательщик, payload счёта и сумма.

// starsReconLimit — размер страницы истории. Больше 100 Telegram не отдаёт.
const starsReconLimit = 100

// starsReconPages — сколько страниц смотрим за проход. Хватает с запасом:
// проход идёт каждые две минуты, а незакрытых оплат в норме нет вовсе.
const starsReconPages = 3

// reconcileStars догоняет оплаты звёздами, апдейт о которых не дожил до выдачи,
// и подхватывает возвраты, о которых бот не узнал.
func (a *App) reconcileStars(ctx context.Context) {
	if !a.enterWork() {
		return
	}
	defer a.leaveWork()
	defer a.flushReview(ctx)
	a.mu.Lock()
	st := a.store
	msg := a.msg
	a.mu.Unlock()
	if st == nil || msg == nil || !a.starsConfig().Enabled {
		return
	}
	for page := 0; page < starsReconPages; page++ {
		txs, err := msg.StarTransactions(ctx, page*starsReconLimit, starsReconLimit)
		if err != nil {
			// Разбор ответа ломается целиком, если Telegram добавит новый тип
			// партнёра. Это не повод шуметь каждые две минуты — просто выходим.
			a.log.Warn("сверка звёзд: история не прочитана", "err", err)
			return
		}
		if len(txs) == 0 {
			return
		}
		// A page can contain the purchase and its refund. Record refunds first
		// so an unprocessed purchase from that page cannot issue access.
		for i := range txs {
			if txs[i].Receiver != nil {
				a.reconcileStarsRefund(ctx, &txs[i])
			}
		}
		for i := range txs {
			if txs[i].Receiver == nil {
				a.reconcileStarTx(ctx, &txs[i])
			}
		}
		if len(txs) < starsReconLimit {
			return
		}
	}
}

func (a *App) reconcileStarsRefund(ctx context.Context, tx *models.StarTransaction) {
	if tx.ID == "" || tx.Receiver.User == nil || tx.Receiver.User.User.ID <= 0 {
		return
	}
	st := a.storeRef()
	if st == nil {
		return
	}
	lock := &a.finalizeLk[extLockIndex(tx.ID)]
	lock.Lock()
	defer lock.Unlock()
	// Refunds reuse the charge ID. Check local evidence if Telegram did not
	// identify the outgoing transaction explicitly as an invoice payment.
	if tx.Receiver.User.TransactionType != "invoice_payment" {
		stage, err := st.StarsRefundStage(ctx, tx.ID)
		if err != nil {
			a.log.Warn("сверка звёзд: состояние возврата не прочитано", "err", err)
			return
		}
		if stage == "" {
			offer, offerErr := st.StarsRefundOffer(ctx, tx.ID)
			paid, paymentErr := st.PaymentByExtID(ctx, tx.ID)
			if offerErr != nil || paymentErr != nil || (!paid && (offer == nil || offer.TelegramID != tx.Receiver.User.User.ID)) {
				return
			}
		}
	}
	detail := fmt.Sprintf("возврат подтверждён сверкой Stars, сумма %d", tx.Amount)
	if err := storeStarsRefunded(ctx, st, tx.Receiver.User.User.ID, tx.ID, detail); err != nil {
		a.log.Warn("сверка звёзд: возврат не записан", "err", err, "id", tx.ID)
	}
}

// reconcileStarTx разбирает одну строку истории.
func (a *App) reconcileStarTx(ctx context.Context, tx *models.StarTransaction) {
	if tx == nil || tx.ID == "" {
		return
	}
	if tx.Source == nil || tx.Source.User == nil {
		return
	}
	u := tx.Source.User
	if u.TransactionType != "" && u.TransactionType != "invoice_payment" {
		return
	}
	traffic := strings.HasPrefix(u.InvoicePayload, trafficStarsPrefix)
	if !traffic && !strings.HasPrefix(u.InvoicePayload, "stars:") {
		return
	}
	months, _ := starsPayload(u.InvoicePayload)
	if months <= 0 && !traffic {
		return
	}
	payer := u.User.ID
	if payer == 0 {
		return
	}
	if done, _ := a.store.PaymentByExtID(ctx, tx.ID); done {
		return
	}
	// Оплата между датой файла и восстановлением: её могли выдать уже после
	// даты бэкапа. Сами не выдаём — в список админу, один раз (отметка — в
	// журнале).
	if a.restoredStarsWindow(time.Unix(int64(tx.Date), 0)) {
		if !a.reviewNoted(ctx, tx.ID) {
			id, amount := tx.ID, tx.Amount
			purpose := ""
			if _, pack, _, ok := parseTrafficStars(u.InvoicePayload); ok {
				purpose = trafficPurpose(&model.PlanSnapshot{PackID: pack})
			}
			a.addReview(model.PayMethodStars, purpose, months, strconv.Itoa(amount)+" ⭐", payer, id, func(c context.Context) {
				a.payLog(c, model.PayMethodStars, id, payer, stageReview,
					"оплата %d⭐ до восстановления базы — на ручную проверку", amount)
			})
		}
		return
	}
	if traffic {
		a.trafficStarsPaid(ctx, payer, u.InvoicePayload, tx.ID, tx.Amount, true)
		return
	}
	snap, ok := a.starsSnapshotForAmount(ctx, payer, months, tx.Amount)
	if !ok {
		// Условия счёта не нашлись (снимок мог протухнуть за 30 дней) — это
		// разбор для человека, а не для автоматики.
		a.payLogThrottled(ctx, "stars-recon-"+tx.ID, model.PayMethodStars, tx.ID, payer, "error",
			"сверка: оплата %d⭐ не сопоставлена с условиями счёта", tx.Amount)
		return
	}
	amount := strconv.Itoa(tx.Amount) + " ⭐"
	a.payLog(ctx, model.PayMethodStars, tx.ID, payer, "reconcile", "оплата найдена сверкой: %s months=%d", amount, months)
	link, expireAt, err := a.finalizePurchase(ctx, payer, months, model.PayMethodStars, amount, tx.ID, snap)
	if err != nil {
		a.payLog(ctx, model.PayMethodStars, tx.ID, payer, "finalize_error", "сверка: %v", err)
		return
	}
	a.sendSubActive(ctx, payer, link, expireAt)
	a.log.Info("сверка звёзд: оплата догнана", "chat_id", payer, "months", months, "id", tx.ID)
}
