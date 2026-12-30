package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"remnabot/internal/model"
)

var telegramAuditedActions = map[string]bool{
	"adm:toggle": true, "adm:rotate": true, "adm:openall": true, "adm:uok": true, "adm:uno": true, "adm:wok": true, "adm:wno": true, "adm:pok": true, "adm:pno": true,
	"star:toggle": true, "star:refund": true,
	"usr:blockbot": true, "usr:blocksub": true, "usr:blockboth": true, "usr:unblockbot": true, "usr:unblocksub": true, "usr:unblockboth": true, "usr:delfull": true, "usr:delbot": true,
	"usr:wlon": true, "usr:wloff": true, "usr:wlclearok": true, "usr:wldel": true, "usr:p2pon": true, "usr:p2poff": true, "usr:grok": true, "usr:pg": true, "usr:unlinkok": true,
	"upd:toggle": true, "upd:setchan": true, "upd:now": true,
	"torj:tadm": true, "torj:tusr": true, "torj:unb": true, "torj:ign": true, "torj:reset": true, "torj:test": true,
	"bk:apply": true, "bk:now": true, "bk:apon": true, "bk:h": true, "bk:dme": true, "bk:dnobot": true,
	"rsimp:apply": true, "pauth:keyclear": true, "pauth:cookieclear": true, "pauth:force": true, "mn:toggle": true,
	"alog:clear":   true,
	"ctc:clear":    true,
	"pay:noticeok": true,
	"pln:toggle":   true, "pln:up": true, "pln:down": true, "pln:newk": true, "pln:dup": true, "pln:delyes": true, "pln:impok": true, "pln:avmc": true, "pln:avlx": true, "pln:asrs": true, "pln:pkxy": true,
	"pln:sts": true, "pln:sqc": true, "pln:asm": true, "pln:asqc": true, "pln:rft": true,
	"pln:avm": true, "pln:avrkc": true, "pln:tcl": true, "plq:i": true, "plq:e": true, "plq:a": true,
	"trial:toggle": true, "trial:allowbuy": true, "trial:email": true, "trial:addsub": true, "trial:resettoggle": true, "trial:hwidset": true, "trial:setstrat": true,
	"trial:intsq": true, "trial:extsq": true, "sqd:int": true, "sqd:ext": true,
	"grace:toggle": true, "grace:exit": true, "grace:hwidset": true, "grace:setstrat": true, "grace:intsq": true, "grace:extsq": true,
	"gadm:toggle": true, "gadm:run": true, "gadm:b": true, "gadm:i": true, "gadm:set": true,
	"gadm:group": true, "gadm:cols": true, "gadm:hide": true, "gadm:style": true, "gadm:bu": true, "gadm:bd": true,
	"gadm:svh": true, "gadm:svt": true, "gadm:svu": true, "gadm:svd": true, "gadm:svr": true,
	"gadm:stt": true, "gadm:stx": true, "gadm:strst": true,
	"gadm:scf": true, "gadm:scu": true, "gadm:scd": true, "gadm:scs": true, "gadm:sca": true, "gadm:scg": true, "gadm:scp": true, "gadm:sck": true,
	"gadm:sct": true, "gadm:scc": true, "gadm:scx": true, "gadm:scrst": true,
	"bc:send": true, "bc:stop": true, "tx:ok": true, "tx:ry": true, "tx:hdy": true, "tx:kp": true, "tx:ray": true, "tx:t": true,
	"trb:toggle": true, "trb:ps": true, "trb:rm": true, "trb:fgy": true,
	"yk:toggle": true, "yk:auto": true, "cb:toggle": true, "pl:toggle": true, "pl:method": true, "hl:toggle": true, "ym:toggle": true, "ym:paytype": true,
	"pacc:t":     true,
	"ref:toggle": true, "ref:kind": true, "ref:when": true, "ref:ikind": true,
	"ntf:trial": true, "ntf:sub": true, "ntf:w": true, "wh:public": true, "wh:apply": true,
	"wui:design": true, "wui:theme": true, "wui:best": true, "wui:logodel": true, "wui:logoddel": true, "wui:logoreset": true,
	"devadm:list": true, "devadm:platform": true, "devadm:model": true, "devadm:ua": true, "devadm:hwid": true, "devadm:dates": true,
	"addsub:toggle": true, "addsub:int": true, "addsub:sync": true,
	"acc:mode": true, "acc:close": true, "acc:ref": true, "acc:revoke": true, "acc:del": true, "acc:blclearok": true,
	"wal:topup": true, "wal:forecast": true, "leg:menu": true, "leg:buy": true, "leg:start": true, "leg:pay": true, "leg:resetok": true,
	"pr:del": true, "pr:off": true, "pr:on": true, "menu:miniapptoggle": true, "menu:mailtoggle": true, "menu:mailmode": true, "menu:mailtls": true, "menu:cablogout": true,
	"sec:reset": true, "menu:adminwebtoggle": true, "menu:adminwebtg": true, "menu:adminwebpwd": true, "menu:adminweblogout": true,
	"menu:cabtoggle": true, "menu:cabapptg": true, "menu:cabappem": true, "menu:cabfp": true, "menu:cabtgl": true, "menu:cabchatvis": true,
	"botlang:ru": true, "botlang:en": true,
	"mbt:top": true, "mbt:delok": true, "mbt:k": true, "mbt:a": true, "mbt:s": true, "mbt:h": true, "mbt:r": true, "mbt:up": true, "mbt:dn": true,
}

