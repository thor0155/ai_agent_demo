package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aiagentdemo/agent/internal/llm"

	"github.com/openai/openai-go/v4/option"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What every provider must do is tested in package provider; here is what is
// peculiar to this API and to those that copy it.

func ignore(string) {}

func model(t *testing.T, cfg llm.Config, body *map[string]any, chunks ...string) *Model {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*body = nil
		assert.NoError(t, json.NewDecoder(r.Body).Decode(body))
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", c)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	m, err := New(cfg, option.WithBaseURL(srv.URL), option.WithHTTPClient(srv.Client()), option.WithAPIKey("k"), option.WithMaxRetries(0))
	require.NoError(t, err)
	return m
}

var gemini = llm.Config{Name: "gemini-x", Effort: "low", MaxTokens: 1000}

func delta(d string) string { return `{"choices":[{"index":0,"delta":` + d + `}]}` }
func finish(reason string) string {
	return `{"choices":[{"index":0,"delta":{},"finish_reason":"` + reason + `"}]}`
}

// Gemini wants the signature of its thinking back with the call, gives every
// call the index 0, may leave the IDs out, and says stop after a tool call.
func TestGemini(t *testing.T) {
	var body map[string]any
	m := model(t, gemini, &body,
		delta(`{"tool_calls":[{"index":0,"id":"","type":"function","function":{"name":"a","arguments":"{\"x\":1}"},"extra_content":{"google":{"thought_signature":"sig=="}}}]}`),
		delta(`{"tool_calls":[{"index":0,"id":"","type":"function","function":{"name":"b","arguments":""}}]}`),
		finish("stop"))
	res, err := m.Call(t.Context(), llm.Request{}, ignore)
	require.NoError(t, err)
	assert.Equal(t, "low", body["reasoning_effort"])
	assert.Equal(t, llm.StopToolUse, res.Stop)
	require.Len(t, res.ToolCalls, 2)
	a, b := res.ToolCalls[0], res.ToolCalls[1]
	assert.Equal(t, []string{"a", `{"x":1}`, "b", `{}`}, []string{a.Name, string(a.Input), b.Name, string(b.Input)})
	assert.NotEqual(t, a.ID, b.ID)
	assert.Regexp(t, `^[a-zA-Z0-9_-]{1,40}$`, a.ID, "what every provider takes back")

	back := func(cfg llm.Config) []any {
		_, err := model(t, cfg, &body, delta(`{"content":"ok"}`), finish("stop")).Call(context.Background(), llm.Request{Messages: []llm.Message{res.Message}}, ignore)
		require.NoError(t, err)
		return body["messages"].([]any)[1].(map[string]any)["tool_calls"].([]any)
	}
	calls := back(gemini)
	assert.Equal(t, map[string]any{"google": map[string]any{"thought_signature": "sig=="}}, calls[0].(map[string]any)["extra_content"])
	assert.NotContains(t, calls[1], "extra_content")
	for _, c := range back(llm.Config{Name: "gpt-x", Effort: "low", MaxTokens: 1}) {
		assert.NotContains(t, c, "extra_content", "it means nothing to another model")
	}
}

func TestInput(t *testing.T) {
	for arguments, want := range map[string]string{
		"": `{}`, " ": `{}`, `{"a":1}`: `{"a":1}`,
		`{"a":`: `{"invalid_arguments":"{\"a\":"}`, `null`: `{"invalid_arguments":"null"}`, `[1]`: `{"invalid_arguments":"[1]"}`,
	} {
		assert.JSONEq(t, want, string(input(arguments)), arguments)
	}
}

