package service

import (
	"aiagentdemo/agent/internal/service/access"
	"aiagentdemo/agent/internal/service/auth"
	"aiagentdemo/agent/internal/service/chat"
	"aiagentdemo/agent/internal/service/conversations"
	"aiagentdemo/agent/internal/service/docs"
	"aiagentdemo/agent/internal/service/infra"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	access.ProvideSet,
	auth.ProvideSet,
	conversations.ProvideSet,
	docs.ProvideSet,
	chat.ProvideSet,
)
