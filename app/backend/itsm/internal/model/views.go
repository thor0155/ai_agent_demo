// Package model holds what the API answers with.
package model

import (
	"time"

	"aiagentdemo/itsm/internal/model/entity"
)

type Person struct {
	ID    uint64 `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Me struct {
	Person
	Department string  `json:"department"`
	Role       string  `json:"role"`
	Manager    *Person `json:"manager"`
}

func person(u *entity.User) Person { return Person{ID: u.ID, Email: u.Email, Name: u.Name} }

func NewMe(u *entity.User) Me {
	me := Me{Person: person(u), Department: u.Department, Role: u.Role}
	if u.Manager != nil {
		m := person(u.Manager)
		me.Manager = &m
	}
	return me
}

type TicketSummary struct {
	TicketNo  string    `json:"ticket_no"`
	Title     string    `json:"title"`
	Category  string    `json:"category"`
	Priority  string    `json:"priority"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Ticket struct {
	TicketSummary
	Description string `json:"description"`
}

func NewTicketSummary(t *entity.Ticket) TicketSummary {
	return TicketSummary{TicketNo: t.TicketNo, Title: t.Title, Category: t.Category, Priority: t.Priority,
		Status: t.Status, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func NewTicket(t *entity.Ticket) Ticket {
	return Ticket{TicketSummary: NewTicketSummary(t), Description: t.Description}
}

type AccessItem struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RiskLevel   string `json:"risk_level"`
}

func NewAccessItem(i *entity.AccessItem) AccessItem {
	return AccessItem{Code: i.Code, Name: i.Name, Description: i.Description, RiskLevel: i.RiskLevel}
}

type AccessRequest struct {
	ID         uint64    `json:"id"`
	ItemCode   string    `json:"item_code"`
	ItemName   string    `json:"item_name"`
	RiskLevel  string    `json:"risk_level"`
	Reason     string    `json:"reason"`
	Status     string    `json:"status"`
	ApprovedBy *uint64   `json:"approved_by"`
	CreatedAt  time.Time `json:"created_at"`
}

// NewAccessRequest needs r.Item loaded.
func NewAccessRequest(r *entity.AccessRequest) AccessRequest {
	return AccessRequest{ID: r.ID, ItemCode: r.Item.Code, ItemName: r.Item.Name, RiskLevel: r.Item.RiskLevel,
		Reason: r.Reason, Status: r.Status, ApprovedBy: r.ApprovedBy, CreatedAt: r.CreatedAt}
}

// List maps rows to views; no rows are an empty list, never null.
func List[E, V any](rows []*E, view func(*E) V) []V {
	out := make([]V, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r))
	}
	return out
}
