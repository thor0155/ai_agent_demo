package migration

import (
	v202612310000 "aiagentdemo/itsm/cmd/migrate/migration/v202612310000"

	"github.com/go-gormigrate/gormigrate/v2"
)

func GetGormMigrations() []*gormigrate.Migration {
	return []*gormigrate.Migration{
		v202612310000.GormMigration,
	}
}
