package chat

import (
	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/config"
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/conversationd"
	"aiagentdemo/agent/internal/dao/rund"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db/postgres"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(ProvideService)

func ProvideService(cfg *config.Config, db postgres.DB, accounts accountd.AccountDao, conversations conversationd.ConversationDao,
	runs rund.RunDao, loop *agent.Loop, log *zap.Logger) *Service {
	return NewService(db, accounts, conversations, runs, loop, cfg.RunTimeout, log)
}
