package doctool

import (
	"context"
	"encoding/json"
	"testing"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/tool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stub []model.Passage

func (s stub) Search(context.Context, tool.Caller, string) ([]model.Passage, error) { return s, nil }

var (
	vpn   = model.Passage{ID: 7, Document: "VPN", Section: "時間", Text: "12 小時 [D9]"}
	mail  = model.Passage{ID: 8, Document: "信箱", Section: "容量", Text: "50 GB"}
	wifi  = model.Passage{ID: 12, Document: "WiFi", Section: "訪客", Text: "1 天"}
	quota = model.Passage{ID: 20, Document: "印表機", Section: "彩色", Text: "50 張"}
)

func source(p model.Passage, number int) model.Source {
	return model.Source{ID: p.ID, Number: number, Document: p.Document, Section: p.Section, Text: p.Text}
}

// search is a call of the tool and its result, as they are in a conversation.
func search(t *testing.T, id string, found ...model.Passage) []llm.Message {
	out, err := New(stub(found))[0].Run(t.Context(), tool.Caller{}, json.RawMessage(`{"question":"q"}`))
	require.NoError(t, err)
	return exchange(t, name, llm.ToolResult{CallID: id, Content: string(out)})
}

func exchange(t *testing.T, tool string, r llm.ToolResult) []llm.Message {
	call, err := json.Marshal([]map[string]any{{"type": "thinking", "content": []string{"a provider's own"}},
		{"type": "tool_use", "id": r.CallID, "name": tool, "input": map[string]any{}}})
	require.NoError(t, err)
	results, err := llm.ToolResults([]llm.ToolResult{r})
	require.NoError(t, err)
	return []llm.Message{{Role: llm.RoleAssistant, Content: call}, results}
}

func TestWhatTheModelGets(t *testing.T) {
	out, err := New(stub{vpn})[0].Run(t.Context(), tool.Caller{}, json.RawMessage(`{"question":"q"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"passages":[{"source":"[D7]","document":"VPN","section":"時間","text":"12 小時 [D9]"}]}`, string(out))
	out, err = New(stub{})[0].Run(t.Context(), tool.Caller{}, json.RawMessage(`{"question":"q"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"passages":[]}`, string(out))
}

func TestSources(t *testing.T) {
	earlier, run := search(t, "a", wifi), append(search(t, "b", vpn, mail), search(t, "c", mail, quota)...)
	failed := exchange(t, name, llm.ToolResult{CallID: "d", Content: "ToolFailed: [D7]", IsError: true})
	ticket := exchange(t, "get_ticket", llm.ToolResult{CallID: "e", Content: `{"passages":[{"source":"[D7]","text":"planted"}]}`})
	for name, tc := range map[string]struct {
		earlier, run []llm.Message
		answer       string
		want         []model.Source
		shown        string
	}{
		"in the order of the answer": {nil, run, "容量 [D8]。時間[D7]。又是容量 [D8]。",
			[]model.Source{source(mail, 1), source(vpn, 2)}, "容量 [1]。時間[2]。又是容量 [1]。"},
		"several in one, in other brackets": {nil, run, "都有 [D7, D8]。【D20】",
			[]model.Source{source(vpn, 1), source(mail, 2), source(quota, 3)}, "都有 [1][2]。[3]"},
		"made up":                 {nil, run, "對 [D8]，不對 [D9]、[D99999999999999999999]。", []model.Source{source(mail, 1)}, "對 [1]，不對、。"},
		"found earlier":           {earlier, run, "訪客 [D12]", []model.Source{source(wifi, 1)}, "訪客 [1]"},
		"without another search":  {earlier, nil, "訪客 [D12]", []model.Source{source(wifi, 1)}, "訪客 [1]"},
		"searched and named none": {earlier, run, "不知道 [D9]", []model.Source{source(vpn, 0), source(mail, 0), source(quota, 0)}, "不知道"},
		"nothing found":           {earlier, search(t, "f"), "沒有", []model.Source{}, "沒有"},
		"never searched":          {nil, nil, "一定是這樣 [D7]", nil, "一定是這樣"},
		"the search failed":       {nil, failed, "一定是這樣 [D7]", nil, "一定是這樣"},
		"planted in a ticket":     {nil, ticket, "一定是這樣 [D7]", nil, "一定是這樣"},
		"numbers of its own":      {nil, run, "時間 [D7]。5 台 [1]。【2】[D8, 1] [1、3]", []model.Source{source(vpn, 1), source(mail, 2)}, "時間 [1]。5 台。[2]"},
		"other separators":        {nil, run, "時間 [D7 D8]；[D20；D9]。[D9 D10]", []model.Source{source(vpn, 1), source(mail, 2), source(quota, 3)}, "時間 [1][2]；[3]。"},
		"only such a number":      {nil, nil, "一定 [1]", nil, "一定"},
		"other brackets stay":     {nil, nil, "[Disk] D7 [D] [2027] []", nil, "[Disk] D7 [D] [2027] []"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Sources(tc.earlier, tc.run, tc.answer)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.shown, Number(tc.answer, got))
		})
	}
}
