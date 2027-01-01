// Package openai is the agent's model behind the Chat Completions API: OpenAI's
// own, that of the providers that offer the same, such as Gemini
// (OPENAI_BASE_URL says which), and Ollama's (OLLAMA_BASE_URL).
package openai

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"aiagentdemo/agent/internal/llm"

	"github.com/cockroachdb/errors"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/shared"
)

type Model struct {
	client openai.Client
	cfg    llm.Config
}

var _ llm.Model = (*Model)(nil)

// New takes the credentials and the address from the environment, as the SDK
// does: OPENAI_API_KEY and OPENAI_BASE_URL.
func New(cfg llm.Config, opts ...option.RequestOption) (*Model, error) {
	if err := cfg.Validate("none", "minimal", "low", "medium", "high", "xhigh", "max"); err != nil {
		return nil, err
	}
	if os.Getenv("OPENAI_BASE_URL") == "" { // docker compose sets it to nothing
		opts = append([]option.RequestOption{option.WithBaseURL("https://api.openai.com/v1/")}, opts...)
	}
	return &Model{client: openai.NewClient(opts...), cfg: cfg}, nil
}

// NewOllama is a model that Ollama runs, on this machine unless
// OLLAMA_BASE_URL says otherwise. It gets no credentials: what the
// environment has of them is OpenAI's.
func NewOllama(cfg llm.Config, opts ...option.RequestOption) (*Model, error) {
	url := cmp.Or(os.Getenv("OLLAMA_BASE_URL"), "http://localhost:11434/v1/")
	return New(cfg, append([]option.RequestOption{option.WithBaseURL(url), option.WithAPIKey("")}, opts...)...)
}

func (m *Model) Name() string { return m.cfg.Name }

// call is a tool call as its parts come in.
type call struct {
	id, name string
	input    strings.Builder
	extra    json.RawMessage
}

func (m *Model) Call(ctx context.Context, req llm.Request, onText func(string)) (*llm.Response, error) {
	p, err := m.params(req)
	if err != nil {
		return nil, err
	}
	stream := m.client.Chat.Completions.NewStreaming(ctx, p)
	defer func() { _ = stream.Close() }()
	var text strings.Builder
	var calls []*call
	open := map[int64]*call{} // by index
	var usage openai.CompletionUsage
	finish, refused := "", false
	for stream.Next() {
		chunk := stream.Current()
		if chunk.JSON.Usage.Valid() {
			usage = chunk.Usage
		}
		for _, choice := range chunk.Choices { // one: n is not set
			if choice.Delta.Content != "" {
				text.WriteString(choice.Delta.Content)
				onText(choice.Delta.Content)
			}
			refused = refused || choice.Delta.Refusal != ""
			for _, d := range choice.Delta.ToolCalls {
				c := open[d.Index]
				// Some providers give every call the index 0: another ID
				// or, without IDs, another name starts another call.
				if c == nil || (d.ID != "" && d.ID != c.id) || (d.ID == "" && d.Function.Name != "" && c.name != "") {
					c = &call{id: d.ID}
					open[d.Index], calls = c, append(calls, c)
				}
				if d.Function.Name != "" {
					c.name = d.Function.Name
				}
				c.input.WriteString(d.Function.Arguments)
				if raw := d.JSON.ExtraFields[extraContent].Raw(); raw != "" && raw != "null" {
					c.extra = json.RawMessage(raw)
				}
			}
			if choice.FinishReason != "" {
				finish = choice.FinishReason
			}
		}
	}
	if err := stream.Err(); err != nil {
		var refusal *openai.Error
		if errors.As(err, &refusal) { // its own text leaves out the reason
			return nil, errors.Wrapf(err, "%s (%s)", refusal.Message, refusal.Code)
		}
		return nil, errors.WithStack(err)
	}
	if finish == "" { // the connection ended early, without an error
		return nil, errors.New("the model's answer was cut off")
	}
	return m.response(text.String(), calls, stopReason(finish, refused, len(calls) > 0), usage)
}

func stopReason(finish string, refused, calls bool) llm.StopReason {
	switch {
	case refused || finish == "content_filter":
		return llm.StopRefusal
	case finish == "length":
		return llm.StopMaxTokens
	case finish == "tool_calls", finish == "stop" && calls: // some say stop for both
		return llm.StopToolUse
	case finish == "stop":
		return llm.StopEndTurn
	}
	return llm.StopReason(finish) // none that the agent knows: the run fails
}

// What a message is made of, in the shared format.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

// extraContent is the field of a tool call where Gemini keeps the signature
// of its thinking. Gemini refuses the call when it comes back without.
const extraContent = "extra_content"

