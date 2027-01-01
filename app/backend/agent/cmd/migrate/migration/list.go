package migration

import (
	v202701010000 "aiagentdemo/agent/cmd/migrate/migration/v202701010000"
	v202701020000 "aiagentdemo/agent/cmd/migrate/migration/v202701020000"
	v202701030000 "aiagentdemo/agent/cmd/migrate/migration/v202701030000"
	v202701040000 "aiagentdemo/agent/cmd/migrate/migration/v202701040000"
	v202701050000 "aiagentdemo/agent/cmd/migrate/migration/v202701050000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202701010000.GormMigration,
		v202701020000.GormMigration,
		v202701030000.GormMigration,
		v202701040000.GormMigration,
		v202701050000.GormMigration,
	}
}
