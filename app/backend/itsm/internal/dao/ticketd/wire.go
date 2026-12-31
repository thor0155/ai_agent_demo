package ticketd

import "github.com/google/wire"

var ProvideSet = wire.NewSet(NewTicketDao)
