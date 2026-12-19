package model

import "errors"

// ErrWhitelistPartial means part of the requested allowlist change succeeded.
var ErrWhitelistPartial = errors.New("allowlist change incomplete")
