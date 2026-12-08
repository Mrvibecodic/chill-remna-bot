package model

import "errors"

// ErrPlanChangePartial means the plan was saved but a follow-up write failed.
var ErrPlanChangePartial = errors.New("plan saved; follow-up incomplete")

// ErrPlanChanged — тариф изменился или исчез после предпросмотра действия.
var ErrPlanChanged = errors.New("plan changed since preview")

// ErrPanelUnlinkPartial — учётка отвязана в панели, а срок подписки в боте
// не стёрт.
var ErrPanelUnlinkPartial = errors.New("panel unlinked, local expiry update failed")
