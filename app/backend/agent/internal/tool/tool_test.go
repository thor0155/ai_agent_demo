package tool

import (
	"context"
	"encoding/json"
	"testing"

	"aiagentdemo/agent/internal/llm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func echo(name string) Tool {
	type in struct {
		Text string `json:"text"`
	}
	return New(llm.ToolSpec{Name: name}, func(_ context.Context, c Caller, i in) (any, error) {
		return map[string]any{"text": i.Text, "user": c.ItsmUserID}, nil
	})
}

func TestInputIsStrict(t *testing.T) {
	out, err := echo("echo").Run(context.Background(), Caller{ItsmUserID: 6}, json.RawMessage(`{"text":"hi"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"text":"hi","user":6}`, string(out))

	for _, input := range []string{``, `{`, `[]`, `"x"`, `{"text":1}`, `{"text":"a"} {}`, `{"text":"a","user_id":9}`, `{"caller":{"ItsmUserID":9}}`} {
		_, err := echo("echo").Run(context.Background(), Caller{ItsmUserID: 6}, json.RawMessage(input))
		var r *Refusal
		require.ErrorAs(t, err, &r, input)
		assert.Equal(t, CodeInvalidInput, r.Code)
	}
}

func TestSet(t *testing.T) {
	s, err := NewSet(echo("a"), echo("b"))
	require.NoError(t, err)
	assert.Equal(t, []llm.ToolSpec{{Name: "a"}, {Name: "b"}}, s.Specs())
	_, ok := s.Find("c")
	assert.False(t, ok)
	_, err = NewSet(echo("a"), echo("a"))
	assert.Error(t, err)
}
