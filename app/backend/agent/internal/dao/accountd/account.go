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
	// FindByID returns the account, or nil when there is none.
	FindByID(db *gorm.DB, id uint64) (*entity.Account, error)
	// FindByItsmUserID returns the account of the ITSM user, or nil when there
	// is none.
	FindByItsmUserID(db *gorm.DB, userID uint64) (*entity.Account, error)
	// BumpTokenVersion raises the account's token version and returns the new
	// one.
	BumpTokenVersion(db *gorm.DB, id uint64) (uint32, error)
}

type accountDao struct{}

func NewAccountDao() AccountDao { return &accountDao{} }

func (*accountDao) FindByEmail(db *gorm.DB, email string) (*entity.Account, error) {
	return find(db.Where("email = ?", email))
}

func (*accountDao) FindByID(db *gorm.DB, id uint64) (*entity.Account, error) {
	return find(db.Where("id = ?", id))
}

func (*accountDao) FindByItsmUserID(db *gorm.DB, userID uint64) (*entity.Account, error) {
	return find(db.Where("itsm_user_id = ?", userID))
}

func find(db *gorm.DB) (*entity.Account, error) {
	var a entity.Account
	// not Take: gorm logs its "record not found" with the email in it
	res := db.Limit(1).Find(&a)
	if res.Error != nil {
		return nil, errors.WithStack(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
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
