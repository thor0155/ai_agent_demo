package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aiagentdemo/agent/internal/llm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// reply is what a provider's API answers, in no provider's format.
type reply struct {
	text  []string // in parts
	calls []llm.ToolCall
	stop  llm.StopReason
	cut   bool // the connection ends before the end of the answer
}

// wire is how a provider's API says it.
type wire struct {
	provider, url, key string // and the variables for its address and key; OpenAI's SDK sends none over plain HTTP
	write              func(w http.ResponseWriter, r reply)
	failure            string
}

var wires = []wire{
	{"claude", "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", writeClaude, `{"type":"error","error":{"type":"invalid_request_error","message":"no such model"}}`},
	{"openai", "OPENAI_BASE_URL", "", writeOpenAI, `{"error":{"type":"invalid_request_error","message":"no such model"}}`},
	{"ollama", "OLLAMA_BASE_URL", "", writeOpenAI, `{"error":{"type":"invalid_request_error","message":"no such model"}}`},
}

type object = map[string]any

func event(w http.ResponseWriter, kind string, data object) {
	if kind != "" {
		data["type"] = kind
		_, _ = fmt.Fprintf(w, "event: %s\n", kind)
	}
	b, _ := json.Marshal(data) // maps, strings and numbers
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
}

// Both report 100 tokens in, 60 of them from the cache, and 20 out.
func writeClaude(w http.ResponseWriter, r reply) {
	event(w, "message_start", object{"message": object{"id": "m", "type": "message", "role": "assistant", "model": "m", "content": []any{},
		"usage": object{"input_tokens": 40, "cache_read_input_tokens": 60, "cache_creation_input_tokens": 0, "output_tokens": 1}}})
	i := 0
	block := func(start object, deltas ...object) {
		event(w, "content_block_start", object{"index": i, "content_block": start})
		for _, d := range deltas {
			event(w, "content_block_delta", object{"index": i, "delta": d})
		}
		event(w, "content_block_stop", object{"index": i})
		i++
	}
	block(object{"type": "thinking", "thinking": "", "signature": ""}, object{"type": "signature_delta", "signature": "c2ln"})
	if len(r.text) > 0 {
		var parts []object
		for _, t := range r.text {
			parts = append(parts, object{"type": "text_delta", "text": t})
		}
		block(object{"type": "text", "text": ""}, parts...)
	}
	for _, c := range r.calls {
		half := len(c.Input) / 2
		block(object{"type": "tool_use", "id": c.ID, "name": c.Name, "input": object{}},
			object{"type": "input_json_delta", "partial_json": string(c.Input[:half])}, object{"type": "input_json_delta", "partial_json": string(c.Input[half:])})
	}
	if r.cut {
		return
	}
	event(w, "message_delta", object{"delta": object{"stop_reason": r.stop}, "usage": object{"output_tokens": 20}})
	event(w, "message_stop", object{})
}

func writeOpenAI(w http.ResponseWriter, r reply) {
	choice := func(delta object, finish any) {
		event(w, "", object{"id": "m", "object": "chat.completion.chunk", "model": "m", "usage": nil,
			"choices": []any{object{"index": 0, "delta": delta, "finish_reason": finish}}})
	}
	choice(object{"role": "assistant", "content": ""}, nil)
	for _, t := range r.text {
		choice(object{"content": t}, nil)
	}
	for i, c := range r.calls {
		half := len(c.Input) / 2
		choice(object{"tool_calls": []any{object{"index": i, "id": c.ID, "type": "function", "function": object{"name": c.Name, "arguments": string(c.Input[:half])}}}}, nil)
		choice(object{"tool_calls": []any{object{"index": i, "function": object{"arguments": string(c.Input[half:])}}}}, nil)
	}
	if r.cut {
		return
	}
	choice(object{}, map[llm.StopReason]string{llm.StopEndTurn: "stop", llm.StopToolUse: "tool_calls",
		llm.StopMaxTokens: "length", llm.StopRefusal: "content_filter"}[r.stop])
	event(w, "", object{"id": "m", "object": "chat.completion.chunk", "model": "m", "choices": []any{},
		"usage": object{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120, "prompt_tokens_details": object{"cached_tokens": 60}}})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}

