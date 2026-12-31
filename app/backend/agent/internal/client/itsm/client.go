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

// The most entries the lists return. Even with the longest titles and reasons
// they fit into one tool result (agent.DefaultLimits).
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
func (c *Client) For(userID uint64) *User {
	return &User{http: httpx.NewClient(c.baseURL, 0, httpx.WithHTTPClient(c.http), httpx.WithInternalToken(c.token),
		httpx.WithHeader(itsmapi.HeaderActingUser, strconv.FormatUint(userID, 10)))}
}

// User is the ITSM API as one user sees it.
type User struct{ http *httpx.Client }

type Person struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Me struct {
	Person
	Department string  `json:"department"`
	Role       string  `json:"role"`
	Manager    *Person `json:"manager"`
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
	err := u.http.Do(ctx, http.MethodGet, path, nil, &out)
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
