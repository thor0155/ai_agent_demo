package service

import (
	"aiagentdemo/agent/internal/service/auth"
	"aiagentdemo/agent/internal/service/chat"
	"aiagentdemo/agent/internal/service/conversations"
	"aiagentdemo/agent/internal/service/infra"

	"github.com/google/wire"
)

var ProvideSet = wire.NewSet(
	infra.ProvideSet,
	auth.ProvideSet,
	conversations.ProvideSet,
	chat.ProvideSet,
)
