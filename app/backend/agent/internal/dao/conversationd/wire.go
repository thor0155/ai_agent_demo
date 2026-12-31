package conversationd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewConversationDao)
