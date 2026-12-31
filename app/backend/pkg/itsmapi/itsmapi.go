// Package itsmapi is what the ITSM service and its callers must agree on.
package itsmapi

import "aiagentdemo/pkg/idempotency"

const (
	// PathPrefix is where the API lives.
	PathPrefix = "/api/itsm/v1"
	// HeaderActingUser carries the ID of the user a call is made for. ITSM
	// believes it only next to the internal token, and shows that user's data
	// alone.
	HeaderActingUser = "X-Acting-User"
	// HeaderIdempotencyKey names a write, so that sending it again does not
	// run it again. Keys belong to the acting user.
	HeaderIdempotencyKey = idempotency.Header
	// MaxIdempotencyKey is the longest key, in bytes.
	MaxIdempotencyKey = idempotency.MaxKey
)
