package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

// adminMaxBalance — потолок баланса при правке из веб-админки, в копейках.
const adminMaxBalance = int64(100_000_000)

// adminUserAccount — пользователь бота и его основная учётка в панели.
func (a *App) adminUserAccount(ctx context.Context, uid int64) (storage.Storage, *remnawave.Client, *model.User, *remnawave.PanelUser, error) {
	st, panel := a.storeRef(), a.panelClient()
	if uid == 0 || st == nil || panel == nil {
		return nil, nil, nil, nil, errors.New("user or panel unavailable")
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return nil, nil, nil, nil, errors.New("user unavailable")
	}
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil || pu == nil || pu.Ref.Empty() || pu.Tag == remnawave.BotTagAdd {
		return nil, nil, nil, nil, errors.New("subscription unavailable")
	}
	return st, panel, u, pu, nil
}

// AdminWebExtendUser добавляет дни к сроку — та же операция, что у бонусных
// дней: лимиты и сквады не меняются, доп-подписка продлевается вместе с
// основной, грейс завершается. ref и expected — учётка и срок, которые видел
// администратор: повтор после потерянного ответа не добавит дни дважды.
func (a *App) AdminWebExtendUser(ctx context.Context, uid int64, ref, expected string, days int) (string, error) {
	if ref == "" || days < 1 || days > grantMaxDays {
		return "", errors.New("invalid term")
	}
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lk.Lock()
	defer lk.Unlock()
	st, _, u, pu, err := a.adminUserAccount(ctx, uid)
	if err != nil {
		return "", err
	}
	if u.Snapshot.IsTraffic() || remnawave.IsEternal(pu.ExpireAt) {
		return "", errors.New("time-based subscription required")
	}
	if pu.Ref.Key() != ref || pu.ExpireAt != expected {
		return "", errors.New("account or expiry changed")
	}
	if ok, _ := a.addReferralDays(ctx, uid, days); !ok {
		return "", errors.New("panel did not confirm expiry")
	}
	if u, err = st.GetUser(ctx, uid); err != nil || u == nil {
		return "", errors.New("user unavailable")
	}
	return u.SubExpireAt, nil
}

// AdminWebResetUserTraffic обнуляет израсходованный трафик основной учётки.
// Разовый подарочный трафик после сброса снимет его обычный обход.
func (a *App) AdminWebResetUserTraffic(ctx context.Context, uid int64) error {
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(uid, 10))]
	lk.Lock()
	defer lk.Unlock()
	_, panel, _, pu, err := a.adminUserAccount(ctx, uid)
	if err != nil {
		return err
	}
	defer a.invalidateSubCache(uid)
	return panel.ResetTraffic(ctx, pu.Ref)
}

// AdminWebUserDevices — подключённые устройства. Поля показываются все:
// настройка «Устройства» решает только, что видит сам клиент.
func (a *App) AdminWebUserDevices(ctx context.Context, uid int64) (model.AdminUserDevices, error) {
	out := model.AdminUserDevices{Items: []model.AdminUserDevice{}}
	_, panel, _, _, err := a.adminUserAccount(ctx, uid)
	if err != nil {
		return out, err
	}
	info, ok := panel.DevicesByTelegramID(ctx, uid)
	if !ok {
		return out, errors.New("devices unavailable")
	}
	info = a.withHwidDefault(ctx, info)
	out.Used = info.Used
	if info.HasLimit {
		out.Limit = info.Limit
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	for _, d := range info.List {
		out.Items = append(out.Items, model.AdminUserDevice{
			Model: cutField(d.Model), App: cutField(d.UserAgent), Platform: strings.TrimSpace(cutField(d.Platform) + " " + cutField(d.OSVersion)),
			HWID: shortHWID(d.HWID), FirstSeen: stamp(d.FirstSeen), LastSeen: stamp(d.LastSeen),
		})
	}
	return out, nil
}

// AdminWebResetUserDevices отключает все устройства пользователя.
func (a *App) AdminWebResetUserDevices(ctx context.Context, uid int64) error {
	if _, _, _, _, err := a.adminUserAccount(ctx, uid); err != nil {
		return err
	}
	found, err := a.resetUserDevices(ctx, uid)
	if err == nil && !found {
		err = errors.New("subscription unavailable")
	}
	return err
}

// AdminWebMessageUser отправляет пользователю сообщение от бота. Разметка и
// переменные — как у рассылки. plain — Telegram не принял разметку и ушёл текст
// без неё; model.ErrUserUnreachable — чата с ботом нет.
func (a *App) AdminWebMessageUser(ctx context.Context, uid int64, text string) (plain bool, err error) {
	st := a.storeRef()
	if st == nil || a.msg == nil {
		return false, errors.New("unavailable")
	}
	text = strings.TrimSpace(text)
	if err := bcastTextFits(text, bcastTextMax); err != nil {
		return false, err
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil {
		return false, err
	}
	if u == nil {
		return false, errors.New("user unavailable")
	}
	if !hasChat(uid) {
		return false, model.ErrUserUnreachable
	}
	res, err := a.msg.SendPost(ctx, uid, telegramPost{Text: a.applyPremium(a.expandBroadcastVars(text, u, a.lang(uid)))})
	if err != nil {
		if chatUnreachable(err) {
			return false, model.ErrUserUnreachable
		}
		return false, err
	}
	return res.Plain, nil
}

// AdminWebSetUserBalance ставит баланс next (копейки), только если сейчас он
// равен expected: оплата или начисление между чтением и записью не теряются,
// а повтор запроса ничего не меняет. Правка остаётся в журнале платежей.
func (a *App) AdminWebSetUserBalance(ctx context.Context, uid, expected, next int64) error {
	if uid == 0 || expected == next || next < 0 || next > adminMaxBalance {
		return errors.New("invalid balance")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	changed, err := st.SwapBalance(ctx, uid, expected, next)
	if err != nil {
		return err
	}
	if !changed {
		return model.ErrBalanceChanged
	}
	a.payLog(ctx, model.PayMethodBalance, "", uid, "balance_admin", "%s → %s ₽", kopecksToRub(expected), kopecksToRub(next))
	return nil
}
