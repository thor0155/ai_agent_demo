package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/llm/fake"
	"aiagentdemo/agent/internal/tool"

	"github.com/cockroachdb/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

var limits = Limits{ModelCalls: 4, ToolCalls: 5, ToolTimeout: 100 * time.Millisecond, ToolParallel: 3, ToolResult: 1000, ToolResults: 2000}

type none struct{}

func simple(name string, run func(ctx context.Context) (any, error)) tool.Tool {
	return tool.New(llm.ToolSpec{Name: name}, func(ctx context.Context, _ tool.Caller, _ none) (any, error) { return run(ctx) })
}

type trace struct {
	events  []Event
	records map[string]ToolRecord
	failOn  string
}

func run(t *testing.T, ctx context.Context, m llm.Model, tr *trace, tools ...tool.Tool) (Result, error) {
	t.Helper()
	set, err := tool.NewSet(tools...)
	require.NoError(t, err)
	user, err := llm.UserText("hi")
	require.NoError(t, err)
	tr.records = map[string]ToolRecord{}
	return NewLoop(m, set, limits, zap.NewNop()).Run(ctx, Input{
		Messages: []llm.Message{user},
		OnEvent:  func(e Event) { tr.events = append(tr.events, e) },
		OnToolCall: func(ctx context.Context, r ToolRecord) error {
			tr.records[r.Call.ID] = r
			if r.Call.ID == tr.failOn {
				return errors.New("audit down")
			}
			return ctx.Err()
		},
	})
}

type resultBlock struct {
	ToolUseID string `json:"tool_use_id"`
	Content   string `json:"content"`
	IsError   bool   `json:"is_error"`
}

func results(t *testing.T, m llm.Message) []resultBlock {
	t.Helper()
	assert.Equal(t, llm.RoleUser, m.Role)
	var b []resultBlock
	require.NoError(t, json.Unmarshal(m.Content, &b))
	return b
}

func TestAnswerWithoutTools(t *testing.T) {
	m, tr := fake.New(fake.Say("hello")), &trace{}
	res, err := run(t, context.Background(), m, tr)
	require.NoError(t, err)
	assert.Equal(t, 1, res.ModelCalls)
	text, err := llm.Text(res.Messages[0])
	require.NoError(t, err)
	assert.Equal(t, "hello", text)
	assert.Equal(t, []Event{{Type: EventText, Text: "hello"}}, tr.events)
	assert.NotEmpty(t, m.Requests()[0].System)
}

