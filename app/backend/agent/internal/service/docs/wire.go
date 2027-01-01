package docs

import (
	"time"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/ticker"
)

var ProvideSet = wire.NewSet(NewService, ProvideWorker)

// Worker runs Service.Index as a server of the lifecycle.
type Worker struct{ *ticker.Loop }

func ProvideWorker(s *Service) Worker {
	return Worker{ticker.New("docs-worker", 10*time.Second, s.Index)}
}
