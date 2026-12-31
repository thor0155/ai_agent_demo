package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewAuthController,
	NewConversationController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(a *authController, c *conversationController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{a, c}
}
