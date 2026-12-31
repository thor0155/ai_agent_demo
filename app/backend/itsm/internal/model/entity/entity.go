// Package entity holds the rows of itsm_db.
package entity

import "time"

const (
	RoleEmployee = "employee"
	RoleManager  = "manager"
	RoleITAdmin  = "it_admin"

	RiskLow  = "low"
	RiskHigh = "high"

	AccessGranted = "granted"
)

type User struct {
	ID         uint64 `gorm:"primaryKey"`
	Email      string
	Name       string
	Department string
	Role       string
	ManagerID  *uint64
	Manager    *User
	CreatedAt  time.Time
}

func (*User) TableName() string { return "users" }

type Ticket struct {
	ID          uint64 `gorm:"primaryKey"`
	TicketNo    string
	RequesterID uint64
	Title       string
	Description string
	Category    string
	Priority    string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (*Ticket) TableName() string { return "tickets" }

// AccessItem is something a user can be given access to. Its risk level
// decides whether a manager must approve.
type AccessItem struct {
	ID          uint64 `gorm:"primaryKey"`
	Code        string
	Name        string
	Description string
	RiskLevel   string
}

func (*AccessItem) TableName() string { return "access_items" }

// AccessRequest is access that was requested and given. IdempotencyKey is
// unique per user; RequestHash tells a repeated request from another one
// with the same key.
type AccessRequest struct {
	ID             uint64 `gorm:"primaryKey"`
	UserID         uint64
	ItemID         uint64
	Item           *AccessItem
	Reason         string
	Status         string
	ApprovedBy     *uint64
	IdempotencyKey string
	RequestHash    []byte
	CreatedAt      time.Time
}

func (*AccessRequest) TableName() string { return "access_requests" }
