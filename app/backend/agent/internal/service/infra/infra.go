// Package infra builds the shared building blocks of the agent service from
// its config: the token issuer and verifier, the token version store, the
// rate limiter, and the agent with its model and its tools.
package infra

import (
	"slices"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/config"
	"aiagentdemo/agent/internal/embed"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/provider"
	"aiagentdemo/agent/internal/service/access"
	"aiagentdemo/agent/internal/service/docs"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/agent/internal/tool/accesstool"
	"aiagentdemo/agent/internal/tool/doctool"
	"aiagentdemo/agent/internal/tool/itsmtool"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
	"github.com/thor0155/go-framework/tracing"
	"go.uber.org/zap"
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

func ProvideItsmClient(cfg *config.Config, tr tracing.HTTPClientBinder) (*itsm.Client, error) {
	token, err := security.ReadSecretFile(cfg.Itsm.InternalTokenFile)
	if err != nil {
		return nil, err
	}
	return itsm.New(cfg.Itsm.URL, token, cfg.Itsm.Timeout, tr), nil
}

func ProvideTools(c *itsm.Client, a *access.Service, d *docs.Service) (*tool.Set, error) {
	return tool.NewSet(slices.Concat(itsmtool.New(c), accesstool.New(a), doctool.New(d))...)
}

func ProvideModel(cfg *config.Config, log *zap.Logger) (llm.Model, error) {
	return provider.New(cfg.Model, log)
}

func ProvideEmbedder(cfg *config.Config) (embed.Embedder, error) {
	return embed.NewOllama(cfg.Docs.EmbeddingModel)
}

func ProvideLoop(cfg *config.Config, m llm.Model, tools *tool.Set, log *zap.Logger) (*agent.Loop, error) {
	limits, err := agent.LimitsFor(cfg.Model.Context)
	if err != nil {
		return nil, err
	}
	return agent.NewLoop(m, tools, limits, log), nil
}
