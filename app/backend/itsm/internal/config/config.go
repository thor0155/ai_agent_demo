// Package config holds the ITSM service settings (key "itsm" in
// configs/server*.yaml).
package config

import "github.com/thor0155/go-framework/config"

type Config struct {
	// InternalTokenFile holds the token the calling services send.
	InternalTokenFile string `mapstructure:"internalTokenFile"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	var cfg Config
	if err := helper.UnmarshalKey("itsm", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
