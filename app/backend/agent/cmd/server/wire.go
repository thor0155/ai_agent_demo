//go:build wireinject

package main

import (
	agentconfig "aiagentdemo/agent/internal/config"
	"aiagentdemo/agent/internal/dao"
	"aiagentdemo/agent/internal/handler"
	"aiagentdemo/agent/internal/server"
	"aiagentdemo/agent/internal/service"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db"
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
		agentconfig.NewConfig,
		handler.ProvideSet,
		service.ProvideSet,
		dao.ProvideSet,
		server.ProvideSet,
		postgres.ProvideSet,
		// not db.ProvideSet, which brings MySQL too
		db.NewRedisConfig,
		db.NewRedisDB,
		tracing.ProvideSet,
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
	)
	return nil, nil
}

func provideObjects(servers server.Objects, pg postgres.Objects, rdb db.RedisDB, tr tracing.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, servers...)
	results = append(results, pg...)
	results = append(results, rdb)
	results = append(results, tr...)
	return results
}
