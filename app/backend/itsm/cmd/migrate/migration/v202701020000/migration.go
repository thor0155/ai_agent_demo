// Package v202701020000 lets a user hold an access item once. Never edit it
// after release; add a new migration instead.
package v202701020000

import (
	"github.com/cockroachdb/errors"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var up = []string{
	// what was given twice so far: the first one stays
	`UPDATE access_requests r SET status = 'revoked'
		WHERE status = 'granted' AND EXISTS (SELECT 1 FROM access_requests first
			WHERE first.user_id = r.user_id AND first.item_id = r.item_id AND first.status = 'granted' AND first.id < r.id)`,
	`CREATE UNIQUE INDEX uq_access_requests_granted ON access_requests (user_id, item_id) WHERE status = 'granted'`,
}

var GormMigration = &gormigrate.Migration{
	ID: "202701020000",
	Migrate: func(tx *gorm.DB) error {
		for _, q := range up {
			if err := tx.Exec(q).Error; err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	},
	Rollback: func(tx *gorm.DB) error {
		return errors.WithStack(tx.Exec("DROP INDEX uq_access_requests_granted").Error)
	},
}
