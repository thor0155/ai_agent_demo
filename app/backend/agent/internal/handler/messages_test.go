package handler_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"aiagentdemo/agent/internal/handler"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/fake"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/pkg/idempotency"

	"github.com/cockroachdb/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type event struct{ Type, Data string }

// ask sends a message over a real connection, whose server cuts a response
// off after 200 ms, and returns the status and the events.
func (a *api) ask(token string, conversation uint64, key, text string) (int, []event) {
	srv := httptest.NewUnstartedServer(a.h)
	srv.Config.WriteTimeout = 200 * time.Millisecond
	srv.Start()
	defer srv.Close()
	b, err := json.Marshal(map[string]any{"text": text, "account_id": 1}) // the account changes nothing
	require.NoError(a.t, err)
	req, err := http.NewRequestWithContext(context.Background(), "POST", srv.URL+messages(conversation), strings.NewReader(string(b)))
	require.NoError(a.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(idempotency.Header, key)
	res, err := http.DefaultClient.Do(req)
	require.NoError(a.t, err)
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, nil
	}
	assert.Equal(a.t, "text/event-stream", res.Header.Get("Content-Type"))
	var events []event
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		if kind, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			events = append(events, event{Type: kind})
		} else if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
			events[len(events)-1].Data = data
		}
	}
	require.NoError(a.t, lines.Err(), "the stream was cut off")
	return res.StatusCode, events
}

func messages(conversation uint64) string {
	return handler.PathPrefix + "/conversations/" + strconv.FormatUint(conversation, 10) + "/messages"
}

func (a *api) conversation(token string) uint64 {
	return into[model.Conversation](a.t, a.start(token, a.t.Name(), "t")).ID
}

func slow(ctx context.Context, _ llm.Request, onText func(string)) (*llm.Response, error) {
	time.Sleep(300 * time.Millisecond) // longer than the server's own limit
	return fake.Say("答案\n第二行")(ctx, llm.Request{}, onText)
}

func TestAMessageIsStreamed(t *testing.T) {
	a := newAPI(t, 1, fake.Use(fake.Call("1", "no_such_tool", `{}`)), slow, fake.Fail(errors.New("secret detail")))
	token := a.token(irene)
	c := a.conversation(token)

	status, events := a.ask(token, c, "m-1", "你好")
	require.Equal(t, http.StatusOK, status)
	require.Len(t, events, 5)
	assert.Equal(t, event{"start", "{}"}, events[0])
	assert.Equal(t, event{"tool_start", `{"id":"1","tool":"no_such_tool"}`}, events[1])
	assert.Equal(t, event{"tool_end", `{"id":"1","tool":"no_such_tool","outcome":"refused"}`}, events[2])
	assert.Equal(t, event{"text", `{"text":"答案\n第二行"}`}, events[3])
	assert.Equal(t, "done", events[4].Type)
	assert.Contains(t, events[4].Data, `"status":"completed"`)

	_, again := a.ask(token, c, "m-1", "你好")
	assert.Equal(t, events[4:], again, "the first run, not run again")

	_, failed := a.ask(token, c, "m-2", "再一次")
	require.Len(t, failed, 2)
	assert.Contains(t, failed[1].Data, `"error_code":"ModelFailed"`)
	assert.NotContains(t, failed[1].Data, "secret detail")

	list := a.send("GET", "/conversations/"+strconv.FormatUint(c, 10)+"/messages", token, "")
	assert.EqualValues(t, 2, list.Page.Total)
	got := into[[]model.Message](t, list)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"m-2", "m-1"}, []string{got[0].IdempotencyKey, got[1].IdempotencyKey})
	assert.Equal(t, []string{"再一次", "failed", ""}, []string{got[0].Text, got[0].Status, got[0].Answer})
	assert.Equal(t, []string{"你好", "completed", "答案\n第二行"}, []string{got[1].Text, got[1].Status, got[1].Answer})
}

func TestMessagesAreTheAccountsOwn(t *testing.T) {
	a := newAPI(t, 1) // the model is never called
	mine, theirs := a.token(irene), a.token(leo)
	c := a.conversation(mine)
	path := "/conversations/" + strconv.FormatUint(c, 10) + "/messages"

	assert.JSONEq(t, "[]", string(a.send("GET", path, mine, "").Data), "empty, not null")
	for _, id := range []string{strconv.FormatUint(c, 10), "999999", "18446744073709551615"} {
		other := "/conversations/" + id + "/messages"
		assert.Equal(t, http.StatusNotFound, a.send("GET", other, theirs, "").Status, id)
		r := a.sendKey("POST", other, theirs, "k", `{"text":"hi"}`)
		assert.Equal(t, http.StatusNotFound, r.Status, id)
		assert.Equal(t, "NotFound", r.Error.Code)
	}
	for _, method := range []string{"GET", "POST"} {
		assert.Equal(t, http.StatusUnauthorized, a.send(method, path, "", `{"text":"hi"}`).Status)
	}
	assert.Equal(t, http.StatusBadRequest, a.send("POST", path, mine, `{"text":"hi"}`).Status, "no key")
	for _, text := range []string{"", " ", "a\x00b", strings.Repeat("字", 4001)} {
		b, err := json.Marshal(map[string]string{"text": text})
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, a.sendKey("POST", path, mine, "k", string(b)).Status)
	}
}

func TestMessagesAreRateLimited(t *testing.T) {
	a := newAPI(t, 1)
	token := a.token(irene)
	// 25 tries span two one-minute windows at most: one has over 10
	last := 0
	for range 25 {
		if last = a.sendKey("POST", "/conversations/999999/messages", token, "k", `{"text":"hi"}`).Status; last == http.StatusTooManyRequests {
			break
		}
	}
	assert.Equal(t, http.StatusTooManyRequests, last)
}