func (m *Model) response(text string, calls []*call, stop llm.StopReason, u openai.CompletionUsage) (*llm.Response, error) {
	blocks := []any{} // an empty answer is [], not null
	// Claude refuses a blank text block, should the conversation go on there.
	if strings.TrimSpace(text) != "" {
		blocks = append(blocks, block{Type: "text", Text: text})
	}
	var toolCalls []llm.ToolCall
	extras := map[string]json.RawMessage{}
	for _, c := range calls {
		// Never the provider's ID: some leave it out, or use the same in every
		// answer, and the audit holds each ID once in a run.
		t := llm.ToolCall{ID: "call_" + rand.Text(), Name: c.name, Input: input(c.input.String())}
		toolCalls = append(toolCalls, t)
		blocks = append(blocks, block{Type: "tool_use", ID: t.ID, Name: toolName(t.Name), Input: t.Input})
		if c.extra != nil {
			extras[t.ID] = c.extra
		}
	}
	if len(extras) > 0 {
		data, err := json.Marshal(extras)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		blocks = append(blocks, llm.Private{Type: llm.PrivateType, Model: m.cfg.Name, Data: data})
	}
	content, err := json.Marshal(blocks)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	cached, written := u.PromptTokensDetails.CachedTokens, u.PromptTokensDetails.CacheWriteTokens
	return &llm.Response{
		Message:   llm.Message{Role: llm.RoleAssistant, Content: content},
		ToolCalls: toolCalls,
		Stop:      stop,
		// prompt_tokens counts the cached ones too; llm.Usage counts each once
		Usage: llm.Usage{InputTokens: max(u.PromptTokens-cached-written, 0), OutputTokens: u.CompletionTokens,
			CacheReadTokens: cached, CacheWriteTokens: written},
	}, nil
}

var notInNames = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// toolName is a tool's name as every provider takes it back. The model can
// make up any, and the conversation keeps it after the call was refused.
func toolName(name string) string {
	name = notInNames.ReplaceAllString(name, "_")
	if name == "" {
		return "unknown"
	}
	return name[:min(len(name), 64)]
}

// input is a call's arguments as a JSON object. The API does not promise one:
// anything else is put in a field that no tool has, so the tool refuses the
// call and the model can try again.
func input(arguments string) json.RawMessage {
	if strings.TrimSpace(arguments) == "" { // a tool without parameters
		return json.RawMessage(`{}`)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &object); err == nil && object != nil {
		return json.RawMessage(arguments)
	}
	b, _ := json.Marshal(map[string]string{"invalid_arguments": arguments}) // a string
	return b
}

type toolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Function function        `json:"function"`
	Extra    json.RawMessage `json:"extra_content,omitempty"`
}

type function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type message struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

func (m *Model) params(req llm.Request) (openai.ChatCompletionNewParams, error) {
	p := openai.ChatCompletionNewParams{
		Model:               m.cfg.Name,
		MaxCompletionTokens: openai.Int(m.cfg.MaxTokens),
		StreamOptions:       openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)},
	}
	if m.cfg.Effort != llm.EffortDefault {
		p.ReasoningEffort = shared.ReasoningEffort(m.cfg.Effort)
	}
	for _, t := range req.Tools {
		p.Tools = append(p.Tools, param.Override[openai.ChatCompletionToolUnionParam](map[string]any{
			"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.InputSchema},
		}))
	}
	messages := []message{{Role: "system", Content: &req.System}}
	for _, msg := range req.Messages {
		converted, err := m.messages(msg)
		if err != nil {
			return p, err
		}
		messages = append(messages, converted...)
	}
	for _, msg := range messages {
		p.Messages = append(p.Messages, param.Override[openai.ChatCompletionMessageParamUnion](msg))
	}
	return p, nil
}

// messages converts one message: each tool result is a message of its own
// here. Blocks that only another provider reads are left out.
func (m *Model) messages(msg llm.Message) ([]message, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(msg.Content, &raw); err != nil {
		return nil, errors.WithStack(err)
	}
	var out []message
	var text strings.Builder
	var calls []toolCall
	extras := map[string]json.RawMessage{}
	for _, r := range raw {
		var kind struct{ Type string }
		if err := json.Unmarshal(r, &kind); err != nil {
			return nil, errors.WithStack(err)
		}
		switch kind.Type {
		case "text", "tool_use", "tool_result":
			var b block
			if err := json.Unmarshal(r, &b); err != nil {
				return nil, errors.WithStack(err)
			}
			switch b.Type {
			case "text":
				text.WriteString(b.Text)
			case "tool_use":
				calls = append(calls, toolCall{ID: b.ID, Type: "function", Function: function{Name: b.Name, Arguments: string(b.Input)}})
			case "tool_result":
				out = append(out, message{Role: "tool", Content: &b.Content, ToolCallID: b.ToolUseID})
			}
		case llm.PrivateType:
			var b llm.Private
			if err := json.Unmarshal(r, &b); err != nil {
				return nil, errors.WithStack(err)
			}
			if b.Model != m.cfg.Name {
				continue
			}
			if err := json.Unmarshal(b.Data, &extras); err != nil {
				return nil, errors.WithStack(err)
			}
		}
	}
	for i := range calls {
		calls[i].Extra = extras[calls[i].ID]
	}
	if text.Len() > 0 || len(calls) > 0 {
		t := message{Role: string(msg.Role), ToolCalls: calls}
		if text.Len() > 0 {
			s := text.String()
			t.Content = &s
		}
		out = append(out, t)
	}
	return out, nil
}
