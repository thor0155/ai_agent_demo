// Package testdb gives the tests the service's own postgres component on a
// test database with the demo accounts.
package testdb

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"aiagentdemo/agent/cmd/migrate/migration"
	"aiagentdemo/agent/cmd/migrate/seed"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Password is every demo account's password.
const Password = "test-password-1"

// Image is the PostgreSQL that the service runs on, with the vector extension:
// for testenv.Postgres.Image.
const Image = "pgvector/pgvector:pg17"

// Init migrates and seeds: for testenv.Postgres.Init.
func Init(db *gorm.DB) error {
	if err := gormigrate.New(db, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate(); err != nil {
		return err
	}
	_, err := seed.Load(db, Password, false)
	return err
}

func Component(t *testing.T, env *testenv.Postgres) postgres.DB {
	t.Helper()
	u, err := url.Parse(env.DB(t).Dialector.(*gormpostgres.Dialector).DSN)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	password, _ := u.User.Password()
	cfg := &postgres.Config{Active: true, Host: u.Hostname(), Port: port, User: u.User.Username(), Password: password,
		DBName: strings.TrimPrefix(u.Path, "/"), SSLMode: "disable"}
	cfg.ApplyDefaults()
	db := postgres.New(cfg, nil, zap.NewNop())
	require.NoError(t, db.Init())
	t.Cleanup(func() { assert.NoError(t, db.Close(context.Background())) })
	return db
}
