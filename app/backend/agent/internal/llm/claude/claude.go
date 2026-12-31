// Package claude is the agent's model behind Anthropic's Messages API.
package claude

import (
	"context"
	"encoding/json"

	"aiagentdemo/agent/internal/llm"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/cockroachdb/errors"
	"go.uber.org/zap"
)

type Config struct {
	// Name is the model's ID, such as claude-opus-5-6.
	Name string `mapstructure:"name"`
	// Effort is how much the model thinks: low, medium, high, xhigh or max.
	Effort string `mapstructure:"effort"`
	// MaxTokens bounds the output of one call, thinking included.
	MaxTokens int64 `mapstructure:"maxTokens"`
}

func (c Config) validate() error {
	if c.Name == "" || c.MaxTokens <= 0 {
		return errors.New("the model needs a name and a positive maxTokens")
	}
	switch c.Effort {
	case "low", "medium", "high", "xhigh", "max":
		return nil
	}
	return errors.Newf("unknown model effort %q", c.Effort)
}

type Model struct {
	client anthropic.Client
	cfg    Config
	log    *zap.Logger
}

var _ llm.Model = (*Model)(nil)

// New takes the credentials from the environment, as the SDK does:
// ANTHROPIC_API_KEY, or the sign-in of `ant auth login`. Without any, New
// works and each call fails.
func New(cfg Config, log *zap.Logger, opts ...option.RequestOption) (*Model, error) {
	if err := cfg.validate(); err != nil {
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
		Model:        m.cfg.Name,
		MaxTokens:    m.cfg.MaxTokens,
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(m.cfg.Effort)},
		// Two caches: the tools and the system prompt, the same for every
		// employee, and the conversation so far.
		System:       []anthropic.BetaTextBlockParam{{Text: req.System, CacheControl: cache}},
		CacheControl: cache,
		// A message that a safety check wrongly stops is answered by the model
		// Anthropic recommends for it.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		// The model's earlier thinking is valid only behind the prompt and the
		// tools it was made with. After a release that changes them, drop it
		// from the open conversations; the default is to refuse the request.
		Thinking: anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{
			BlockBinding: anthropic.BetaThinkingBlockBindingParam{PrefixMismatchBehavior: "drop_block"}}},
		Betas: []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01,
			anthropic.AnthropicBetaThinkingBindingControls2026_08_01},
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
			"role": msg.Role, "content": msg.Content,
		}))
	}
	return p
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
