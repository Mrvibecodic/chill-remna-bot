package app

import "remnabot/internal/model"

type uiState struct {
	topUpKopecks int64
	awaitTopUp   bool
	awaitPromo   bool
	awaitShotReq int64
	rejectReq    int64
	// p2pAmtReq — заявка на пополнение, чью сумму админ сейчас вводит;
	// p2pAmtMsg — её карточка, которую заменит карточка с новой суммой.
	p2pAmtReq int64
	p2pAmtMsg int

	adminInput  string
	priceMonths int
	linkUID     int64
	// unlinkUID/unlinkRef — какую учётку админ подтверждает отвязать.
	unlinkUID int64
	unlinkRef string

	// panelPending — адрес или токен панели, не прошедшие проверку связи.
	panelPending *panelPending
	// panelURLDraft — новый адрес на другом сервере, ждущий токена.
	panelURLDraft *panelPending

	// grant — выбор на экранах выдачи подписки (см. grant.go).
	grant         *grantSel
	trialQuick    trialQuickDraft
	paymentNotice *paymentNoticeDraft

	// userQuery — последний поисковый запрос по пользователям, userPage —
	// страница его выдачи. В callback-данные запрос не положить (64 байта на
	// всё, а искать будут и по кириллице), поэтому он живёт здесь: по нему
	// листается выдача и в неё же возвращает «Назад» из карточки.
	userQuery string
	userPage  int

	// planCode — тариф, поле которого админ вводит прямо сейчас. В
	// callback-данные ответа код не положить, а «тот тариф, что открыт» — не
	// ответ: пока ждём ввод, админ может открыть другой.
	planCode string
	// planEdit — тариф, чей редактор цен открыт. Нужен тумблерам сквадов: в их
	// callback-данные код тарифа не влезает рядом с UUID, поэтому код живёт
	// здесь, а callback несёт его отпечаток (см. planEditHash).
	planEdit string
	planPack string
	// plansPage — страница списка тарифов, на которой админ был последний раз.
	// Без неё любое действие возвращало бы его на первую страницу, и протащить
	// тариф вверх с третьей страницы значило бы листать заново после каждого
	// нажатия.
	plansPage int

	// Мастер создания приглашения: срок жизни в днях (шаг 1 из 2).
	inviteDays int

	panelSyncDone bool

	welcomeAwait       string
	awaitSectionBanner string
	// awaitLogo — ждём логотип для веб-интерфейса: "light" или "dark".
	awaitLogo     string
	awaitEmojiFor string
	// torAwait — админ вводит текст сообщения о снятии торрент-блокировки
	// (сохраняется вместе с entities, поэтому не через adminInput).
	torAwait bool

	// Редактор текстов: txtKey — текст, чью новую версию ждём сообщением,
	// txtDraft — присланный и проверенный вариант до «Сохранить», txtBack —
	// список, куда возвращает «Назад» из карточки, txtQuery — последний поиск,
	// txtTplMsg — сообщение-шаблон для копирования (убирается после правки).
	txtKey    string
	txtDraft  string
	txtBack   string
	txtQuery  string
	txtTplMsg int

	inputBack string

	// Свои кнопки меню (menubuttons.go): mbtID — кнопка, чей текст или адрес
	// админ сейчас вводит; mbtDraft — новая кнопка между шагами мастера.
	mbtID    string
	mbtDraft *model.MenuButton

	// Геочек: geoNode — открытая нода, geoInbound — её инбаунд, которому
	// выбирают выход. Два UUID в callback-данные не влезают.
	geoNode    string
	geoInbound string
	// geoName — чему вводят название: «service:код» или «item:блок:строка».
	geoName string

	broadcastText string
	// bcastSegs — кому уйдёт рассылка; пусто — всем.
	bcastSegs bcastSegs

	p2pSubmitMsgID int
	p2pShotMsgID   int

	// Мастер переезда с remnashop: ждём файл дампа.
	awaitRSDump bool

	// Восстановление базы: ждём файл бэкапа.
	awaitBackup bool

	// Список блокировок: ждём txt-файл.
	awaitBlocklist bool

	// Импорт тарифа: ждём JSON-файл; разобранный тариф держится здесь до
	// подтверждения (pln:impok).
	awaitPlanImport bool
	planImport      *telegramPlanImport

	// pendingPlanOffer — карточка тарифа, отложенная до принятия условий:
	// человек пришёл по ссылке на скрытый тариф, а после «Принимаю» не должен
	// оказаться на витрине «Базового» (там тарифа по ссылке нет). Вместе с
	// видом карточки — ключ ссылки, иначе после перевыпуска её не вернуть.
	pendingPlanOffer *offerMemo

	// lastOffer — последняя показанная карточка тарифа: на неё возвращает
	// «Назад» с экрана способов оплаты (с той же плашкой и кнопками).
	lastOffer *offerMemo

	// pendingLegalHome — экран согласия показан на входе в бота (а не перед
	// покупкой): после «Принимаю» человека ведут в меню, а не на витрину.
	pendingLegalHome bool
}

func (a *App) getUI(chatID int64) *uiState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ui == nil {
		a.ui = map[int64]*uiState{}
	}
	st := a.ui[chatID]
	if st == nil {
		st = &uiState{}
		a.ui[chatID] = st
	}
	return st
}
