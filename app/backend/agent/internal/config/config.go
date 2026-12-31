// Package config holds the agent service settings (key "agent" in
// configs/server*.yaml).
package config

import (
	"time"

	"aiagentdemo/agent/internal/llm/claude"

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
	Model      claude.Config `mapstructure:"model"`
	Itsm       Itsm          `mapstructure:"itsm"`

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
	return &cfg, nil
}
