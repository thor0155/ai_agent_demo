// Package seed loads the demo accounts: one for each user of the ITSM sample
// data, all with the same password.
package seed

import (
	_ "embed"
	"time"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/security"
	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
)

//go:embed data/accounts.yaml
var accountsFile []byte

type accountRow struct {
	ItsmUserID uint64 `yaml:"itsm_user_id"`
	Email      string `yaml:"email"`
}

func readAccounts() ([]accountRow, error) {
	var rows []accountRow
	if err := yaml.Unmarshal(accountsFile, &rows); err != nil {
		return nil, errors.Wrap(err, "accounts.yaml")
	}
	return rows, nil
}

// Load fills an empty database and reports true. A database with accounts is
// left as it is, unless reset is set: then everything in it, conversations
// included, is deleted first.
func Load(db *gorm.DB, password string, reset bool) (bool, error) {
	if !security.ValidatePasswordPolicy(password) {
		return false, errors.New("the demo password (DEMO_PASSWORD) needs 8 to 128 characters, with a letter and a digit")
	}
	loaded := false
	err := db.Transaction(func(tx *gorm.DB) error {
		// two seeds at once: the second waits, then finds the accounts
		if err := tx.Exec("LOCK TABLE accounts IN EXCLUSIVE MODE").Error; err != nil {
			return errors.WithStack(err)
		}
		var accounts int64
		if err := tx.Model(&entity.Account{}).Count(&accounts).Error; err != nil {
			return errors.WithStack(err)
		}
		if accounts > 0 && !reset {
			return nil
		}
		// also when empty: RESTART IDENTITY makes the IDs start at 1
		if err := tx.Exec("TRUNCATE approvals, tool_calls, messages, runs, conversations, accounts RESTART IDENTITY").Error; err != nil {
			return errors.WithStack(err)
		}
		loaded = true
		return load(tx, password)
	})
	return loaded, err
}

func load(tx *gorm.DB, password string) error {
	rows, err := readAccounts()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	accounts := make([]*entity.Account, 0, len(rows))
	for _, r := range rows {
		hash, err := security.HashPassword(password) // a salt for each
		if err != nil {
			return err
		}
		accounts = append(accounts, &entity.Account{Email: r.Email, PasswordHash: hash, ItsmUserID: r.ItsmUserID,
			// Redis may still hold the version of the account that had this ID
			// before a reset, and never lowers it: start above it.
			TokenVersion: uint32(now.Unix()), CreatedAt: now})
	}
	return errors.WithStack(tx.Create(&accounts).Error)
}
