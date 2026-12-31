package dao

import (
	"aiagentdemo/itsm/internal/dao/accessd"
	"aiagentdemo/itsm/internal/dao/ticketd"
	"aiagentdemo/itsm/internal/dao/userd"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	userd.ProvideSet,
	ticketd.ProvideSet,
	accessd.ProvideSet,
)
