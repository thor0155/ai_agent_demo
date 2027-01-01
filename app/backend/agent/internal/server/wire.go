package server

import (
	"aiagentdemo/agent/internal/service/access"
	"aiagentdemo/agent/internal/service/docs"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/metrics"
	"github.com/thor0155/go-framework/obj"
)

var ProvideSet = wire.NewSet(
	// the process's Prometheus metrics, served by the HTTP server at /metrics
	metrics.ProvideSet,
	httpserver.ProvideSet,
	ProvideServerObjects,
)

type Objects obj.Objects

func ProvideServerObjects(s *httpserver.HttpServer, w access.Worker, d docs.Worker) Objects {
	return Objects{s, w, d}
}
