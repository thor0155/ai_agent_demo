// Package fake is a model that follows a script, for tests: always the same
// answer, no network, no cost. A script can also play a model that was talked
// into breaking the rules.
package fake

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"aiagentdemo/agent/internal/llm"

	"github.com/cockroachdb/errors"
)

// Step answers one call.
type Step func(ctx context.Context, req llm.Request, onText func(string)) (*llm.Response, error)

// Model answers its n-th call with its n-th step.
type Model struct {
	mu       sync.Mutex
	steps    []Step
	requests []llm.Request
}

var _ llm.Model = (*Model)(nil)

func New(steps ...Step) *Model { return &Model{steps: steps} }

func (*Model) Name() string { return "fake" }

func (m *Model) Call(ctx context.Context, req llm.Request, onText func(string)) (*llm.Response, error) {
	m.mu.Lock()
	n := len(m.requests)
	req.Messages = slices.Clone(req.Messages)
	m.requests = append(m.requests, req)
	m.mu.Unlock()
	if n >= len(m.steps) {
		return nil, errors.Newf("the script has %d steps; this is call %d", len(m.steps), n+1)
	}
	return m.steps[n](ctx, req, onText)
}

// Requests are the calls so far.
func (m *Model) Requests() []llm.Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.requests)
}

// usage is what every step reports.
var usage = llm.Usage{InputTokens: 100, OutputTokens: 10, CacheReadTokens: 5, CacheWriteTokens: 1}

// Say answers with text and ends the turn.
func Say(text string) Step { return Stop(llm.StopEndTurn, text) }

// Stop answers with text and stops for the reason.
func Stop(reason llm.StopReason, text string) Step {
	return func(_ context.Context, _ llm.Request, onText func(string)) (*llm.Response, error) {
		onText(text)
		content, err := json.Marshal([]map[string]any{{"type": "text", "text": text}})
		return &llm.Response{Message: llm.Message{Role: llm.RoleAssistant, Content: content}, Stop: reason, Usage: usage}, err
	}
}

// Fail fails the call.
func Fail(err error) Step {
	return func(context.Context, llm.Request, func(string)) (*llm.Response, error) { return nil, err }
}

// Hang waits until the call is canceled.
func Hang() Step {
	return func(ctx context.Context, _ llm.Request, _ func(string)) (*llm.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
}

// Call is a tool call with the input as JSON.
func Call(id, name, input string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: name, Input: json.RawMessage(input)}
}

// Use asks for tools.
func Use(calls ...llm.ToolCall) Step {
	return func(context.Context, llm.Request, func(string)) (*llm.Response, error) {
		blocks := make([]map[string]any, 0, len(calls))
		for _, c := range calls {
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": string(c.Input)})
		}
		content, err := json.Marshal(blocks)
		return &llm.Response{Message: llm.Message{Role: llm.RoleAssistant, Content: content}, ToolCalls: calls,
			Stop: llm.StopToolUse, Usage: usage}, err
	}
}
