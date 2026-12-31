package migration

import (
	v202701010000 "aiagentdemo/agent/cmd/migrate/migration/v202701010000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202701010000.GormMigration,
	}
}
