// Package model holds what the API answers with.
package model

import (
	"time"

	"aiagentdemo/agent/internal/model/entity"
)

type Session struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type Conversation struct {
	ID        uint64    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewConversation(c *entity.Conversation) Conversation {
	return Conversation{ID: c.ID, Title: c.Title, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// Run is how a message was answered. A run that is not completed has no
// answer and says why in ErrorCode.
type Run struct {
	ID        uint64 `json:"id"`
	Status    string `json:"status"`
	ErrorCode string `json:"error_code,omitempty"`
	Answer    string `json:"answer,omitempty"`
}

// Message is what the employee wrote, with the run that answered it.
type Message struct {
	Run
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}
