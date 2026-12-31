// Package conversationd reads and writes conversations. Every query takes the
// account, so no caller can read a conversation without saying whose it is.
package conversationd

import (
	"time"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ConversationDao interface {
	// Create inserts c and reports true, or reports false when the account
	// has used the idempotency key already.
	Create(db *gorm.DB, c *entity.Conversation) (bool, error)
	// FindByKey returns the conversation the account created with the
	// idempotency key, or nil when there is none.
	FindByKey(db *gorm.DB, accountID uint64, key string) (*entity.Conversation, error)
	// LockOwned returns the account's conversation and locks it until the
	// transaction ends, or returns nil when they have none with that ID.
	LockOwned(tx *gorm.DB, accountID, id uint64) (*entity.Conversation, error)
	// FindOwned is LockOwned without the lock.
	FindOwned(db *gorm.DB, accountID, id uint64) (*entity.Conversation, error)
	// Touch marks the conversation as used at that time. The caller must have
	// checked whose it is (LockOwned).
	Touch(db *gorm.DB, id uint64, at time.Time) error
	// List returns a page of the account's conversations, the last used
	// first, and how many there are.
	List(db *gorm.DB, accountID uint64, offset, limit int) ([]*entity.Conversation, int64, error)
}

type conversationDao struct{}

func NewConversationDao() ConversationDao { return &conversationDao{} }

func (*conversationDao) Create(db *gorm.DB, c *entity.Conversation) (bool, error) {
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "account_id"}, {Name: "idempotency_key"}},
		DoNothing: true,
	}).Create(c)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*conversationDao) FindByKey(db *gorm.DB, accountID uint64, key string) (*entity.Conversation, error) {
	var c entity.Conversation
	err := db.Where("account_id = ? AND idempotency_key = ?", accountID, key).Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &c, nil
}

func (d *conversationDao) LockOwned(tx *gorm.DB, accountID, id uint64) (*entity.Conversation, error) {
	return d.FindOwned(tx.Clauses(clause.Locking{Strength: "UPDATE"}), accountID, id)
}

func (*conversationDao) FindOwned(db *gorm.DB, accountID, id uint64) (*entity.Conversation, error) {
	var c entity.Conversation
	res := db.Where("id = ? AND account_id = ?", id, accountID).Limit(1).Find(&c)
	if res.Error != nil {
		return nil, errors.WithStack(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &c, nil
}

func (*conversationDao) Touch(db *gorm.DB, id uint64, at time.Time) error {
	return errors.WithStack(db.Model(&entity.Conversation{}).Where("id = ?", id).Update("updated_at", at).Error)
}

func (*conversationDao) List(db *gorm.DB, accountID uint64, offset, limit int) ([]*entity.Conversation, int64, error) {
	q := db.Model(&entity.Conversation{}).Where("account_id = ?", accountID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.Conversation
	err := q.Order("updated_at DESC, id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}
