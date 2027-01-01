// Package provider makes the model that the configuration names.
package provider

import (
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/claude"
	"aiagentdemo/agent/internal/llm/openai"

	"github.com/cockroachdb/errors"
	"go.uber.org/zap"
)

// New picks the adapter. There is no switching between providers while the
// service runs: a conversation goes to the company that the operator chose,
// and to no other when that one fails.
func New(cfg llm.Config, log *zap.Logger) (llm.Model, error) {
	switch cfg.Provider {
	case "claude":
		return claude.New(cfg, log)
	case "openai":
		return openai.New(cfg)
	case "ollama":
		return openai.NewOllama(cfg)
	}
	return nil, errors.Newf("unknown model provider %q: ollama, claude or openai", cfg.Provider)
}
