// Package ticketd reads tickets. Every query takes the requester, so no
// caller can read a ticket without saying whose it is.
package ticketd

import (
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type TicketDao interface {
	// FindByNo returns the requester's ticket, or nil when they have none
	// with that number.
	FindByNo(db *gorm.DB, requesterID uint64, no string) (*entity.Ticket, error)
	// List returns a page of the requester's tickets, newest first, and how
	// many there are; an empty status is every status.
	List(db *gorm.DB, requesterID uint64, status string, offset, limit int) ([]*entity.Ticket, int64, error)
}

type ticketDao struct{}

func NewTicketDao() TicketDao { return &ticketDao{} }

func (*ticketDao) FindByNo(db *gorm.DB, requesterID uint64, no string) (*entity.Ticket, error) {
	var t entity.Ticket
	err := db.Where("requester_id = ? AND ticket_no = ?", requesterID, no).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &t, nil
}

func (*ticketDao) List(db *gorm.DB, requesterID uint64, status string, offset, limit int) ([]*entity.Ticket, int64, error) {
	q := db.Model(&entity.Ticket{}).Where("requester_id = ?", requesterID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var tickets []*entity.Ticket
	err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&tickets).Error
	return tickets, total, errors.WithStack(err)
}
