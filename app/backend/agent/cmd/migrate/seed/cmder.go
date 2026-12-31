package seed

import (
	"github.com/cockroachdb/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db/postgres"
	"go.uber.org/zap"
)

// Cmder is the seed subcommand: seed [--reset].
type Cmder struct {
	cfg   *Config
	db    postgres.DB
	log   *zap.Logger
	reset bool
}

var _ cmder.Cmder = (*Cmder)(nil)

func NewCmder(cfg *Config, db postgres.DB, log *zap.Logger) *Cmder {
	return &Cmder{cfg: cfg, db: db, log: log.Named("seed")}
}

func (*Cmder) Command() string                   { return "seed" }
func (*Cmder) Description() string               { return "load the demo accounts into an empty database" }
func (*Cmder) ProvideArgs() cobra.PositionalArgs { return cobra.NoArgs }

func (c *Cmder) FlagSet(f *pflag.FlagSet) {
	f.BoolVar(&c.reset, "reset", false, "delete everything in the database first (not in production)")
}

func (c *Cmder) Run(ctx cmder.CmderContext) {
	if err := checkReset(c.reset, config.GetEnvName()); err != nil {
		ctx.Error(err)
		return
	}
	loaded, err := Load(c.db.Session().WithContext(ctx), c.cfg.DemoPassword, c.reset)
	if err != nil {
		ctx.Error(err)
		return
	}
	if loaded {
		c.log.Info("demo accounts loaded")
	} else {
		c.log.Info("the database has data already; nothing loaded")
	}
}

func checkReset(reset bool, env config.EnvironmentName) error {
	if reset && env == config.EnvironmentProduction {
		return errors.New("seed --reset is refused in production")
	}
	return nil
}