// Some providers number the calls of each answer from 0. The audit holds an
// ID once in a run, of several answers.
func TestIDsAreNotRepeated(t *testing.T) {
	var body map[string]any
	m := model(t, gemini, &body, delta(`{"tool_calls":[{"index":0,"id":"0","type":"function","function":{"name":"a","arguments":"{}"}}]}`), finish("tool_calls"))
	first, err := m.Call(t.Context(), llm.Request{}, ignore)
	require.NoError(t, err)
	second, err := m.Call(t.Context(), llm.Request{}, ignore)
	require.NoError(t, err)
	assert.NotEqual(t, first.ToolCalls[0].ID, second.ToolCalls[0].ID)
}

func TestToolName(t *testing.T) {
	for name, want := range map[string]string{
		"get_ticket": "get_ticket", "functions.get ticket": "functions_get_ticket", "": "unknown", "查": "_",
		strings.Repeat("a", 65): strings.Repeat("a", 64),
	} {
		assert.Equal(t, want, toolName(name))
	}
	var body map[string]any
	m := model(t, gemini, &body, delta(`{"tool_calls":[{"index":0,"id":"0","type":"function","function":{"name":"x.y","arguments":"{}"}}]}`), finish("tool_calls"))
	res, err := m.Call(t.Context(), llm.Request{}, ignore)
	require.NoError(t, err)
	assert.Equal(t, "x.y", res.ToolCalls[0].Name, "the audit has what the model said")
	assert.Contains(t, string(res.Message.Content), `"name":"x_y"`)
}

func TestRequest(t *testing.T) {
	var body map[string]any
	m := model(t, llm.Config{Name: "m", Effort: llm.EffortDefault, MaxTokens: 7}, &body, delta(`{"content":"ok"}`), finish("stop"))
	schema := json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	_, err := m.Call(t.Context(), llm.Request{System: "sys", Tools: []llm.ToolSpec{{Name: "f", Description: "d", InputSchema: schema}}}, ignore)
	require.NoError(t, err)
	assert.NotContains(t, body, "reasoning_effort", "a model that does not think refuses it")
	got, err := json.Marshal(body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"m","max_completion_tokens":7,"stream":true,"stream_options":{"include_usage":true},
		"messages":[{"role":"system","content":"sys"}],
		"tools":[{"type":"function","function":{"name":"f","description":"d","parameters":`+string(schema)+`}}]}`, string(got))
}

// Without a key there is no header for one, as a model on this machine wants
// it. A key never goes out unencrypted: the SDK sees to it.
func TestKey(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusTeapot)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OPENAI_BASE_URL", srv.URL)
	for _, key := range []string{"", "secret-key"} {
		t.Setenv("OPENAI_API_KEY", key)
		m, err := New(gemini, option.WithMaxRetries(0))
		require.NoError(t, err)
		_, err = m.Call(t.Context(), llm.Request{}, ignore)
		require.Error(t, err)
		assert.NotContains(t, fmt.Sprintf("%+v", err), "secret-key", "errors are logged")
	}
	assert.Equal(t, []string{""}, got)
}

func TestStopReason(t *testing.T) {
	assert.Equal(t, llm.StopRefusal, stopReason("stop", true, false), "a refusal is no answer")
	assert.Equal(t, llm.StopMaxTokens, stopReason("length", false, true), "the calls may be cut off")
	assert.Equal(t, llm.StopReason("odd"), stopReason("odd", false, false))
}

func TestConfig(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "") // as docker compose leaves it
	for _, bad := range []llm.Config{{}, {Name: "m", Effort: "", MaxTokens: 1}, {Name: "m", Effort: "huge", MaxTokens: 1}} {
		_, err := New(bad)
		assert.Error(t, err)
	}
	var host string
	m, err := New(gemini, option.WithAPIKey("k"), option.WithMaxRetries(0), option.WithMiddleware(
		func(r *http.Request, _ option.MiddlewareNext) (*http.Response, error) {
			host = r.URL.String()
			return nil, assert.AnError
		}))
	require.NoError(t, err)
	_, err = m.Call(t.Context(), llm.Request{}, ignore)
	assert.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, "https://api.openai.com/v1/chat/completions", host)
}
