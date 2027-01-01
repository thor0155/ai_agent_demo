package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewAuthController,
	NewConversationController,
	NewMessageController,
	NewRequestController,
	NewApprovalController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, c *conversationController, m *messageController, r *requestController,
	p *approvalController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, c, m, r, p}
}
