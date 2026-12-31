// Package entity holds the rows of agent_db.
package entity

import "time"

// Account is someone who may sign in. ItsmUserID is who they are in ITSM:
// every ITSM call is made for that user, whatever the model asks for.
type Account struct {
	ID           uint64 `gorm:"primaryKey"`
	Email        string
	PasswordHash string
	ItsmUserID   uint64
	TokenVersion uint32
	CreatedAt    time.Time
}

func (*Account) TableName() string { return "accounts" }

// Conversation belongs to one account, and so does its IdempotencyKey.
type Conversation struct {
	ID             uint64 `gorm:"primaryKey"`
	AccountID      uint64
	Title          string
	IdempotencyKey string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (*Conversation) TableName() string { return "conversations" }
