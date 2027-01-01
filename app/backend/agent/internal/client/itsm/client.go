// Package itsm calls the ITSM API. Every call is made for one user, given to
// For: there is no way to call it without saying who asks.
package itsm

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"aiagentdemo/pkg/itsmapi"

	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/tracing"
)

// The most entries the lists return.
const (
	MaxTickets        = 50
	MaxAccessRequests = 30
)

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New calls the ITSM service at baseURL with the internal token; timeout
// bounds each call. A nil tr traces nothing.
func New(baseURL, token string, timeout time.Duration, tr tracing.HTTPClientBinder) *Client {
	h := &http.Client{Timeout: timeout}
	if tr != nil {
		h.Transport = tr.HTTPTransport(nil)
	}
	return &Client{baseURL: baseURL + itsmapi.PathPrefix, token: token, http: h}
}

// For makes calls as the user: ITSM shows and changes that user's data only.
func (c *Client) For(userID uint64) *User { return &User{client: c, id: userID} }

// User is the ITSM API as one user sees it.
type User struct {
	client *Client
	id     uint64
}

func (u *User) do(ctx context.Context, method, path string, body, out any, opts ...httpx.ClientOption) error {
	return httpx.NewClient(u.client.baseURL, 0, append(opts, httpx.WithHTTPClient(u.client.http), httpx.WithInternalToken(u.client.token),
		httpx.WithHeader(itsmapi.HeaderActingUser, strconv.FormatUint(u.id, 10)))...).Do(ctx, method, path, body, out)
}

type Person struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// The roles whose users may read what is for managers.
const (
	RoleManager = "manager"
	RoleITAdmin = "it_admin"
)

type Me struct {
	Person
	Department string   `json:"department"`
	Role       string   `json:"role"`
	Manager    *Manager `json:"manager"`
}

type Manager struct {
	ID uint64 `json:"id,omitzero"`
	Person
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

type AccessItem struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	RiskLevel   string `json:"risk_level"`
}

// AccessGranted is the status of access the user has.
const AccessGranted = "granted"

type AccessRequest struct {
	ItemCode  string    `json:"item_code"`
	ItemName  string    `json:"item_name"`
	RiskLevel string    `json:"risk_level"`
	Reason    string    `json:"reason"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func get[T any](ctx context.Context, u *User, path string) (T, error) {
	var out T
	err := u.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (u *User) Me(ctx context.Context) (Me, error) { return get[Me](ctx, u, "/me") }

// Tickets are the user's newest MaxTickets; an empty status is every status.
func (u *User) Tickets(ctx context.Context, status string) ([]TicketSummary, error) {
	q := url.Values{"size": {strconv.Itoa(MaxTickets)}}
	if status != "" {
		q.Set("status", status)
	}
	return get[[]TicketSummary](ctx, u, "/tickets?"+q.Encode())
}

func (u *User) Ticket(ctx context.Context, no string) (Ticket, error) {
	return get[Ticket](ctx, u, "/tickets/"+url.PathEscape(no))
}

func (u *User) AccessItems(ctx context.Context) ([]AccessItem, error) {
	return get[[]AccessItem](ctx, u, "/access-items")
}

// AccessRequests are the user's newest MaxAccessRequests.
func (u *User) AccessRequests(ctx context.Context) ([]AccessRequest, error) {
	return get[[]AccessRequest](ctx, u, "/access-requests?size="+strconv.Itoa(MaxAccessRequests))
}

// NewAccess is a request for access. ApprovedBy is the ITSM user ID of the
// manager who approved it, which a high-risk item needs.
type NewAccess struct {
	ItemCode   string  `json:"item_code"`
	Reason     string  `json:"reason"`
	ApprovedBy *uint64 `json:"approved_by"`
}

// RequestAccess gives the user the access. The same request with the same key
// again changes nothing.
func (u *User) RequestAccess(ctx context.Context, key string, req NewAccess) error {
	return u.do(ctx, http.MethodPost, "/access-requests", req, nil, httpx.WithHeader(itsmapi.HeaderIdempotencyKey, key))
}
