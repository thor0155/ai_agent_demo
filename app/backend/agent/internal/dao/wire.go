package dao

import (
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/conversationd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	accountd.ProvideSet,
	conversationd.ProvideSet,
)
