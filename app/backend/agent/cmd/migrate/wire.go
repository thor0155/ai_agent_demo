//go:build wireinject

package main

import (
	"aiagentdemo/agent/cmd/migrate/docs"
	"aiagentdemo/agent/cmd/migrate/migration"
	"aiagentdemo/agent/cmd/migrate/seed"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/cmder"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/logger"
	"github.com/thor0155/go-framework/migrator"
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
		cmder.ProvideSet,
		migrator.NewMigrateCmder,
		migrator.NewGormMigrationCmder,
		migrator.ProvideGormMigrationRunners,
		migration.GetGormMigrations,
		seed.NewConfig,
		seed.NewCmder,
		docs.NewCmder,
		provideCmders,
		postgres.ProvideSet,
		tracing.DisabledSet, // a migration traces nothing
		obj.LifecycleWithObjectsWireSet,
		obj.ProvideEmptyLifecycleOptions,
		provideObjects,
		provideGormProducer,
	)
	return nil, nil
}

func provideCmders(root *migrator.MigrateCmder, gorm *migrator.GormMigrationCmder, seed *seed.Cmder, docs *docs.Cmder) cmder.Cmders {
	return cmder.Cmders{root, gorm, seed, docs}
}

func provideObjects(db postgres.Objects, cmder cmder.Objects) obj.Objects {
	var results obj.Objects
	results = append(results, cmder...)
	results = append(results, db...)
	return results
}

func provideGormProducer(db postgres.DB) migrator.GormProducerFunc {
	return db.Client
}
