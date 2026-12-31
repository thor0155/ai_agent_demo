// Package accountd reads accounts and revokes their tokens.
package accountd

import (
	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AccountDao interface {
	// FindByEmail returns the account, or nil when there is none. The email
	// must be in lower case.
	FindByEmail(db *gorm.DB, email string) (*entity.Account, error)
	// BumpTokenVersion raises the account's token version and returns the new
	// one.
	BumpTokenVersion(db *gorm.DB, id uint64) (uint32, error)
}

type accountDao struct{}

func NewAccountDao() AccountDao { return &accountDao{} }

func (*accountDao) FindByEmail(db *gorm.DB, email string) (*entity.Account, error) {
	var a entity.Account
	err := db.Where("email = ?", email).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &a, nil
}

func (*accountDao) BumpTokenVersion(db *gorm.DB, id uint64) (uint32, error) {
	var a entity.Account
	res := db.Model(&a).Clauses(clause.Returning{Columns: []clause.Column{{Name: "token_version"}}}).
		Where("id = ?", id).Update("token_version", gorm.Expr("token_version + 1"))
	if res.Error != nil {
		return 0, errors.WithStack(res.Error)
	}
	if res.RowsAffected == 0 {
		return 0, errors.Newf("no account %d", id)
	}
	return a.TokenVersion, nil
}
