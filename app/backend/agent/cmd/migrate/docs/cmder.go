package docs

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/db/postgres"
	"go.uber.org/zap"
)

// Cmder is the docs subcommand. Unlike seed it runs with every deployment.
type Cmder struct {
	db  postgres.DB
	log *zap.Logger
}

var _ cmder.Cmder = (*Cmder)(nil)

func NewCmder(db postgres.DB, log *zap.Logger) *Cmder { return &Cmder{db: db, log: log.Named("docs")} }

func (*Cmder) Command() string                   { return "docs" }
func (*Cmder) Description() string               { return "load the IT documents that are new or have changed" }
func (*Cmder) ProvideArgs() cobra.PositionalArgs { return cobra.NoArgs }
func (*Cmder) FlagSet(*pflag.FlagSet)            {}

func (c *Cmder) Run(ctx cmder.CmderContext) {
	written, deleted, err := Load(c.db.Session().WithContext(ctx))
	if err != nil {
		ctx.Error(err)
		return
	}
	c.log.Info("documents loaded", zap.Int("written", written), zap.Int("deleted", deleted))
}
