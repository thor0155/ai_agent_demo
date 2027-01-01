package access

import (
	"context"
	"time"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/ticker"
)

var ProvideSet = wire.NewSet(NewService, ProvideWorker)

// Worker runs Service.Expire and Service.Retry as a server of the lifecycle.
type Worker struct{ *ticker.Loop }

func ProvideWorker(s *Service) Worker {
	return Worker{ticker.New("access-worker", 10*time.Second, func(ctx context.Context) {
		s.Expire(ctx)
		s.Retry(ctx)
	})}
}
