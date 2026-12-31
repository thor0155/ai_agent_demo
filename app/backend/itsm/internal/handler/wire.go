package handler

import (
	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
)

var ProvideSet = wire.NewSet(
	NewItsmController,
	ProvideHttpRouters,
)

func ProvideHttpRouters(i *itsmController) httpserver.RouterRegistries {
	return httpserver.RouterRegistries{i}
}