var telegramAuditedInputs = map[string]bool{
	"cards": true, "price": true, "starprice": true, "p2p_amt": true,
	"plan_name": true, "plan_desc": true, "plan_icon": true, "plan_access": true, "plan_addsub_name": true, "plan_addsub_desc": true, "plan_addsub_gb": true,
	"panel_url": true, "panel_token": true, "panel_apikey": true, "panel_cookie": true, "subdomain": true,
	"wh_addr": true, "wh_base": true, "wh_secret": true, "wh_domain": true,
	"bk_pass": true, "bk_chat": true, "bk_bot": true,
	"mn_login": true, "mn_pass": true, "mn_name": true,
	"cb_token": true, "cb_asset": true, "hl_merchant": true, "hl_key": true, "hl_tocur": true, "hl_subtract": true, "hl_lifetime": true, "hl_return": true,
	"pl_merchant": true, "pl_secret": true, "pl_return": true, "p2p_cur": true,
	"addsub_gb": true, "addsub_name": true, "addsub_desc": true, "ntf_trial_days": true,
	"ctc_group": true, "ctc_support": true, "cab_chat": true, "grant_days": true,
	"trial_days": true, "trial_gb": true, "trial_hwid": true, "trial_reset_pct": true, "trial_reset_max": true,
	"grace_days": true, "grace_gb": true, "grace_hwid": true, "geo_days": true, "geo_name": true, "geo_icon": true,
	"baseprice": true, "ykprice": true, "traffic_gb": true, "device_per": true, "device_limit": true, "currency": true,
	"plan_t_price": true, "plan_t_stars": true, "plan_t_gb": true, "plan_t_refgb": true,
	"plan_pk_add": true, "plan_pk_gb": true, "plan_pk_price": true, "plan_pk_stars": true,
	"link_panel": true, "bcast": true,
	"yk_shop": true, "yk_secret": true, "yk_return": true, "yk_autodays": true, "yk_cur": true,
	"ym_receiver": true, "ym_secret": true, "ym_client": true, "ym_csecret": true, "ym_token": true, "ym_return": true,
	"trb_key": true, "trb_url": true, "trb_plid": true, "trb_plurl": true,
	"ref_value": true, "ref_invitee_value": true, "ref_percent": true, "torrent_strike": true,
	"wui_name": true, "wui_accent": true, "wui_logourl": true, "wui_logodurl": true,
	"adminweb_login": true, "adminweb_pass": true, "adminweb_path": true,
	"inv_days": true, "inv_uses": true,
	"leg_terms_text": true, "leg_terms_url": true, "leg_privacy_text": true, "leg_privacy_url": true,
	"promo_create": true, "wl_add": true, "trial_q_days": true, "trial_q_gb": true, "trial_q_hwid": true,
	"plan_q_price": true, "plan_q_traffic": true, "plan_q_hwid": true, "plan_traffic_gb": true,
	"mbt_new_url": true, "mbt_text": true, "mbt_url": true, "mbt_icon": true,
	"cab_path": true, "cab_title": true, "cab_desc": true, "cab_favicon": true,
	"mail_from": true, "mail_fromname": true, "mail_host": true, "mail_user": true, "mail_pass": true, "mail_apiurl": true, "mail_apikey": true,
}

func (a *App) auditTelegramInput(ctx context.Context, chatID int64) {
	a.auditTelegramInputResult(ctx, a.telegramInputAction(chatID), 0)
}

