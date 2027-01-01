// Package config holds the agent service settings (key "agent" in
// configs/server*.yaml).
package config

import (
	"time"

	"aiagentdemo/agent/internal/llm"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/config"
)

type Config struct {
	// AccessTTL is how long a sign-in lasts.
	AccessTTL time.Duration `mapstructure:"accessTTL"`

	JWTPrivateKeyFile string `mapstructure:"jwtPrivateKeyFile"`
	JWTPublicKeyFile  string `mapstructure:"jwtPublicKeyFile"`

	// RunTimeout bounds one answer: every model and tool call of it.
	RunTimeout time.Duration `mapstructure:"runTimeout"`
	Model      llm.Config    `mapstructure:"model"`
	Itsm       Itsm          `mapstructure:"itsm"`
	Docs       Docs          `mapstructure:"docs"`

	// RateLimitMultiplier scales every rate limit (1 = production values).
	RateLimitMultiplier int64 `mapstructure:"rateLimitMultiplier"`
}

// Itsm is how to reach the ITSM service.
type Itsm struct {
	URL string `mapstructure:"url"`
	// InternalTokenFile holds the token ITSM knows this service by.
	InternalTokenFile string        `mapstructure:"internalTokenFile"`
	Timeout           time.Duration `mapstructure:"timeout"`
}

// Docs is how the IT documents are searched.
type Docs struct {
	// EmbeddingModel is the Ollama model that turns text into vectors.
	EmbeddingModel string `mapstructure:"embeddingModel"`
	// MinSimilarity is the least a passage must be like the question, from 0
	// to 1. Less means that the documents do not hold the answer. Every
	// embedding model needs its own value.
	MinSimilarity float64 `mapstructure:"minSimilarity"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	var cfg Config
	if err := helper.UnmarshalKey("agent", &cfg); err != nil {
		return nil, err
	}
	if cfg.AccessTTL <= 0 {
		return nil, errors.New("agent.accessTTL must be positive")
	}
	if cfg.RunTimeout <= 0 || cfg.Itsm.Timeout <= 0 {
		return nil, errors.New("agent.runTimeout and agent.itsm.timeout must be positive")
	}
	if cfg.Docs.MinSimilarity <= 0 || cfg.Docs.MinSimilarity >= 1 {
		return nil, errors.New("agent.docs.minSimilarity must be between 0 and 1")
	}
	return &cfg, nil
}
