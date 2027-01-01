package dao

import (
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/approvald"
	"aiagentdemo/agent/internal/dao/conversationd"
	"aiagentdemo/agent/internal/dao/docd"
	"aiagentdemo/agent/internal/dao/rund"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	accountd.ProvideSet,
	approvald.ProvideSet,
	conversationd.ProvideSet,
	docd.ProvideSet,
	rund.ProvideSet,
)
