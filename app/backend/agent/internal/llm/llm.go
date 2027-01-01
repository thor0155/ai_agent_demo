// Package llm is what the agent needs from a language model. The agent
// depends on Model alone. Each provider has an adapter: package claude,
// package openai; package provider picks one, and package fake follows a
// script.
package llm

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/cockroachdb/errors"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one entry of a conversation. Content is a JSON array of content
// blocks. What every adapter writes and reads are the blocks text, tool_use and
// tool_result, in the format of Anthropic's Messages API, so a conversation
// can go on with another provider.
//
// A model's own messages can also hold blocks that only it reads, and that it
// refuses once changed: they are kept and sent back exactly as they came.
// Each adapter leaves out those of the others.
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

// Private is the block for what a provider wants back with a message and the
// shared blocks cannot hold. Only the model that wrote it gets it.
type Private struct {
	Type  string          `json:"type"` // PrivateType
	Model string          `json:"model"`
	Data  json.RawMessage `json:"data"`
}

const PrivateType = "private"

// Config is a model, whichever provider it is from.
type Config struct {
	// Provider is ollama, claude or openai.
	Provider string `mapstructure:"provider"`
	// Name is the model's ID at the provider, such as claude-haiku-5-5.
	Name string `mapstructure:"name"`
	// Effort is how much the model thinks, in the provider's words, such as
	// low, medium or high. EffortDefault leaves it to the model, also for
	// one that does not think.
	Effort string `mapstructure:"effort"`
	// MaxTokens bounds the output of one call, thinking included.
	MaxTokens int64 `mapstructure:"maxTokens"`
	// Context is how many tokens the model can read at once.
	Context int `mapstructure:"context"`
}

const EffortDefault = "default"

// maxName is what the column runs.model holds.
const maxName = 64

// Validate checks the config against the efforts that the provider knows.
func (c Config) Validate(efforts ...string) error {
	if c.Name == "" || c.MaxTokens <= 0 {
		return errors.New("the model needs a name and a positive maxTokens")
	}
	if len(c.Name) > maxName {
		return errors.Newf("the model's name %q is longer than %d characters", c.Name, maxName)
	}
	if c.Effort != EffortDefault && !slices.Contains(efforts, c.Effort) {
		return errors.Newf("unknown model effort %q; %s knows %v and %s", c.Effort, c.Provider, efforts, EffortDefault)
	}
	return nil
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

// ResultsOf returns what the tool has answered in the messages, in order,
// without its refusals and failures.
func ResultsOf(messages []Message, tool string) ([]string, error) {
	var out []string
	calls := map[string]bool{} // by ID: whether it is a call of the tool
	for _, m := range messages {
		var raw []json.RawMessage
		if err := json.Unmarshal(m.Content, &raw); err != nil {
			return nil, errors.WithStack(err)
		}
		for _, r := range raw {
			var kind struct{ Type string }
			if err := json.Unmarshal(r, &kind); err != nil {
				return nil, errors.WithStack(err)
			}
			if kind.Type != "tool_use" && kind.Type != "tool_result" { // a provider's own, in any shape
				continue
			}
			var b struct {
				ID, Name, Content string
				ToolUseID         string `json:"tool_use_id"`
				IsError           bool   `json:"is_error"`
			}
			if err := json.Unmarshal(r, &b); err != nil {
				return nil, errors.WithStack(err)
			}
			if kind.Type == "tool_use" {
				calls[b.ID] = b.Name == tool
			} else if calls[b.ToolUseID] && !b.IsError {
				out = append(out, b.Content)
			}
		}
	}
	return out, nil
}
