package model

import "errors"

// ErrP2PDecisionPartial means the request was updated, but the payment or a
// required follow-up could not be completed or verified.
var ErrP2PDecisionPartial = errors.New("P2P decision saved; payment follow-up incomplete")
