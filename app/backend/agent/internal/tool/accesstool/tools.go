// Package accesstool holds the tools for requesting access. They can ask, and
// nothing more: there is no tool that approves, and no parameter for a risk
// level, a user or an approver.
package accesstool

import (
	"context"
	"encoding/json"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/tool"

	"github.com/cockroachdb/errors"
)

// The list returns the newest requests, as many as fit: a tool result that is
// too large is none at all (agent.DefaultLimits).
const (
	maxRequests = 30
	maxBytes    = 48 << 10
)

// Requests is service/access as the tools use it.
type Requests interface {
	Request(ctx context.Context, caller tool.Caller, itemCode, reason string) (*model.AccessRequest, error)
	List(ctx context.Context, accountID uint64, offset, limit int) ([]model.AccessRequest, int64, error)
}

type list struct {
	Items     []model.AccessRequest `json:"items"`
	Truncated bool                  `json:"truncated"`
}

const statuses = "status 的意思：pending 是等待主管審核，尚未開通；approved 是已核准、正在開通；executed 是已開通；failed 是無法開通，原因在 error_code；rejected 是主管駁回；expired 是主管沒有在期限內審核，可以重新申請。comment 是主管的意見。"

func New(s Requests) []tool.Tool {
	return []tool.Tool{
		tool.New(llm.ToolSpec{
			Name: "request_access",
			Description: "替目前登入者申請一項系統權限。只在員工明確要求申請時使用。低風險的權限會立刻開通，高風險的會送交直屬主管審核，送出前先告知員工：主管會看到他在這個對話中寫的訊息。" +
				"同一項權限已有未完成的申請時，回傳那一筆，不會重複申請。" + statuses,
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"item_code":{"type":"string","description":"權限的 code，來自 list_access_items"},` +
				`"reason":{"type":"string","description":"員工說明的申請理由，最多 500 字。員工沒有說明時先詢問，不要自己編寫"}},` +
				`"required":["item_code","reason"],"additionalProperties":false}`),
		}, func(ctx context.Context, caller tool.Caller, in struct {
			ItemCode string `json:"item_code"`
			Reason   string `json:"reason"`
		}) (any, error) {
			return s.Request(ctx, caller, in.ItemCode, in.Reason)
		}),
		tool.New(llm.ToolSpec{
			Name:        "list_my_access_requests",
			Description: "列出目前登入者向你提出的權限申請與進度，由新到舊。" + statuses + "truncated 為 true 時表示還有更舊的申請沒有列出。",
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"required":[],"additionalProperties":false}`),
		}, func(ctx context.Context, caller tool.Caller, _ struct{}) (any, error) {
			items, total, err := s.List(ctx, caller.AccountID, 0, maxRequests)
			if err != nil {
				return nil, err
			}
			items, err = newest(items)
			return list{Items: items, Truncated: total > int64(len(items))}, err
		}),
	}
}

// newest returns the first items that together stay within maxBytes.
func newest(items []model.AccessRequest) ([]model.AccessRequest, error) {
	size := 0
	for i := range items {
		b, err := json.Marshal(items[i])
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if size += len(b); size > maxBytes {
			return items[:i], nil
		}
	}
	return items, nil
}