// Three tools wait for each other, so they must run at the same time; the
// results keep the order of the calls.
func TestToolsRunAtTheSameTime(t *testing.T) {
	var here atomic.Int32
	all := make(chan struct{})
	meet := func(name string) tool.Tool {
		return simple(name, func(ctx context.Context) (any, error) {
			if here.Add(1) == 3 {
				close(all)
			}
			select {
			case <-all:
				return name, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
	}
	m, tr := fake.New(fake.Use(fake.Call("1", "a", `{}`), fake.Call("2", "b", `{}`), fake.Call("3", "c", `{}`)), fake.Say("done")), &trace{}
	res, err := run(t, context.Background(), m, tr, meet("a"), meet("b"), meet("c"))
	require.NoError(t, err)
	assert.Equal(t, []resultBlock{{"1", `"a"`, false}, {"2", `"b"`, false}, {"3", `"c"`, false}}, results(t, res.Messages[1]))
	assert.Equal(t, llm.Usage{InputTokens: 200, OutputTokens: 20, CacheReadTokens: 10, CacheWriteTokens: 2}, res.Usage)

	// the second call gets all that was said, unchanged
	second := m.Requests()[1].Messages
	require.Len(t, second, 3)
	assert.Equal(t, res.Messages[:2], second[1:])
}

func TestToolProblemsAreToldToTheModel(t *testing.T) {
	tools := []tool.Tool{
		simple("breaks", func(context.Context) (any, error) { return nil, errors.New("password=hunter2") }),
		simple("panics", func(context.Context) (any, error) { panic("oh") }),
		simple("hangs", func(ctx context.Context) (any, error) { <-ctx.Done(); return nil, ctx.Err() }),
		simple("large", func(context.Context) (any, error) { return make([]int, 1000), nil }),
	}
	m, tr := fake.New(fake.Use(fake.Call("1", "breaks", `{}`), fake.Call("2", "panics", `{}`), fake.Call("3", "hangs", `{}`),
		fake.Call("4", "large", `{}`), fake.Call("5", "run_sql", `{}`)), fake.Say("sorry")), &trace{}
	res, err := run(t, context.Background(), m, tr, tools...)
	require.NoError(t, err)
	for _, r := range results(t, res.Messages[1]) {
		assert.True(t, r.IsError)
		assert.NotContains(t, r.Content, "hunter2")
	}
	for id, want := range map[string][2]string{"1": {"error", "ToolFailed"}, "2": {"error", "ToolFailed"}, "3": {"error", "ToolFailed"},
		"4": {"ok", "ResultTooLarge"}, "5": {"refused", "UnknownTool"}} {
		assert.Equal(t, want, [2]string{string(tr.records[id].Outcome), tr.records[id].Code}, id)
	}
}

// Tool results together must leave the conversation in the model's context.
func TestToolResultsTogether(t *testing.T) {
	var ran atomic.Int32
	text := func(name string, n int) tool.Tool {
		return simple(name, func(context.Context) (any, error) { ran.Add(1); return strings.Repeat("x", n-2), nil })
	}
	tr := &trace{}
	_, err := run(t, context.Background(), fake.New(
		fake.Use(fake.Call("1", "long", `{}`), fake.Call("2", "medium", `{}`)), fake.Use(fake.Call("3", "long", `{}`)),
		fake.Use(fake.Call("4", "short", `{}`)), fake.Say("done")), tr, text("long", 900), text("medium", 600), text("short", 100))
	require.NoError(t, err)
	assert.Equal(t, []string{"ok", "ok", "ok ResultTooLarge", "ok"}, outcomes(tr, "1", "2", "3", "4"), "a result that is not shown takes no room")

	ran.Store(0)
	tr = &trace{}
	_, err = run(t, context.Background(), fake.New(
		fake.Use(fake.Call("1", "long", `{}`)), fake.Use(fake.Call("2", "long", `{}`)), fake.Use(fake.Call("3", "writes", `{}`)),
		fake.Say("done")), tr, text("long", 900), text("writes", 50))
	require.NoError(t, err)
	assert.Equal(t, []string{"ok", "ok", "refused TooManyToolCalls"}, outcomes(tr, "1", "2", "3"))
	assert.EqualValues(t, 2, ran.Load(), "nothing is changed that the model may not read about")
}

// A call that runs next to others finds the room for its result kept free.
func TestRoomIsKeptForParallelCalls(t *testing.T) {
	started, filled := make(chan struct{}), make(chan struct{})
	text := func(n int) string { return strings.Repeat("x", n-2) }
	tr := &trace{}
	_, err := run(t, context.Background(), fake.New(
		fake.Use(fake.Call("1", "first", `{}`)), fake.Use(fake.Call("2", "fills", `{}`), fake.Call("3", "writes", `{}`)), fake.Say("done")), tr,
		simple("first", func(context.Context) (any, error) { return text(1000), nil }),
		simple("fills", func(context.Context) (any, error) { <-started; defer close(filled); return text(900), nil }),
		simple("writes", func(context.Context) (any, error) {
			close(started)
			<-filled
			time.Sleep(20 * time.Millisecond)
			return text(200), nil
		}))
	require.NoError(t, err)
	assert.Equal(t, []string{"ok", "ok ResultTooLarge", "ok"}, outcomes(tr, "1", "2", "3"))
}

func TestGivingRoomBackNeverFails(t *testing.T) {
	var room atomic.Int64
	var failed atomic.Int32
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200_000 {
			take(&room, 1<<40) // never that much
		}
	})
	wg.Go(func() {
		for range 200_000 {
			if !take(&room, -1) {
				failed.Add(1)
			}
		}
	})
	wg.Wait()
	assert.Zero(t, failed.Load())
	assert.EqualValues(t, 200_000, room.Load())
}

func outcomes(tr *trace, ids ...string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, strings.TrimSpace(string(tr.records[id].Outcome)+" "+tr.records[id].Code))
	}
	return out
}

func TestLimitsFor(t *testing.T) {
	small, err := LimitsFor(32768)
	require.NoError(t, err)
	assert.Equal(t, []int{48 << 10, 24 << 10, 24 << 10}, []int{small.History, small.ToolResults, small.ToolResult})
	large, err := LimitsFor(1_000_000)
	require.NoError(t, err)
	assert.Equal(t, DefaultLimits, large)
	_, err = LimitsFor(4096)
	assert.Error(t, err)
}

