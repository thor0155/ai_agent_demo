package access

import (
	"time"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/ticker"
)

var ProvideSet = wire.NewSet(NewService, ProvideRetrier)

// Retrier runs Service.Retry as a server of the lifecycle.
type Retrier struct{ *ticker.Loop }

func ProvideRetrier(s *Service) Retrier {
	return Retrier{ticker.New("access-retrier", 10*time.Second, s.Retry)}
}
