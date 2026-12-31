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
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, c *conversationController, m *messageController, r *requestController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, c, m, r}
}