func (a *App) telegramInputAction(chatID int64) string {
	ui := a.getUI(chatID)
	switch {
	case ui.txtKey != "":
		return "input:text"
	case ui.welcomeAwait != "":
		return "input:welcome"
	case ui.awaitEmojiFor != "":
		return "input:emoji"
	case ui.awaitLogo != "":
		return "input:logo"
	case ui.awaitSectionBanner != "":
		return "input:banner"
	case ui.torAwait:
		return "input:torrent_unblock_text"
	case ui.rejectReq > 0:
		return "input:p2p_reject"
	case telegramAuditedInputs[ui.adminInput]:
		return "input:" + ui.adminInput
	default:
		return ""
	}
}

func (a *App) auditTelegramInputResult(ctx context.Context, action string, status int) {
	if action == "" || a.cfg == nil || a.cfg.AdminID == 0 {
		return
	}
	a.recordAdminAudit(ctx, a.cfg.AdminID, "telegram", action, "", status)
}

func (a *App) auditTelegramAction(ctx context.Context, data string) {
	a.auditTelegramActionResult(ctx, data, 0)
}

type telegramAuditStatusKey struct{}

const (
	telegramAuditOK       = 200
	telegramAuditAccepted = 202
	telegramAuditPartial  = 207
	telegramAuditFailed   = 409
)

func setTelegramAuditStatus(ctx context.Context, status int) {
	if audit, ok := ctx.Value(telegramAuditStatusKey{}).(*atomic.Int32); ok {
		audit.Store(int32(status))
	}
}

// A configuration save is the outcome for ordinary settings. Operations with
// multiple effects can still report their more specific result explicitly.
func setTelegramAuditConfigStatus(ctx context.Context, status int) {
	if audit, ok := ctx.Value(telegramAuditStatusKey{}).(*atomic.Int32); ok {
		audit.CompareAndSwap(0, int32(status))
	}
}

func setTelegramAuditError(ctx context.Context, err error) {
	if err != nil {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
	} else {
		setTelegramAuditStatus(ctx, telegramAuditOK)
	}
}

func (a *App) auditTelegramActionResult(ctx context.Context, data string, status int) {
	parts := strings.SplitN(data, ":", 4)
	if len(parts) < 2 {
		return
	}
	action := parts[0] + ":" + parts[1]
	if !telegramAuditedActions[action] {
		return
	}
	target := ""
	if len(parts) > 2 && (parts[0] == "usr" || parts[0] == "adm" || action == "torj:ign" || action == "pay:noticeok") {
		if id, err := strconv.ParseInt(parts[2], 10, 64); err == nil && (action != "torj:ign" || id > 0) {
			target = strconv.FormatInt(id, 10)
		}
	}
	if a.cfg == nil || a.cfg.AdminID == 0 {
		return
	}
	a.recordAdminAudit(ctx, a.cfg.AdminID, "telegram", action, target, status)
}

func (a *App) AdminWebRecordAudit(ctx context.Context, actor int64, action, target string, status int) error {
	if actor == 0 || len(action) > 256 || len(target) > 32 {
		return errors.New("invalid audit entry")
	}
	st := a.storeRef()
	if st == nil {
		return errors.New("storage unavailable")
	}
	return st.AddAdminAudit(ctx, actor, "web", action, target, status)
}

func (a *App) recordBackgroundAdminAudit(ctx context.Context, actor int64, source, action string, status int) {
	a.recordAdminAudit(ctx, actor, source, action, "", status)
}

func (a *App) recordAdminAudit(ctx context.Context, actor int64, source, action, target string, status int) {
	st := a.storeRef()
	if st == nil || actor == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := st.AddAdminAudit(ctx, actor, source, action, target, status); err != nil && a.log != nil {
		a.log.Warn("admin audit write failed", "err", err)
	}
}

func (a *App) AdminWebAudit(ctx context.Context, page int) ([]model.AdminAuditEntry, int, error) {
	if page < 0 || page > 100000 {
		return nil, 0, errors.New("invalid page")
	}
	st := a.storeRef()
	if st == nil {
		return nil, 0, errors.New("storage unavailable")
	}
	items, total, err := st.ListAdminAudit(ctx, 20, page*20)
	if err != nil {
		return nil, 0, err
	}
	a.auditActors(ctx, st, items)
	return items, total, nil
}
