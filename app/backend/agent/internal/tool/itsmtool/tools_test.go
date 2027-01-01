package itsmtool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/pkg/itsmapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/httpx"
)

var caller = tool.Caller{AccountID: 1, ItsmUserID: 6}

// server answers every call with status and body, and keeps the calls.
func server(t *testing.T, status int, body string) (*tool.Set, *[]*http.Request) {
	t.Helper()
	var got []*http.Request
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	set, err := tool.NewSet(New(itsm.New(s.URL, "secret", time.Second, nil))...)
	require.NoError(t, err)
	return set, &got
}

func run(t *testing.T, set *tool.Set, name, input string) (string, error) {
	t.Helper()
	tl, ok := set.Find(name)
	require.True(t, ok, name)
	out, err := tl.Run(context.Background(), caller, json.RawMessage(input))
	return string(out), err
}

// The model has no way to name a user, and is told what it may send.
func TestSchemas(t *testing.T) {
	set, _ := server(t, 200, `{}`)
	require.Len(t, set.Specs(), 5)
	for _, s := range set.Specs() {
		var schema struct {
			Type                 string
			Properties           map[string]json.RawMessage
			AdditionalProperties *bool
		}
		require.NoError(t, json.Unmarshal(s.InputSchema, &schema), s.Name)
		assert.Equal(t, "object", schema.Type)
		require.NotNil(t, schema.AdditionalProperties, s.Name)
		assert.False(t, *schema.AdditionalProperties, s.Name)
		for p := range schema.Properties {
			assert.Contains(t, []string{"status", "ticket_no"}, p, "%s: a new parameter must not name a user", s.Name)
		}
	}
}

func TestCallsAreMadeForTheCaller(t *testing.T) {
	for _, tc := range []struct{ tool, input, body, uri, want string }{
		{"get_my_profile", `{}`, `{"data":{"id":6,"name":"李怡君"}}`, "/me", "李怡君"},
		{"list_my_tickets", `{"status":"open"}`, `{"data":[{"ticket_no":"IT-1001"}]}`, "/tickets?size=50&status=open", "IT-1001"},
		{"get_ticket", `{"ticket_no":"IT-1001"}`, `{"data":{"ticket_no":"IT-1001","description":"壞了"}}`, "/tickets/IT-1001", "壞了"},
		{"list_access_items", `{}`, `{"data":[{"code":"vpn"}]}`, "/access-items", "vpn"},
		{"list_my_access", `{}`, `{"data":[]}`, "/access-requests?size=30", `{"items":[],"truncated":false}`},
	} {
		set, got := server(t, 200, tc.body)
		out, err := run(t, set, tc.tool, tc.input)
		require.NoError(t, err, tc.tool)
		assert.Contains(t, out, tc.want)
		require.Len(t, *got, 1)
		r := (*got)[0]
		assert.Equal(t, itsmapi.PathPrefix+tc.uri, r.RequestURI)
		assert.Equal(t, http.MethodGet, r.Method, "tools only read")
		assert.Equal(t, "6", r.Header.Get(itsmapi.HeaderActingUser))
		assert.Equal(t, "secret", r.Header.Get(httpx.InternalTokenHeader))
	}
}

func TestBadInputNeverReachesItsm(t *testing.T) {
	set, got := server(t, 200, `{"data":{}}`)
	for _, tc := range [][2]string{
		{"get_ticket", `{"ticket_no":"../access-items"}`},
		{"get_ticket", `{"ticket_no":"IT-1001?size=1"}`},
		{"get_ticket", `{"ticket_no":"IT-1001\n"}`},
		{"get_ticket", `{"ticket_no":""}`},
		{"get_ticket", `{"ticket_no":"IT-1001","user_id":9}`},
		{"list_my_tickets", `{"status":"open&requester=9"}`},
		{"list_my_tickets", `{"requester_id":9}`},
		{"get_my_profile", `{"email":"leo.tsai@example.com"}`},
	} {
		_, err := run(t, set, tc[0], tc[1])
		var r *tool.Refusal
		require.ErrorAs(t, err, &r, "%v", tc)
		assert.Equal(t, tool.CodeInvalidInput, r.Code)
	}
	assert.Empty(t, *got)
}

func TestItsmErrors(t *testing.T) {
	set, _ := server(t, 404, `{"error":{"code":"NotFound","message":"not found"}}`)
	_, err := run(t, set, "get_ticket", `{"ticket_no":"IT-9999"}`)
	var r *tool.Refusal
	require.ErrorAs(t, err, &r)
	assert.Equal(t, "NotFound", r.Code)

	for _, status := range []int{401, 403, 500} { // ours to fix, not the model's
		set, _ := server(t, status, `{"error":{"code":"X","message":"internal detail"}}`)
		_, err := run(t, set, "list_my_tickets", `{}`)
		require.Error(t, err)
		assert.False(t, isRefusal(err), "%d", status)
	}

	set, _ = server(t, 404, "404 page not found") // not from ITSM: a wrong URL
	_, err = run(t, set, "list_my_tickets", `{}`)
	require.Error(t, err)
	assert.False(t, isRefusal(err))
}

func isRefusal(err error) bool { _, ok := err.(*tool.Refusal); return ok }

// The longest lists ITSM can hold fit into a tool result, and say that there
// may be more.
func TestLongLists(t *testing.T) {
	smallest, err := agent.LimitsFor(32768)
	require.NoError(t, err)
	entry := `{"title":"` + strings.Repeat("字", 200) + `"},`
	set, _ := server(t, 200, `{"data":[`+strings.TrimSuffix(strings.Repeat(entry, itsm.MaxTickets), ",")+`]}`)
	out, err := run(t, set, "list_my_tickets", `{}`)
	require.NoError(t, err)
	assert.Contains(t, out, `"truncated":true`)
	assert.Less(t, 2*len(out), smallest.ToolResults, "two of them, with the smallest model")

	entry = `{"reason":"` + strings.Repeat("字", 500) + `"},`
	set, _ = server(t, 200, `{"data":[`+strings.TrimSuffix(strings.Repeat(entry, itsm.MaxAccessRequests), ",")+`]}`)
	out, err = run(t, set, "list_my_access", `{}`)
	require.NoError(t, err)
	assert.Contains(t, out, `"truncated":true`)
	assert.Less(t, 2*len(out), smallest.ToolResults, "two of them, with the smallest model")
}
