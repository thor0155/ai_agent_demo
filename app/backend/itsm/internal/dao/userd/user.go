// Package userd reads users.
package userd

import (
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type UserDao interface {
	// FindByID returns the user with their manager, or nil when there is none.
	FindByID(db *gorm.DB, id uint64) (*entity.User, error)
}

type userDao struct{}

func NewUserDao() UserDao { return &userDao{} }

func (*userDao) FindByID(db *gorm.DB, id uint64) (*entity.User, error) {
	var u entity.User
	err := db.Preload("Manager").Where("id = ?", id).Take(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &u, nil
}
