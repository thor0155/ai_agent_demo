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
	Sources          *string // JSON; nil when the documents were not searched
	LookedUp         bool    // a tool has looked something up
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

const (
	RiskLow  = "low"
	RiskHigh = "high"

	ApprovalPending  = "pending"  // waits for the approver
	ApprovalApproved = "approved" // to be carried out in ITSM
	ApprovalExecuted = "executed" // ITSM has given the access
	ApprovalFailed   = "failed"   // ITSM has refused it
	ApprovalRejected = "rejected" // by the approver
	ApprovalExpired  = "expired"  // nobody decided in time
)

// Approval is a request for access and the decision on it. A low-risk one has
// no approver, no decision and no expiry. IdempotencyKey is sent to ITSM with every attempt, so that the
// access is given once.
type Approval struct {
	ID             uint64 `gorm:"primaryKey"`
	RunID          uint64 // the message that led to it
	AccountID      uint64
	Account        *Account
	ApproverID     *uint64
	Approver       *Account
	ItemCode       string
	ItemName       string
	RiskLevel      string
	Reason         string
	Status         string
	ErrorCode      string
	Comment        string // the approver's
	IdempotencyKey string
	Attempts       int
	NextAttemptAt  time.Time
	CreatedAt      time.Time
	ExpiresAt      *time.Time
	DecidedAt      *time.Time
	FinishedAt     *time.Time
}

func (*Approval) TableName() string { return "approvals" }

const (
	AudienceAll      = "all"
	AudienceManagers = "managers"
)

// Document is an IT document that employees can ask about. Audience is who may
// read it. Slug is the name of its file.
type Document struct {
	ID          uint64 `gorm:"primaryKey"`
	Slug        string
	Title       string
	Audience    string
	ContentHash []byte
	UpdatedAt   time.Time `gorm:"autoUpdateTime:false"`
}

func (*Document) TableName() string { return "documents" }

// DocChunk is a section of a document. The columns with its vector are
// package docd's alone.
type DocChunk struct {
	ID         uint64 `gorm:"primaryKey"`
	DocumentID uint64
	Seq        int
	Heading    string
	Content    string
}

func (*DocChunk) TableName() string { return "doc_chunks" }
