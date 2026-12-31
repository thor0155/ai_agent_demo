// Package llm is what the agent needs from a language model. The agent
// depends on Model alone: the real one calls an API, package fake follows a
// script.
package llm

import (
	"context"
	"encoding/json"

	"github.com/cockroachdb/errors"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one entry of a conversation. Content is a JSON array of content
// blocks in the format of Anthropic's Messages API. The model's own messages
// are kept and sent back exactly as they came: they can hold blocks that
// only the model reads, and that it refuses once changed.
type Message struct {
	Role    Role
	Content json.RawMessage
}

type block struct {
	Type      string  `json:"type"`
	Text      *string `json:"text,omitempty"`
	ToolUseID string  `json:"tool_use_id,omitempty"`
	Content   *string `json:"content,omitempty"`
	IsError   bool    `json:"is_error,omitempty"`
}

func message(role Role, blocks []block) (Message, error) {
	b, err := json.Marshal(blocks)
	return Message{Role: role, Content: b}, errors.WithStack(err)
}

// UserText is what a person wrote.
func UserText(text string) (Message, error) {
	return message(RoleUser, []block{{Type: "text", Text: &text}})
}

// ToolResults answers every tool call of the model's last message.
func ToolResults(results []ToolResult) (Message, error) {
	blocks := make([]block, 0, len(results))
	for _, r := range results {
		blocks = append(blocks, block{Type: "tool_result", ToolUseID: r.CallID, Content: &r.Content, IsError: r.IsError})
	}
	return message(RoleUser, blocks)
}

// Text returns the text blocks of a message, joined.
func Text(m Message) (string, error) {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(m.Content, &blocks); err != nil {
		return "", errors.WithStack(err)
	}
	var s string
	for _, b := range blocks {
		if b.Type == "text" {
			s += b.Text
		}
	}
	return s, nil
}

// ToolSpec describes a tool to the model. InputSchema is a JSON Schema.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// ToolCall is the model asking for a tool. Everything in it is the model's
// words: a request to check, not a fact.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

type StopReason string

const (
	StopEndTurn   StopReason = "end_turn"   // the answer is complete
	StopToolUse   StopReason = "tool_use"   // the model waits for its tool calls
	StopMaxTokens StopReason = "max_tokens" // cut off
	StopRefusal   StopReason = "refusal"    // the model declined
)

type Usage struct {
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
}

func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.CacheReadTokens += o.CacheReadTokens
	u.CacheWriteTokens += o.CacheWriteTokens
}

type Request struct {
	System   string
	Tools    []ToolSpec
	Messages []Message
}

type Response struct {
	Message   Message
	ToolCalls []ToolCall
	Stop      StopReason
	Usage     Usage
}

type Model interface {
	// Name is the model's ID, kept with each run.
	Name() string
	// Call sends the conversation and returns the model's next message.
	// onText gets the answer's text as it comes, on the calling goroutine.
	Call(ctx context.Context, req Request, onText func(text string)) (*Response, error)
}
