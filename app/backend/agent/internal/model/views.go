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
	// Sources are the passages of documents behind the answer. Empty: none was
	// found; missing: documents have no part in it.
	Sources []Source `json:"sources,omitzero"`
	// LookedUp is false when no tool has looked anything up: then the model wrote the
	// answer from the conversation alone, or made it up.
	LookedUp bool `json:"looked_up"`
}

// Source is a passage as it was when the answer was given. Number is how the
// answer refers to it, such as [1]; without one the passage was found, but the
// answer does not say that it uses it.
type Source struct {
	ID       uint64 `json:"id"`
	Number   int    `json:"number,omitempty"`
	Document string `json:"document"`
	Section  string `json:"section"`
	Text     string `json:"text"`
}

// Message is what the employee wrote, with the run that answered it. The key
// is the one it was sent with: a client that lost the answer finds it by that.
type Message struct {
	Run
	IdempotencyKey string    `json:"idempotency_key"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
}

// AccessRequest is a request for access as its requester sees it. Approver is
// the email of who decides; a low-risk request has none.
type AccessRequest struct {
	ID         uint64     `json:"id"`
	ItemCode   string     `json:"item_code"`
	ItemName   string     `json:"item_name"`
	RiskLevel  string     `json:"risk_level"`
	Reason     string     `json:"reason"`
	Status     string     `json:"status"`
	ErrorCode  string     `json:"error_code,omitempty"`
	Approver   string     `json:"approver,omitempty"`
	Comment    string     `json:"comment,omitempty"` // the approver's
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// NewAccessRequest needs a's Approver loaded.
func NewAccessRequest(a *entity.Approval) AccessRequest {
	v := AccessRequest{ID: a.ID, ItemCode: a.ItemCode, ItemName: a.ItemName, RiskLevel: a.RiskLevel, Reason: a.Reason,
		Status: a.Status, ErrorCode: a.ErrorCode, Comment: a.Comment, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, DecidedAt: a.DecidedAt, FinishedAt: a.FinishedAt}
	if a.Approver != nil {
		v.Approver = a.Approver.Email
	}
	return v
}

// Approval is a request as its approver sees it. The reason is what the model
// wrote; Messages are what the employee wrote in the conversation up to the
// request, the oldest first, so that the approver can compare.
// EarlierMessages is how many came before those and are not shown.
type Approval struct {
	AccessRequest
	Requester       string          `json:"requester"`
	Messages        []QuotedMessage `json:"messages"`
	EarlierMessages int             `json:"earlier_messages"`
}

type QuotedMessage struct {
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

// Passage is a section of an IT document, as the model gets it.
type Passage struct {
	ID       uint64 `json:"-"`
	Document string `json:"document"`
	Section  string `json:"section"`
	Text     string `json:"text"`
}
