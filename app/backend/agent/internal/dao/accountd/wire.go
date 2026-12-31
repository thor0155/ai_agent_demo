package accountd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewAccountDao)
