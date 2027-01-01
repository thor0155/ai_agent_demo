// Package tickets shows users their own tickets.
package tickets

import (
	"context"

	"aiagentdemo/itsm/internal/dao/ticketd"
	"aiagentdemo/itsm/internal/model"
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/utils/slicetool"
)

type Service struct {
	db      postgres.DB
	tickets ticketd.TicketDao
}

func NewService(db postgres.DB, tickets ticketd.TicketDao) *Service {
	return &Service{db: db, tickets: tickets}
}

// Get returns the user's ticket. Another user's ticket is NotFound, the same
// as one that does not exist.
func (s *Service) Get(ctx context.Context, user *entity.User, no string) (model.Ticket, error) {
	t, err := s.tickets.FindByNo(s.db.Session().WithContext(ctx), user.ID, no)
	if err != nil {
		return model.Ticket{}, err
	}
	if t == nil {
		return model.Ticket{}, errorx.Errorf(errorx.ErrorCodeNotFound, "ticket not found")
	}
	return model.NewTicket(t), nil
}

func (s *Service) List(ctx context.Context, user *entity.User, status string, offset, limit int) ([]model.TicketSummary, int64, error) {
	list, total, err := s.tickets.List(s.db.Session().WithContext(ctx), user.ID, status, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	return slicetool.Map(list, model.NewTicketSummary), total, nil
}
