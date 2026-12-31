package seed

import "github.com/thor0155/go-framework/config"

// Config is the key "seed" in configs/migrate*.yaml.
type Config struct {
	// DemoPassword is every demo account's password.
	DemoPassword string `mapstructure:"demoPassword"`
}

func NewConfig(helper config.ConfigHelper) (*Config, error) {
	var cfg Config
	if err := helper.UnmarshalKey("seed", &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