// connect is the provider's model, made as the service makes it, with h in
// place of the provider's API.
func (p wire) connect(t *testing.T, h http.HandlerFunc) llm.Model {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	t.Setenv(p.url, srv.URL)
	t.Setenv("OPENAI_API_KEY", "")
	if p.key != "" {
		t.Setenv(p.key, "secret-key")
	}
	m, err := New(llm.Config{Provider: p.provider, Name: "m", Effort: "medium", MaxTokens: 1000}, zap.NewNop())
	require.NoError(t, err)
	return m
}

func (p wire) answers(t *testing.T, r reply) llm.Model {
	return p.connect(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		p.write(w, r)
	})
}

func ignore(string) {}

var twoCalls = reply{text: []string{"查", "詢中"}, stop: llm.StopToolUse, calls: []llm.ToolCall{
	{ID: "t1", Name: "get_ticket", Input: json.RawMessage(`{"ticket_no":"IT-1"}`)},
	{ID: "t2", Name: "list_my_tickets", Input: json.RawMessage(`{}`)},
}}

// Whatever the provider, the agent sees the same.
func TestEveryProvider(t *testing.T) {
	for _, p := range wires {
		t.Run(p.provider, func(t *testing.T) {
			t.Run("text and tool calls", func(t *testing.T) {
				var parts []string
				res, err := p.answers(t, twoCalls).Call(t.Context(), llm.Request{}, func(s string) { parts = append(parts, s) })
				require.NoError(t, err)
				assert.Equal(t, twoCalls.text, parts, "as it comes")
				require.Len(t, res.ToolCalls, 2)
				assert.NotEqual(t, res.ToolCalls[0].ID, res.ToolCalls[1].ID)
				for i, c := range res.ToolCalls {
					want := twoCalls.calls[i]
					want.ID = c.ID // an adapter may give its own
					assert.Equal(t, want, c)
				}
				assert.Equal(t, llm.StopToolUse, res.Stop)
				assert.Equal(t, llm.Usage{InputTokens: 40, CacheReadTokens: 60, OutputTokens: 20}, res.Usage)
				text, err := llm.Text(res.Message)
				require.NoError(t, err)
				assert.Equal(t, "查詢中", text)
			})
			t.Run("why it stopped", func(t *testing.T) {
				for _, stop := range []llm.StopReason{llm.StopEndTurn, llm.StopMaxTokens, llm.StopRefusal} {
					res, err := p.answers(t, reply{text: []string{"x"}, stop: stop}).Call(t.Context(), llm.Request{}, ignore)
					require.NoError(t, err)
					assert.Equal(t, stop, res.Stop)
				}
			})
			t.Run("no answer at all", func(t *testing.T) {
				res, err := p.answers(t, reply{stop: llm.StopEndTurn}).Call(t.Context(), llm.Request{}, ignore)
				require.NoError(t, err)
				text, err := llm.Text(res.Message)
				require.NoError(t, err)
				assert.Empty(t, text)
			})
			t.Run("cut off", func(t *testing.T) {
				_, err := p.answers(t, reply{text: []string{"half"}, cut: true}).Call(t.Context(), llm.Request{}, ignore)
				assert.Error(t, err)
			})
			t.Run("refused by the API", func(t *testing.T) {
				_, err := p.connect(t, func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(p.failure))
				}).Call(t.Context(), llm.Request{}, ignore)
				assert.ErrorContains(t, err, "no such model")
				assert.NotContains(t, fmt.Sprintf("%+v", err), "secret-key", "errors are logged")
			})
			t.Run("canceled", func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				_, err := p.connect(t, func(_ http.ResponseWriter, r *http.Request) {
					_ = json.NewDecoder(r.Body).Decode(&object{}) // the server sees the client leave only then
					cancel()
					<-r.Context().Done()
				}).Call(ctx, llm.Request{}, ignore)
				assert.ErrorIs(t, err, context.Canceled)
			})
		})
	}
}

