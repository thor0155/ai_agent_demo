package handler

import (
	"aiagentdemo/agent/internal/web"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewAuthController,
	NewConversationController,
	NewMessageController,
	NewRequestController,
	NewApprovalController,
	web.NewController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, c *conversationController, m *messageController, r *requestController,
	p *approvalController, w *web.Controller) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, c, m, r, p, w}
}
