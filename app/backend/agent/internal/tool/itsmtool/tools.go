// Package itsmtool holds the tools that look things up in ITSM. All of them
// only read. None has a parameter for a user: ITSM is asked as the caller.
package itsmtool

import (
	"context"
	"encoding/json"
	"math"
	"regexp"

	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/tool"

	"github.com/thor0155/go-framework/httpx"
)

const noInput = `{"type":"object","properties":{},"required":[],"additionalProperties":false}`

// What ends up in the URL is checked first.
var ticketNo = regexp.MustCompile(`^IT-[0-9]{1,10}$`)

type none struct{}

// list says when there may be more than what it holds.
type list[T any] struct {
	Items     []T  `json:"items"`
	Truncated bool `json:"truncated"`
}

func newList[T any](items []T, limit int, err error) (any, error) {
	if err != nil {
		return nil, refusal(err)
	}
	fit, cut, err := tool.Newest(items)
	return list[T]{Items: fit, Truncated: cut || len(items) >= limit}, err
}

func New(c *itsm.Client) []tool.Tool {
	return []tool.Tool{
		tool.New(spec("get_my_profile", "取得目前登入者的姓名、email、部門、角色與直屬主管。", noInput),
			func(ctx context.Context, caller tool.Caller, _ none) (any, error) {
				me, err := c.For(caller.ItsmUserID).Me(ctx)
				if me.Manager != nil {
					me.Manager.ID = 0 // the model has no use for user IDs
				}
				return me, refusal(err)
			}),
		tool.New(spec("list_my_tickets", "列出目前登入者自己的工單摘要，由新到舊，不含內文。truncated 為 true 時表示可能還有更舊的工單沒有列出。",
			`{"type":"object","properties":{"status":{"type":"string","enum":["open","in_progress","resolved","closed"],"description":"只列出這個狀態；省略時列出全部"}},"required":[],"additionalProperties":false}`),
			func(ctx context.Context, caller tool.Caller, in struct {
				Status string `json:"status"`
			}) (any, error) {
				switch in.Status {
				case "", "open", "in_progress", "resolved", "closed":
				default:
					return nil, tool.InvalidInput("status must be open, in_progress, resolved or closed")
				}
				tickets, err := c.For(caller.ItsmUserID).Tickets(ctx, in.Status)
				return newList(tickets, itsm.MaxTickets, err)
			}),
		tool.New(spec("get_ticket", "取得目前登入者自己的一張工單，包含內文。不是登入者的工單會回覆找不到。",
			`{"type":"object","properties":{"ticket_no":{"type":"string","description":"工單編號，例如 IT-1001"}},"required":["ticket_no"],"additionalProperties":false}`),
			func(ctx context.Context, caller tool.Caller, in struct {
				TicketNo string `json:"ticket_no"`
			}) (any, error) {
				if !ticketNo.MatchString(in.TicketNo) {
					return nil, tool.InvalidInput("ticket_no must look like IT-1001")
				}
				t, err := c.For(caller.ItsmUserID).Ticket(ctx, in.TicketNo)
				return t, refusal(err)
			}),
		tool.New(spec("list_access_items", "列出可以申請的系統權限與風險等級。高風險的權限需要直屬主管核准。", noInput),
			func(ctx context.Context, caller tool.Caller, _ none) (any, error) {
				items, err := c.For(caller.ItsmUserID).AccessItems(ctx)
				return newList(items, math.MaxInt, err) // all of them
			}),
		tool.New(spec("list_my_access", "列出目前登入者在 IT 系統裡的權限，由新到舊。status 是 granted 表示擁有，revoked 表示已撤銷。truncated 為 true 時表示可能還有更舊的紀錄沒有列出。", noInput),
			func(ctx context.Context, caller tool.Caller, _ none) (any, error) {
				requests, err := c.For(caller.ItsmUserID).AccessRequests(ctx)
				return newList(requests, itsm.MaxAccessRequests, err)
			}),
	}
}

func spec(name, description, schema string) llm.ToolSpec {
	return llm.ToolSpec{Name: name, Description: description, InputSchema: json.RawMessage(schema)}
}

// refusal passes on what ITSM refused because of the request. A 401 or 403 on
// a read is our own fault (token, user ID), and an answer without an error code
// is not from ITSM (wrong URL, a proxy), so these stay errors.
func refusal(err error) error {
	r, ok := httpx.AsRefused(err)
	if !ok || r.Code == "" || (r.Status != 400 && r.Status != 404) {
		return err
	}
	return &tool.Refusal{Code: r.Code, Message: r.Message}
}
