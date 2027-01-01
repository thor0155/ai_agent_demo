package docd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewDocDao)
