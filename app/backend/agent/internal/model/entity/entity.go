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

const (
	RunRunning   = "running"
	RunCompleted = "completed"
	RunFailed    = "failed"
	RunCanceled  = "canceled"
)

// Run answers one user message. Only the messages of completed runs are sent
// to the model again.
type Run struct {
	ID               uint64 `gorm:"primaryKey"`
	ConversationID   uint64
	Status           string
	Model            string
	ErrorCode        string
	ModelCalls       int
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	IdempotencyKey   string
	RequestHash      []byte
	StartedAt        time.Time
	DeadlineAt       time.Time
	FinishedAt       *time.Time
}

func (*Run) TableName() string { return "runs" }

type Message struct {
	ID             uint64 `gorm:"primaryKey"`
	ConversationID uint64
	RunID          uint64
	Seq            int
	Role           string
	Content        string // JSON, byte for byte what the model gets
	CreatedAt      time.Time
}

func (*Message) TableName() string { return "messages" }

type ToolCall struct {
	ID         uint64 `gorm:"primaryKey"`
	RunID      uint64
	AccountID  uint64
	ToolUseID  string
	Tool       string
	Input      string
	Outcome    string
	ErrorCode  string
	DurationMs int64
	CreatedAt  time.Time
}

func (*ToolCall) TableName() string { return "tool_calls" }
