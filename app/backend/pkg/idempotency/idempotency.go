// Package idempotency reads the key that names a write, so that sending it
// again does not run it again. Each API keeps its keys with a unique
// constraint and refuses a key used for another request with
// apierr.IdempotencyKeyReusedError.
package idempotency

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
)

const (
	Header = "Idempotency-Key"
	// MaxKey is the longest key, in bytes.
	MaxKey = 128
)

// Key returns the request's key, of visible ASCII characters; a write without
// one is refused.
func Key(c *gin.Context) (string, error) {
	key := c.GetHeader(Header)
	if key == "" || len(key) > MaxKey || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "missing or invalid "+Header)
	}
	return key, nil
}
