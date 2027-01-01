package fakeapi_test

import (
	"net/http/httptest"
	"testing"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/fakeapi"
	"aiagentdemo/agent/internal/llm/provider"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// The stand-in does the same in both formats, as the service's adapters read
// them.
func TestBothFormats(t *testing.T) {
	srv := httptest.NewServer(fakeapi.Handler())
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	t.Setenv("ANTHROPIC_API_KEY", "fake")
	t.Setenv("OPENAI_BASE_URL", srv.URL+"/v1/")
	t.Setenv("OPENAI_API_KEY", "")
	for _, name := range []string{"claude", "openai"} {
		t.Run(name, func(t *testing.T) {
			m, err := provider.New(llm.Config{Provider: name, Name: "m", Effort: llm.EffortDefault, MaxTokens: 100}, zap.NewNop())
			require.NoError(t, err)
			ask := func(messages ...llm.Message) *llm.Response {
				res, err := m.Call(t.Context(), llm.Request{System: "sys", Messages: messages}, func(string) {})
				require.NoError(t, err)
				return res
			}
			for question, want := range map[string]llm.ToolCall{
				"我的工單":           {Name: "list_my_tickets", Input: []byte(`{}`)},
				"工單 IT-1009 的內容": {Name: "get_ticket", Input: []byte(`{"ticket_no":"IT-1009"}`)},
				"申請 vpn 權限":      {Name: "request_access", Input: []byte(`{"item_code":"vpn","reason":"申請 vpn 權限"}`)},
				"文件：密碼規則":        {Name: "search_docs", Input: []byte(`{"question":"文件：密碼規則"}`)},
			} {
				user, err := llm.UserText(question)
				require.NoError(t, err)
				res := ask(user)
				require.Len(t, res.ToolCalls, 1)
				assert.Equal(t, llm.StopToolUse, res.Stop)
				assert.Equal(t, want.Name, res.ToolCalls[0].Name)
				assert.JSONEq(t, string(want.Input), string(res.ToolCalls[0].Input))

				results, err := llm.ToolResults([]llm.ToolResult{{CallID: res.ToolCalls[0].ID, Content: "the result"}})
				require.NoError(t, err)
				res = ask(user, res.Message, results)
				assert.Equal(t, llm.StopEndTurn, res.Stop)
				text, err := llm.Text(res.Message)
				require.NoError(t, err)
				assert.Equal(t, "（假模型，"+name+" 格式）結果：the result", text)
			}
		})
	}
}
