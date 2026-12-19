package model

import "errors"

const (
	AdminAccessRequestP2P     = "p2p"
	AdminAccessRequestCabinet = "cabinet"
)

type AdminAccessRequest struct {
	UserID      string `json:"user_id"`
	Name        string `json:"name"`
	Username    string `json:"username"`
	Email       string `json:"email,omitempty"`
	RequestedAt string `json:"requested_at"`
}

// ErrAccessRequestDecided — заявку уже решили (в боте, в другой вкладке)
// или подали заново после показанной карточки.
var ErrAccessRequestDecided = errors.New("access request already decided")