// A conversation goes on with another provider: it gets the words, the calls
// and the results, and nothing that only the first one reads.
func TestAConversationChangesProvider(t *testing.T) {
	user, err := llm.UserText("我的工單")
	require.NoError(t, err)
	results, err := llm.ToolResults([]llm.ToolResult{{CallID: "t1", Content: "one"}, {CallID: "t2", Content: "two", IsError: true}})
	require.NoError(t, err)
	begin := func(t *testing.T, p wire) []llm.Message {
		res, err := p.answers(t, twoCalls).Call(t.Context(), llm.Request{}, ignore)
		require.NoError(t, err)
		for i, c := range res.ToolCalls { // the IDs that results has
			res.Message.Content = bytes.ReplaceAll(res.Message.Content, []byte(c.ID), []byte(twoCalls.calls[i].ID))
		}
		return []llm.Message{user, res.Message, results}
	}
	sent := func(t *testing.T, p wire, history []llm.Message) string {
		var body struct{ Messages json.RawMessage }
		_, err := p.connect(t, func(w http.ResponseWriter, r *http.Request) {
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			w.Header().Set("Content-Type", "text/event-stream")
			p.write(w, reply{text: []string{"ok"}, stop: llm.StopEndTurn})
		}).Call(t.Context(), llm.Request{System: "sys", Messages: history}, ignore)
		require.NoError(t, err)
		return string(body.Messages)
	}
	claude, openai := wires[0], wires[1]
	t.Run("claude to openai", func(t *testing.T) {
		assert.JSONEq(t, `[{"role":"system","content":"sys"},{"role":"user","content":"我的工單"},
			{"role":"assistant","content":"查詢中","tool_calls":[
				{"id":"t1","type":"function","function":{"name":"get_ticket","arguments":"{\"ticket_no\":\"IT-1\"}"}},
				{"id":"t2","type":"function","function":{"name":"list_my_tickets","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"t1","content":"one"},{"role":"tool","tool_call_id":"t2","content":"two"}]`,
			sent(t, openai, begin(t, claude)))
	})
	t.Run("openai to claude", func(t *testing.T) {
		history := begin(t, openai)
		// as Gemini leaves it
		history[1].Content = json.RawMessage(strings.TrimSuffix(string(history[1].Content), "]") + `,{"type":"private","model":"gemini-x","data":{"t1":{}}}]`)
		assert.JSONEq(t, `[{"role":"user","content":[{"type":"text","text":"我的工單"}]},
			{"role":"assistant","content":[{"type":"text","text":"查詢中"},
				{"type":"tool_use","id":"t1","name":"get_ticket","input":{"ticket_no":"IT-1"}},
				{"type":"tool_use","id":"t2","name":"list_my_tickets","input":{}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"one"},
				{"type":"tool_result","tool_use_id":"t2","content":"two","is_error":true}]}]`,
			sent(t, claude, history))
	})
	t.Run("blank text is not kept", func(t *testing.T) {
		blank := twoCalls
		blank.text = []string{"\n", "\n"}
		res, err := openai.answers(t, blank).Call(t.Context(), llm.Request{}, ignore)
		require.NoError(t, err)
		assert.Len(t, res.ToolCalls, 2)
		assert.NotContains(t, sent(t, claude, []llm.Message{user, res.Message, results}), `\n`, "Claude refuses a blank block")
	})
	t.Run("claude to claude", func(t *testing.T) {
		assert.Contains(t, sent(t, claude, begin(t, claude)), `"signature":"c2ln"`, "its own thinking comes back")
	})
}

func TestUnknownProvider(t *testing.T) {
	_, err := New(llm.Config{Provider: "x", Name: "m", Effort: "medium", MaxTokens: 1}, zap.NewNop())
	assert.ErrorContains(t, err, `"x"`)
}

// OpenAI's key is not for Ollama, and nothing of a conversation with Ollama
// goes to OpenAI.
func TestOllamaIsNotOpenAI(t *testing.T) {
	var authorization []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = append(authorization, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		writeOpenAI(w, reply{text: []string{"ok"}, stop: llm.StopEndTurn})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_BASE_URL", srv.URL)
	t.Setenv("OPENAI_API_KEY", "secret-key")
	t.Setenv("OPENAI_BASE_URL", "https://openai.invalid")
	m, err := New(llm.Config{Provider: "ollama", Name: "m", Effort: llm.EffortDefault, MaxTokens: 1}, zap.NewNop())
	require.NoError(t, err)
	_, err = m.Call(t.Context(), llm.Request{}, ignore)
	require.NoError(t, err)
	assert.Equal(t, []string{""}, authorization)
}