func TestLimits(t *testing.T) {
	var ran atomic.Int32
	count := simple("count", func(context.Context) (any, error) { return ran.Add(1), nil })
	four := fake.Use(fake.Call("1", "count", `{}`), fake.Call("2", "count", `{}`), fake.Call("3", "count", `{}`), fake.Call("4", "count", `{}`))
	res, err := run(t, context.Background(), fake.New(four, four, four, four, four), &trace{}, count)
	assert.ErrorIs(t, err, ErrModelCalls)
	assert.Equal(t, 4, res.ModelCalls)
	assert.EqualValues(t, 5, ran.Load(), "of 16 tool calls")
	assert.True(t, results(t, res.Messages[3])[3].IsError, "the sixth is refused")
}

// Nobody would read the results of tools that the last model call asks for.
func TestTheLastModelCallRunsNoTools(t *testing.T) {
	var ran atomic.Int32
	count := simple("count", func(context.Context) (any, error) { return ran.Add(1), nil })
	one := fake.Use(fake.Call("1", "count", `{}`))
	res, err := run(t, context.Background(), fake.New(one, one, one, one), &trace{}, count)
	assert.ErrorIs(t, err, ErrModelCalls)
	assert.Equal(t, limits.ModelCalls, res.ModelCalls)
	assert.EqualValues(t, limits.ModelCalls-1, ran.Load())
}

// Tool calls of a cut-off or declined message must not run.
func TestOnlyACompleteRequestRunsTools(t *testing.T) {
	never := simple("never", func(context.Context) (any, error) { t.Error("ran"); return nil, nil })
	for reason, want := range map[llm.StopReason]error{llm.StopMaxTokens: ErrOutputLimit, llm.StopRefusal: ErrRefusal, "new_reason": ErrModel} {
		step := func(ctx context.Context, req llm.Request, onText func(string)) (*llm.Response, error) {
			r, err := fake.Stop(reason, "x")(ctx, req, onText)
			r.ToolCalls = []llm.ToolCall{fake.Call("1", "never", `{}`)}
			return r, err
		}
		_, err := run(t, context.Background(), fake.New(step), &trace{}, never)
		assert.True(t, errors.Is(err, want), reason)
	}
	_, err := run(t, context.Background(), fake.New(fake.Use()), &trace{}, never)
	assert.True(t, errors.Is(err, ErrModel), "tool_use without a tool")
	_, err = run(t, context.Background(), fake.New(fake.Fail(errors.New("503"))), &trace{}, never)
	assert.True(t, errors.Is(err, ErrModel))
}

func TestAnEmptyAnswerIsNoAnswer(t *testing.T) {
	empty := func(context.Context, llm.Request, func(string)) (*llm.Response, error) {
		return &llm.Response{Message: llm.Message{Role: llm.RoleAssistant, Content: json.RawMessage(`[]`)}, Stop: llm.StopEndTurn}, nil
	}
	for _, step := range []fake.Step{empty, fake.Say(" \n")} {
		_, err := run(t, context.Background(), fake.New(step), &trace{})
		assert.True(t, errors.Is(err, ErrModel))
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := run(t, ctx, fake.New(fake.Hang()), &trace{})
	assert.ErrorIs(t, err, context.Canceled)
	assert.False(t, errors.Is(err, ErrModel))

	// during a tool call: it is recorded, and the model is not asked again
	ctx, cancel = context.WithCancel(context.Background())
	m, tr := fake.New(fake.Use(fake.Call("1", "leave", `{}`))), &trace{}
	_, err = run(t, ctx, m, tr, simple("leave", func(context.Context) (any, error) { cancel(); return "ok", nil }))
	assert.ErrorIs(t, err, context.Canceled)
	assert.Contains(t, tr.records, "1")
	assert.Len(t, m.Requests(), 1)
}

func TestARunWithoutItsAuditLogEnds(t *testing.T) {
	m := fake.New(fake.Use(fake.Call("1", "a", `{}`)), fake.Say("never said"))
	_, err := run(t, context.Background(), m, &trace{failOn: "1"}, simple("a", func(context.Context) (any, error) { return 1, nil }))
	assert.ErrorContains(t, err, "audit down")
	assert.True(t, errors.Is(err, ErrRecord))
	assert.Len(t, m.Requests(), 1)
}
