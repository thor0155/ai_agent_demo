// Package claude is the agent's model behind Anthropic's Messages API.
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"aiagentdemo/agent/internal/llm"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/cockroachdb/errors"
	"go.uber.org/zap"
)

type Model struct {
	client anthropic.Client
	cfg    llm.Config
	log    *zap.Logger
}

var _ llm.Model = (*Model)(nil)

// New takes the credentials from the environment, as the SDK does:
// ANTHROPIC_API_KEY, or the sign-in of `ant auth login`. Without any, New
// works and each call fails.
func New(cfg llm.Config, log *zap.Logger, opts ...option.RequestOption) (*Model, error) {
	if err := cfg.Validate("low", "medium", "high", "xhigh", "max"); err != nil {
		return nil, err
	}
	return &Model{client: anthropic.NewClient(opts...), cfg: cfg, log: log.Named("claude")}, nil
}

func (m *Model) Name() string { return m.cfg.Name }

func (m *Model) Call(ctx context.Context, req llm.Request, onText func(string)) (*llm.Response, error) {
	stream := m.client.Beta.Messages.NewStreaming(ctx, m.params(req))
	defer func() { _ = stream.Close() }()
	var msg anthropic.BetaMessage
	complete := false
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return nil, errors.WithStack(err)
		}
		switch event.Type {
		case "content_block_delta":
			if event.Delta.Type == "text_delta" {
				onText(event.Delta.Text)
			}
		case "message_stop":
			complete = true
		}
	}
	if err := stream.Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	if !complete { // the connection ended early, without an error
		return nil, errors.New("the model's answer was cut off")
	}
	if msg.Model != m.cfg.Name {
		m.log.Info("another model answered", zap.String("asked", m.cfg.Name), zap.String("answered", msg.Model))
	}
	return response(&msg)
}

func (m *Model) params(req llm.Request) anthropic.BetaMessageNewParams {
	cache := anthropic.NewBetaCacheControlEphemeralParam()
	p := anthropic.BetaMessageNewParams{
		Model:     m.cfg.Name,
		MaxTokens: m.cfg.MaxTokens,
		// Two caches: the tools and the system prompt, the same for every
		// employee, and the conversation so far.
		System:       []anthropic.BetaTextBlockParam{{Text: req.System, CacheControl: cache}},
		CacheControl: cache,
		// The model's earlier thinking is valid only behind the prompt and the
		// tools it was made with. After a release that changes them, drop it
		// from the open conversations; the default is to refuse the request.
		Thinking: anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{
			BlockBinding: anthropic.BetaThinkingBlockBindingParam{PrefixMismatchBehavior: "drop_block"}}},
		// The second one also without fallbacks: a conversation where another
		// model once took over holds a block that the API only reads with it.
		Betas: []anthropic.AnthropicBeta{anthropic.AnthropicBetaThinkingBindingControls2026_08_01,
			anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	if m.cfg.Effort != llm.EffortDefault {
		p.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(m.cfg.Effort)
	}
	// A message that a safety check wrongly stops is answered by the model
	// Anthropic recommends for it. Haiku has none.
	if !strings.HasPrefix(m.cfg.Name, "claude-haiku-") {
		p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	for _, t := range req.Tools {
		// Without eager_input_streaming: the inputs are a few words, and the
		// API checks that they are complete JSON before it sends them.
		p.Tools = append(p.Tools, anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name: t.Name, Description: anthropic.String(t.Description),
			InputSchema: param.Override[anthropic.BetaToolInputSchemaParam](t.InputSchema),
		}})
	}
	for _, msg := range req.Messages {
		p.Messages = append(p.Messages, param.Override[anthropic.BetaMessageParam](map[string]any{
			"role": msg.Role, "content": shared(msg.Content),
		}))
	}
	return p
}

// shared is content without the blocks private to another provider, which the
// API does not know. Without any it stays as it is, to the byte.
func shared(content json.RawMessage) json.RawMessage {
	if !bytes.Contains(content, []byte(`"`+llm.PrivateType+`"`)) {
		return content
	}
	var blocks []json.RawMessage
	if json.Unmarshal(content, &blocks) != nil {
		return content // the API says what is wrong with it
	}
	kept := slices.DeleteFunc(slices.Clone(blocks), func(b json.RawMessage) bool {
		var block struct{ Type string }
		return json.Unmarshal(b, &block) == nil && block.Type == llm.PrivateType
	})
	out, err := json.Marshal(kept)
	if err != nil || len(kept) == len(blocks) {
		return content
	}
	return out
}

func response(msg *anthropic.BetaMessage) (*llm.Response, error) {
	// Where another model took over in the middle of an answer, the API takes
	// back only the text of the one before it, and its tools must not run.
	last := -1
	for i, b := range msg.Content {
		if b.Type == "fallback" {
			last = i
		}
	}
	blocks := make([]json.RawMessage, 0, len(msg.Content))
	var calls []llm.ToolCall
	for i, b := range msg.Content {
		if i < last && b.Type != "text" && b.Type != "fallback" {
			continue
		}
		blocks = append(blocks, json.RawMessage(b.RawJSON()))
		if b.Type == "tool_use" {
			calls = append(calls, llm.ToolCall{ID: b.ID, Name: b.Name, Input: b.Input})
		}
	}
	content, err := json.Marshal(blocks)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &llm.Response{
		Message:   llm.Message{Role: llm.RoleAssistant, Content: content},
		ToolCalls: calls,
		Stop:      llm.StopReason(msg.StopReason),
		Usage: llm.Usage{InputTokens: msg.Usage.InputTokens, OutputTokens: msg.Usage.OutputTokens,
			CacheReadTokens: msg.Usage.CacheReadInputTokens, CacheWriteTokens: msg.Usage.CacheCreationInputTokens},
	}, nil
}
