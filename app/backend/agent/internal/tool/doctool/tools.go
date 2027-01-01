// Package doctool holds the tool that searches the IT documents, and tells
// which of the passages it found an answer names as its sources.
package doctool

import (
	"context"
	"encoding/json"
	"fmt"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/tool"
)

const name = "search_docs"

// Docs is service/docs as the tool uses it.
type Docs interface {
	Search(ctx context.Context, caller tool.Caller, question string) ([]model.Passage, error)
}

// passage is what the model gets. Source is the mark that it copies into the
// answer.
type passage struct {
	Source string `json:"source"`
	model.Passage
}

type result struct {
	Passages []passage `json:"passages"`
}

func mark(id uint64) string { return fmt.Sprintf("[D%d]", id) }

func New(s Docs) []tool.Tool {
	return []tool.Tool{tool.New(llm.ToolSpec{
		Name: name,
		Description: "搜尋公司的 IT 說明文件，例如 VPN、密碼、雙重驗證、印表機、信箱、軟體、無線網路、電腦設備與各種規定。" +
			"回傳最相關的幾段原文。員工描述遇到的狀況時也要用，例如遺失設備、連不上或收到可疑信件。回答用到哪一段，就把那一段的 source（包含方括號）寫在句尾。passages 是空的就代表文件裡沒有。",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"question":{"type":"string","description":"要查的問題，用完整的一句話寫，包含對話前面提到的主題，最多 500 字"}},` +
			`"required":["question"],"additionalProperties":false}`),
	}, func(ctx context.Context, caller tool.Caller, in struct {
		Question string `json:"question"`
	}) (any, error) {
		found, err := s.Search(ctx, caller, in.Question)
		if err != nil {
			return nil, err
		}
		out := result{Passages: make([]passage, 0, len(found))} // empty, never null
		for _, p := range found {
			out.Passages = append(out.Passages, passage{Source: mark(p.ID), Passage: p})
		}
		return out, nil
	})}
}
