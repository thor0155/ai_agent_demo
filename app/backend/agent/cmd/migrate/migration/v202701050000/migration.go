// Package v202701050000 keeps with an answer what it rests on. Never edit it
// after release; add a new migration instead.
package v202701050000

import (
	"github.com/cockroachdb/errors"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var up = []string{
	// sources is a copy of the passages, because the documents change after
	// the answer; NULL when the run did not search them. looked_up says that
	// a tool has looked something up, be it that there is no such thing.
	`ALTER TABLE runs ADD COLUMN sources JSON, ADD COLUMN looked_up BOOLEAN NOT NULL DEFAULT false`,
	`UPDATE runs SET looked_up = true WHERE id IN (SELECT run_id FROM tool_calls 
		WHERE outcome = 'ok' OR outcome = 'refused' AND error_code NOT IN ('InvalidInput', 'UnknownTool', 'TooManyToolCalls'))`,
}

var GormMigration = &gormigrate.Migration{
	ID: "202701050000",
	Migrate: func(db *gorm.DB) error {
		return db.Transaction(func(tx *gorm.DB) error {
			for _, q := range up {
				if err := tx.Exec(q).Error; err != nil {
					return errors.WithStack(err)
				}
			}
			return nil
		})
	},
	Rollback: func(tx *gorm.DB) error {
		return errors.WithStack(tx.Exec("ALTER TABLE runs DROP COLUMN sources, DROP COLUMN looked_up").Error)
	},
}
