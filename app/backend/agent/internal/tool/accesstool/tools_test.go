package accesstool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/tool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stub struct {
	Requests
	items []model.AccessRequest
	total int64
}

func (s stub) List(context.Context, uint64, int, int) ([]model.AccessRequest, int64, error) {
	return s.items, s.total, nil
}

func requests(n int, text string) []model.AccessRequest {
	items := make([]model.AccessRequest, n)
	for i := range items {
		items[i] = model.AccessRequest{ID: uint64(100 - i), Reason: text, Comment: text}
	}
	return items
}

// However long the texts are, the employee learns about the newest requests.
func TestTheListFitsIntoAToolResult(t *testing.T) {
	smallest, err := agent.LimitsFor(32768)
	require.NoError(t, err)
	for _, tc := range []struct {
		text      string
		total     int64
		truncated bool
	}{
		{"short", 30, false},
		{"short", 31, true},
		{strings.Repeat("字", 500), 30, true},
		{strings.Repeat("<", 500), 30, true}, // six bytes each in JSON
	} {
		set, err := tool.NewSet(New(stub{items: requests(maxRequests, tc.text), total: tc.total})...)
		require.NoError(t, err)
		l, _ := set.Find("list_my_access_requests")
		out, err := l.Run(context.Background(), tool.Caller{}, json.RawMessage(`{}`))
		require.NoError(t, err)
		assert.Less(t, 2*len(out), smallest.ToolResults, "two of them, with the smallest model")
		var got list
		require.NoError(t, json.Unmarshal(out, &got))
		assert.Equal(t, tc.truncated, got.Truncated)
		require.NotEmpty(t, got.Items)
		assert.EqualValues(t, 100, got.Items[0].ID)
	}
}
