//go:build wireinject

package main

import (
	itsmconfig "aiagentdemo/itsm/internal/config"
	"aiagentdemo/itsm/internal/dao"
	"aiagentdemo/itsm/internal/handler"
	"aiagentdemo/itsm/internal/server"
	"aiagentdemo/itsm/internal/service"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/logger"
	"github.com/thor0155/go-framework/obj"
	"github.com/thor0155/go-framework/tracing"
	"go.uber.org/zap"
)

func GenLogger(configHelper config.ConfigHelper) (*zap.Logger, error) {
	wire.Build(
		logger.ProvideSet,
	)
	return nil, nil
}

func GenLifecycle(logger *zap.Logger, configHelper config.ConfigHelper) (*obj.Lifecycle, error) {
	wire.Build(
		itsmconfig.NewConfig,
		handler.ProvideSet,
		service.ProvideSet,
		dao.ProvideSet,
		server.ProvideSet,
		postgres.ProvideSet,
		tracing.ProvideSet,
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
	)
	return nil, nil
}

func provideObjects(servers server.Objects, db postgres.Objects, tr tracing.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, servers...)
	results = append(results, db...)
	results = append(results, tr...)
	return results
}
