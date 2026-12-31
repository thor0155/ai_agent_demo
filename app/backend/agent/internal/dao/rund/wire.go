package rund

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewRunDao)
