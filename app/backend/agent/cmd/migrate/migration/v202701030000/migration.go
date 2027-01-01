// Package v202701030000 adds the approver's decision to the requests for
// access. Never edit it after release; add a new migration instead.
package v202701030000

import (
	"github.com/cockroachdb/errors"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var up = []string{
	// comment is the approver's. A request still pending at expires_at ends
	// as "expired".
	`ALTER TABLE approvals
		ADD COLUMN comment    VARCHAR(500) NOT NULL DEFAULT '',
		ADD COLUMN decided_at TIMESTAMPTZ,
		ADD COLUMN expires_at TIMESTAMPTZ`,
	`UPDATE approvals SET expires_at = created_at + interval '7 days' WHERE risk_level = 'high'`,
	`ALTER TABLE approvals
		DROP CONSTRAINT approvals_status_check,
		ADD CONSTRAINT approvals_status_check
			CHECK (status IN ('pending', 'approved', 'executed', 'failed', 'rejected', 'expired'))`,
	// what a rollback has left
	`UPDATE approvals SET status = error_code, error_code = ''
		WHERE status = 'failed' AND error_code IN ('rejected', 'expired')`,
	`UPDATE approvals SET decided_at = COALESCE(finished_at, created_at)
		WHERE risk_level = 'high' AND status NOT IN ('pending', 'expired')`,
	`ALTER TABLE approvals
		ADD CONSTRAINT approvals_expiry_check CHECK ((risk_level = 'high') = (expires_at IS NOT NULL)),
		-- no code can get a high-risk request past "pending" without a decision
		ADD CONSTRAINT approvals_decision_check
			CHECK ((risk_level = 'high' AND status NOT IN ('pending', 'expired')) = (decided_at IS NOT NULL))`,
	`CREATE INDEX idx_approvals_approver ON approvals (approver_id, id DESC) WHERE approver_id IS NOT NULL`,
	`CREATE INDEX idx_approvals_expiry ON approvals (expires_at) WHERE status = 'pending'`,
}

var down = []string{
	// the older version knows neither status; "failed" is the nearest
	`ALTER TABLE approvals DROP CONSTRAINT approvals_decision_check, DROP CONSTRAINT approvals_expiry_check`,
	`UPDATE approvals SET error_code = status, status = 'failed' WHERE status IN ('rejected', 'expired')`,
	`ALTER TABLE approvals
		DROP CONSTRAINT approvals_status_check,
		ADD CONSTRAINT approvals_status_check CHECK (status IN ('pending', 'approved', 'executed', 'failed')),
		DROP COLUMN comment, DROP COLUMN decided_at, DROP COLUMN expires_at`,
	`DROP INDEX idx_approvals_approver`,
}

var GormMigration = &gormigrate.Migration{
	ID:       "202701030000",
	Migrate:  func(tx *gorm.DB) error { return run(tx, up) },
	Rollback: func(tx *gorm.DB) error { return run(tx, down) },
}

// run is all or nothing, so that a migration that failed can run again.
func run(db *gorm.DB, statements []string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, q := range statements {
			if err := tx.Exec(q).Error; err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}
