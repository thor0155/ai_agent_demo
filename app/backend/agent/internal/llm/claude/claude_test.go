package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/fakeapi"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

var cfg = llm.Config{Provider: "claude", Name: "claude-opus-5-6", Effort: "medium", MaxTokens: 1000}

func model(t *testing.T, h http.HandlerFunc) *Model { return modelOf(t, cfg, h) }

func modelOf(t *testing.T, cfg llm.Config, h http.HandlerFunc) *Model {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	m, err := New(cfg, zap.NewNop(), option.WithBaseURL(srv.URL), option.WithAPIKey("k"), option.WithMaxRetries(0))
	require.NoError(t, err)
	return m
}

// stream answers with events; each starts with its type.
func stream(events ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			kind, data, _ := strings.Cut(e, " ")
			_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q,%s}\n\n", kind, kind, data)
		}
	}
}

const (
	start = `message_start "message":{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-6","content":[],` +
		`"stop_reason":null,"usage":{"input_tokens":7,"output_tokens":1,"cache_read_input_tokens":5,"cache_creation_input_tokens":3}}`
	end = `message_stop "x":1`
)

func open(i int, block string) string {
	return fmt.Sprintf(`content_block_start "index":%d,"content_block":%s`, i, block)
}
func delta(i int, d string) string {
	return fmt.Sprintf(`content_block_delta "index":%d,"delta":%s`, i, d)
}
func shut(i int) string { return fmt.Sprintf(`content_block_stop "index":%d`, i) }
func stop(reason string) string {
	return fmt.Sprintf(`message_delta "delta":{"stop_reason":%q,"stop_sequence":null},"usage":{"output_tokens":42}`, reason)
}

var ctx = context.Background()

func ignore(string) {}

func TestCall(t *testing.T) {
	var body map[string]any
	var header http.Header
	answer := stream(start,
		open(0, `{"type":"thinking","thinking":"","signature":""}`), delta(0, `{"type":"signature_delta","signature":"s1g=="}`), shut(0),
		open(1, `{"type":"text","text":""}`), delta(1, `{"type":"text_delta","text":"查"}`), delta(1, `{"type":"text_delta","text":"詢中"}`), shut(1),
		open(2, `{"type":"tool_use","id":"t1","name":"get_ticket","input":{}}`),
		delta(2, `{"type":"input_json_delta","partial_json":"{\"ticket_no\":"}`), delta(2, `{"type":"input_json_delta","partial_json":"\"IT-1\"}"}`), shut(2),
		stop("tool_use"), end)
	m := model(t, func(w http.ResponseWriter, r *http.Request) {
		header = r.Header
		b, _ := io.ReadAll(r.Body)
		assert.NoError(t, json.Unmarshal(b, &body))
		answer(w, r)
	})
	user, err := llm.UserText("hi")
	require.NoError(t, err)
	earlier := `[{"type":"thinking","thinking":"","signature":"abc"},{"type":"text","text":"hello","citations":null}]`
	schema := `{"type":"object","properties":{"ticket_no":{"type":"string"}},"required":["ticket_no"],"additionalProperties":false}`
	var streamed []string
	res, err := m.Call(ctx, llm.Request{System: "sys",
		Tools:    []llm.ToolSpec{{Name: "get_ticket", Description: "d", InputSchema: json.RawMessage(schema)}},
		Messages: []llm.Message{user, {Role: llm.RoleAssistant, Content: json.RawMessage(earlier)}, user},
	}, func(s string) { streamed = append(streamed, s) })
	require.NoError(t, err)

	assert.Equal(t, []string{"查", "詢中"}, streamed)
	assert.Equal(t, llm.StopToolUse, res.Stop)
	assert.Equal(t, llm.Usage{InputTokens: 7, OutputTokens: 42, CacheReadTokens: 5, CacheWriteTokens: 3}, res.Usage)
	assert.Equal(t, []llm.ToolCall{{ID: "t1", Name: "get_ticket", Input: json.RawMessage(`{"ticket_no":"IT-1"}`)}}, res.ToolCalls)
	assert.JSONEq(t, `[{"type":"thinking","thinking":"","signature":"s1g=="},{"type":"text","text":"查詢中"},
		{"type":"tool_use","id":"t1","name":"get_ticket","input":{"ticket_no":"IT-1"}}]`, string(res.Message.Content))

	assert.Equal(t, "claude-opus-5-6", body["model"])
	assert.Equal(t, "default", body["fallbacks"])
	assert.Equal(t, map[string]any{"effort": "medium"}, body["output_config"])
	assert.Contains(t, header.Get("anthropic-beta"), "server-side-fallback-2026-07-01")
	assert.Contains(t, header.Get("anthropic-beta"), "thinking-binding-controls-2026-08-01")
	messages, err := json.Marshal(body["messages"].([]any)[1])
	require.NoError(t, err)
	assert.JSONEq(t, `{"role":"assistant","content":`+earlier+`}`, string(messages), "sent back as it came")
	sent, err := json.Marshal(body["tools"].([]any)[0].(map[string]any)["input_schema"])
	require.NoError(t, err)
	assert.JSONEq(t, schema, string(sent))
}

