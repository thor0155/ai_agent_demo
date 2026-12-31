// Package conversations keeps each account's conversations.
package conversations

import (
	"context"
	"time"

	"aiagentdemo/agent/internal/dao/conversationd"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/model/entity"
	"aiagentdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/db/postgres"
)

type Service struct {
	db            postgres.DB
	conversations conversationd.ConversationDao
}

func NewService(db postgres.DB, conversations conversationd.ConversationDao) *Service {
	return &Service{db: db, conversations: conversations}
}

// Create starts a conversation and reports true. The same request again (the
// same key) returns the first conversation and false.
func (s *Service) Create(ctx context.Context, accountID uint64, key, title string) (*model.Conversation, bool, error) {
	db := s.db.Session().WithContext(ctx)
	now := time.Now().UTC().Truncate(time.Microsecond) // what the column keeps
	c := &entity.Conversation{AccountID: accountID, Title: title, IdempotencyKey: key, CreatedAt: now, UpdatedAt: now}
	created, err := s.conversations.Create(db, c)
	if err != nil {
		return nil, false, err
	}
	if !created {
		if c, err = s.conversations.FindByKey(db, accountID, key); err != nil {
			return nil, false, err
		}
		if c == nil {
			return nil, false, errors.New("the conversation with this key is gone")
		}
		if c.Title != title {
			return nil, false, apierr.IdempotencyKeyReusedError
		}
	}
	v := model.NewConversation(c)
	return &v, created, nil
}

// List returns a page of the account's conversations, the last used first,
// and how many there are.
func (s *Service) List(ctx context.Context, accountID uint64, offset, limit int) ([]model.Conversation, int64, error) {
	rows, total, err := s.conversations.List(s.db.Session().WithContext(ctx), accountID, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Conversation, 0, len(rows)) // empty, never null
	for _, c := range rows {
		out = append(out, model.NewConversation(c))
	}
	return out, total, nil
}
