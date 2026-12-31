package service

import (
	"aiagentdemo/itsm/internal/service/access"
	"aiagentdemo/itsm/internal/service/infra"
	"aiagentdemo/itsm/internal/service/tickets"
	"aiagentdemo/itsm/internal/service/users"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	users.ProvideSet,
	tickets.ProvideSet,
	access.ProvideSet,
)
