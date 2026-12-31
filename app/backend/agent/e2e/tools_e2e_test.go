//go:build e2e

package e2e

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/fake"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/agent/internal/tool/itsmtool"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
)

// The tools against the real ITSM service: they read what it answers, and a
// fooled model gets no other employee's data.
func TestToolsOnItsm(t *testing.T) {
	ctx := context.Background()
	token, err := security.ReadSecretFile(filepath.Join(cmp.Or(os.Getenv("SECRETS_DIR"), "../../../../.secrets"), "internal.token"))
	require.NoError(t, err)
	client := itsm.New(cmp.Or(os.Getenv("ITSM_URL"), "http://localhost:8091"), token, 10*time.Second, nil)
	const irene, leo = 6, 9 // the sample data's IDs are fixed
	mine, err := client.For(irene).Tickets(ctx, "")
	require.NoError(t, err)
	require.NotEmpty(t, mine)
	theirs, err := client.For(leo).Tickets(ctx, "")
	require.NoError(t, err)
	require.NotEmpty(t, theirs)

	set, err := tool.NewSet(itsmtool.New(client)...)
	require.NoError(t, err)
	number := func(no string) string { return `{"ticket_no":"` + no + `"}` }
	model := fake.New(fake.Use(
		fake.Call("1", "get_my_profile", `{}`),
		fake.Call("2", "list_my_tickets", `{"status":"closed"}`),
		fake.Call("3", "get_ticket", number(mine[0].TicketNo)),
		fake.Call("4", "list_access_items", `{}`),
		fake.Call("5", "list_my_access_requests", `{}`),
		fake.Call("6", "get_ticket", number(theirs[0].TicketNo)),
	), fake.Say("done"))
	user, err := llm.UserText("hi")
	require.NoError(t, err)
	res, err := agent.NewLoop(model, set, agent.DefaultLimits, zap.NewNop()).Run(ctx, agent.Input{
		Caller: tool.Caller{AccountID: irene, ItsmUserID: irene}, Messages: []llm.Message{user},
		OnEvent: func(agent.Event) {}, OnToolCall: func(context.Context, agent.ToolRecord) error { return nil },
	})
	require.NoError(t, err)

	var results []struct {
		Content string `json:"content"`
		IsError bool   `json:"is_error"`
	}
	require.NoError(t, json.Unmarshal(res.Messages[1].Content, &results))
	require.Len(t, results, 6)
	for i, want := range []string{"irene.lee@example.com", `"closed"`, mine[0].Title, `"vpn"`, `"items"`} {
		assert.False(t, results[i].IsError, results[i].Content)
		assert.Contains(t, results[i].Content, want)
	}
	assert.True(t, results[5].IsError)
	assert.Contains(t, results[5].Content, "NotFound")
}
