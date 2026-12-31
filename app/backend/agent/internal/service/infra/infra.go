// Package infra builds the shared building blocks of the agent service from
// its config: the token issuer and verifier, the token version store and the
// rate limiter.
package infra

import (
	"aiagentdemo/agent/internal/config"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
)

const (
	// redisPrefix starts each of the agent service's Redis keys.
	redisPrefix = "agent:"

	issuer   = "aiagentdemo-agent"
	audience = "employee"
)

func ProvideVersionStore(rdb db.RedisDB) *authx.RedisVersionStore {
	return authx.NewRedisVersionStore(rdb.Client, redisPrefix+"tv:")
}

func ProvideIssuer(cfg *config.Config) (*authx.Issuer, error) {
	key, err := authx.LoadPrivateKey(cfg.JWTPrivateKeyFile)
	if err != nil {
		return nil, err
	}
	return authx.NewIssuer(key, issuer, audience, cfg.AccessTTL), nil
}

func ProvideVerifier(cfg *config.Config, versions authx.TokenVersionStore) (*authx.Verifier, error) {
	key, err := authx.LoadPublicKey(cfg.JWTPublicKeyFile)
	if err != nil {
		return nil, err
	}
	return authx.NewVerifier(key, issuer, audience, versions), nil
}

func ProvideRateLimiter(cfg *config.Config, rdb db.RedisDB) *httpx.RateLimiter {
	return httpx.NewRateLimiter(rdb.Client, redisPrefix+"rl:").Scaled(cfg.RateLimitMultiplier)
}