// Haiku has no model to fall back on, and the default effort is not sent.
func TestHaiku(t *testing.T) {
	var body map[string]any
	var header http.Header
	answer := stream(start, open(0, `{"type":"text","text":"hi"}`), shut(0), stop("end_turn"), end)
	m := modelOf(t, llm.Config{Name: "claude-haiku-5-5", Effort: llm.EffortDefault, MaxTokens: 10}, func(w http.ResponseWriter, r *http.Request) {
		header = r.Header
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		answer(w, r)
	})
	_, err := m.Call(ctx, llm.Request{}, ignore)
	require.NoError(t, err)
	assert.NotContains(t, body, "fallbacks")
	assert.NotContains(t, body, "output_config")
	assert.Contains(t, header.Get("anthropic-beta"), "server-side-fallback-2026-07-01", "for the fallback blocks of an earlier model")
	assert.Contains(t, header.Get("anthropic-beta"), "thinking-binding-controls-2026-08-01")
}

// Another model took over in the middle: the thinking and the tool calls of
// the first one are neither kept nor run.
func TestFallback(t *testing.T) {
	m := model(t, stream(start,
		open(0, `{"type":"thinking","thinking":"","signature":"a"}`), shut(0),
		open(1, `{"type":"text","text":"first "}`), shut(1),
		open(2, `{"type":"tool_use","id":"old","name":"x","input":{}}`), shut(2),
		open(3, `{"type":"fallback","from":{"model":"claude-opus-5-6"},"to":{"model":"claude-opus-4-8"}}`), shut(3),
		open(4, `{"type":"text","text":"second"}`), shut(4),
		open(5, `{"type":"tool_use","id":"new","name":"x","input":{}}`), shut(5),
		stop("tool_use"), end))
	res, err := m.Call(ctx, llm.Request{}, ignore)
	require.NoError(t, err)
	require.Len(t, res.ToolCalls, 1)
	assert.Equal(t, "new", res.ToolCalls[0].ID)
	var kept []struct{ Type string }
	require.NoError(t, json.Unmarshal(res.Message.Content, &kept))
	assert.Equal(t, []struct{ Type string }{{"text"}, {"fallback"}, {"text"}, {"tool_use"}}, kept)
}

func TestFailures(t *testing.T) {
	_, err := model(t, stream(start, open(0, `{"type":"text","text":"half"}`))).Call(ctx, llm.Request{}, ignore)
	assert.Error(t, err, "the stream ended early")

	_, err = model(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"no such model"}}`))
	}).Call(ctx, llm.Request{}, ignore)
	assert.ErrorContains(t, err, "no such model")

	canceled, cancel := context.WithCancel(ctx)
	_, err = model(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body) // the server sees the client leave only then
		cancel()
		<-r.Context().Done()
	}).Call(canceled, llm.Request{}, ignore)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestConfig(t *testing.T) {
	for _, bad := range []llm.Config{{}, {Name: "m", Effort: "medium"}, {Name: "m", Effort: "huge", MaxTokens: 1}, {Name: "m", Effort: "none", MaxTokens: 1}} {
		_, err := New(bad, zap.NewNop())
		assert.Error(t, err)
	}
}

// The stand-in of the model API speaks the protocol well enough for the SDK.
func TestFakeAPI(t *testing.T) {
	m := model(t, fakeapi.Handler().ServeHTTP)
	ask := func(msg llm.Message) *llm.Response {
		res, err := m.Call(ctx, llm.Request{Messages: []llm.Message{msg}}, ignore)
		require.NoError(t, err)
		return res
	}
	text := func(s string) llm.Message {
		msg, err := llm.UserText(s)
		require.NoError(t, err)
		return msg
	}
	res := ask(text("看 IT-1009 的工單"))
	assert.Equal(t, llm.StopToolUse, res.Stop)
	require.Len(t, res.ToolCalls, 1)
	assert.Equal(t, "get_ticket", res.ToolCalls[0].Name)
	assert.JSONEq(t, `{"ticket_no":"IT-1009"}`, string(res.ToolCalls[0].Input))
	assert.Equal(t, "list_my_tickets", ask(text("我的工單")).ToolCalls[0].Name)

	results, err := llm.ToolResults([]llm.ToolResult{{CallID: "1", Content: `{"title":"x"}`}})
	require.NoError(t, err)
	res = ask(results)
	assert.Equal(t, llm.StopEndTurn, res.Stop)
	answer, err := llm.Text(res.Message)
	require.NoError(t, err)
	assert.Contains(t, answer, `{"title":"x"}`)
}
