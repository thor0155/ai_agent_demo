// Package users looks up the users calls are made for.
package users

import (
	"context"

	"aiagentdemo/itsm/internal/dao/userd"
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/errorx"
)

type Service struct {
	db    postgres.DB
	users userd.UserDao
}

func NewService(db postgres.DB, users userd.UserDao) *Service {
	return &Service{db: db, users: users}
}

// Acting returns the user a call is made for, with their manager.
func (s *Service) Acting(ctx context.Context, id uint64) (*entity.User, error) {
	u, err := s.users.FindByID(s.db.Session().WithContext(ctx), id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errorx.Errorf(errorx.ErrorCodeUnauthorized, "unknown acting user")
	}
	return u, nil
}
