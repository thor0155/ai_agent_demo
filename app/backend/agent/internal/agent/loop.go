// Package agent is the tool-calling loop: it asks the model, runs the tools
// the model asks for, gives it the results and asks again, until the answer
// is complete or a limit is reached. It knows neither the model's API nor
// what the tools do.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/tool"

	"github.com/cockroachdb/errors"
	"go.uber.org/zap"
)

// Limits bound one run. The run's time is bounded by its context.
type Limits struct {
	ModelCalls   int           // calls to the model
	ToolCalls    int           // tool calls carried out; the model is told of the rest
	ToolTimeout  time.Duration // each tool call
	ToolParallel int           // tool calls at the same time
	ToolResult   int           // bytes of one tool result
	ToolResults  int           // bytes of all tool results of the run
	// History is how many bytes of earlier messages, tool results included,
	// a new message may bring along.
	History int
}

// DefaultLimits are for a model with a large context.
var DefaultLimits = Limits{ModelCalls: 8, ToolCalls: 20, ToolTimeout: 10 * time.Second, ToolParallel: 4, ToolResult: 64 << 10,
	ToolResults: 256 << 10, History: 256 << 10}

// minContext is the least that holds the system prompt and the tools (about
// 2,300 tokens), a message of full length, the answer, and a few questions.
const minContext = 32768

// LimitsFor keeps a run inside a model's context of that many tokens. Some
// servers, such as Ollama, drop what does not fit without a word. A token of
// what conversations hold is close to 3 bytes: the history gets about half of
// the context, the tool results a quarter.
func LimitsFor(context int) (Limits, error) {
	if context < minContext {
		return Limits{}, errors.Newf("the model's context of %d tokens is less than %d", context, minContext)
	}
	l := DefaultLimits
	l.History = min(l.History, context/2*3)
	l.ToolResults = min(l.ToolResults, context/4*3)
	l.ToolResult = min(l.ToolResult, l.ToolResults)
	return l, nil
}

// Why a run ended without an answer.
var (
	ErrModel       = errors.New("the model call failed")
	ErrModelCalls  = errors.New("no answer within the limit of model calls")
	ErrOutputLimit = errors.New("the model's output was cut off")
	ErrRefusal     = errors.New("the model declined to answer")
	ErrRecord      = errors.New("a tool call could not be recorded")
)

type EventType string

const (
	EventStart     EventType = "start"      // the run begins
	EventText      EventType = "text"       // more of the answer's text
	EventToolStart EventType = "tool_start" // a tool call begins
	EventToolEnd   EventType = "tool_end"   // a tool call ended, with its outcome
)

type Event struct {
	Type    EventType
	Text    string
	CallID  string
	Tool    string
	Outcome Outcome
}

type Outcome string

const (
	OutcomeOK      Outcome = "ok"
	OutcomeRefused Outcome = "refused" // because of what the model asked
	OutcomeError   Outcome = "error"   // the tool failed
)

const (
	codeUnknownTool = "UnknownTool"
	codeTooMany     = "TooManyToolCalls"
	codeToolFailed  = "ToolFailed"
	codeTooLarge    = "ResultTooLarge"
)

// ToolRecord is one tool call, for the audit log.
type ToolRecord struct {
	Call      llm.ToolCall
	Outcome   Outcome
	Code      string // why it was not ok
	StartedAt time.Time
	Duration  time.Duration
}

// Answered tells whether the tool has looked something up: a refusal such as
// NotFound is an answer, one from before the lookup is not.
func (r ToolRecord) Answered() bool {
	switch r.Code {
	case tool.CodeInvalidInput, codeUnknownTool, codeTooMany:
		return false
	}
	return r.Outcome != OutcomeError
}

type Input struct {
	Caller tool.Caller
	// Messages is the conversation, ending with the user's new message.
	Messages []llm.Message
	// OnEvent follows the run; OnToolCall records a tool call, and an error
	// from it ends the run. Both are called on the goroutine of Run.
	OnEvent    func(Event)
	OnToolCall func(context.Context, ToolRecord) error
}

// Result is what the run added, also when it failed.
type Result struct {
	Messages   []llm.Message
	ModelCalls int
	Usage      llm.Usage
}

type Loop struct {
	model  llm.Model
	tools  *tool.Set
	limits Limits
	log    *zap.Logger
}

func NewLoop(model llm.Model, tools *tool.Set, limits Limits, log *zap.Logger) *Loop {
	return &Loop{model: model, tools: tools, limits: limits, log: log.Named("agent")}
}

func (l *Loop) Model() string { return l.model.Name() }

func (l *Loop) Limits() Limits { return l.limits }

// Run answers the last message. When it returns no error, the result's last
// message is the answer.
func (l *Loop) Run(ctx context.Context, in Input) (Result, error) {
	var res Result
	toolCalls := 0
	var room atomic.Int64 // for more tool results, in bytes
	room.Store(int64(l.limits.ToolResults))
	for {
		if err := ctx.Err(); err != nil {
			return res, errors.WithStack(err)
		}
		res.ModelCalls++
		resp, err := l.model.Call(ctx, llm.Request{System: systemPrompt, Tools: l.tools.Specs(),
			Messages: append(in.Messages[:len(in.Messages):len(in.Messages)], res.Messages...)},
			func(text string) { in.OnEvent(Event{Type: EventText, Text: text}) })
		if err != nil {
			if ctx.Err() != nil {
				return res, errors.WithStack(ctx.Err())
			}
			return res, errors.Mark(errors.Wrap(err, "call the model"), ErrModel)
		}
		res.Usage.Add(resp.Usage)
		res.Messages = append(res.Messages, resp.Message)
		switch resp.Stop {
		case llm.StopEndTurn:
			// A model can end its turn with nothing, as a rule after tool
			// results. That is no answer, and such a message must not stay in
			// the conversation.
			text, err := llm.Text(resp.Message)
			if err != nil {
				return res, errors.Mark(err, ErrModel)
			}
			if strings.TrimSpace(text) == "" {
				return res, errors.Mark(errors.New("the model ended its turn without an answer"), ErrModel)
			}
			return res, nil
		case llm.StopToolUse:
		case llm.StopMaxTokens: // its tool calls may be cut off: none is run
			return res, errors.WithStack(ErrOutputLimit)
		case llm.StopRefusal:
			return res, errors.WithStack(ErrRefusal)
		default:
			return res, errors.Mark(errors.Newf("the model stopped for %q", resp.Stop), ErrModel)
		}
		if len(resp.ToolCalls) == 0 {
			return res, errors.Mark(errors.New("the model asked for tools and named none"), ErrModel)
		}
		// Without another model call nobody would read the results, so the
		// tools do not run.
		if res.ModelCalls >= l.limits.ModelCalls {
			return res, errors.WithStack(ErrModelCalls)
		}
		allowed := min(max(l.limits.ToolCalls-toolCalls, 0), len(resp.ToolCalls))
		toolCalls += allowed
		results, err := l.runTools(ctx, in, resp.ToolCalls, allowed, &room)
		if err != nil {
			return res, err
		}
		m, err := llm.ToolResults(results)
		if err != nil {
			return res, err
		}
		res.Messages = append(res.Messages, m)
	}
}

type done struct {
	index  int
	record ToolRecord
	result llm.ToolResult
}

// runTools runs the first allowed calls, some at the same time, and answers
// every call, in order. It returns once all of them have ended.
func (l *Loop) runTools(ctx context.Context, in Input, calls []llm.ToolCall, allowed int, room *atomic.Int64) ([]llm.ToolResult, error) {
	ch := make(chan done, len(calls)) // never blocks a tool
	slots := make(chan struct{}, max(l.limits.ToolParallel, 1))
	for i, call := range calls {
		in.OnEvent(Event{Type: EventToolStart, CallID: call.ID, Tool: call.Name})
		if i >= allowed {
			ch <- refuse(i, call, codeTooMany, "too many tool calls; answer with what you have")
			continue
		}
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			ch <- l.runTool(ctx, in.Caller, i, call, room)
		}()
	}
	results := make([]llm.ToolResult, len(calls))
	var failed error
	for range calls {
		d := <-ch
		results[d.index] = d.result
		in.OnEvent(Event{Type: EventToolEnd, CallID: d.record.Call.ID, Tool: d.record.Call.Name, Outcome: d.record.Outcome})
		// also after a failure or a cancel: the call was made
		if err := in.OnToolCall(context.WithoutCancel(ctx), d.record); err != nil && failed == nil {
			failed = errors.Mark(errors.Wrap(err, "record a tool call"), ErrRecord)
		}
	}
	if failed == nil && ctx.Err() != nil {
		failed = errors.WithStack(ctx.Err())
	}
	return results, failed
}

func (l *Loop) runTool(ctx context.Context, caller tool.Caller, i int, call llm.ToolCall, room *atomic.Int64) done {
	t, ok := l.tools.Find(call.Name)
	if !ok {
		return refuse(i, call, codeUnknownTool, "there is no such tool")
	}
	// Kept free before it runs, whatever runs at the same time: what a tool
	// changed must not go unread, and its result is smaller than this.
	reserved := l.limits.ToolResults / 8
	if !take(room, reserved) {
		return refuse(i, call, codeTooMany, "no room for more results; answer with what you have")
	}
	started := time.Now()
	out, err := l.invoke(ctx, t, caller, call.Input)
	var d done
	var r *tool.Refusal
	switch {
	case errors.As(err, &r):
		d = refuse(i, call, r.Code, r.Message)
	case err != nil:
		l.log.Error("tool failed", zap.String("tool", call.Name), zap.Uint64("account_id", caller.AccountID), zap.Error(err))
		d = answer(i, call, OutcomeError, codeToolFailed, "the tool failed; the data is not available now")
	case len(out) > l.limits.ToolResult || !take(room, len(out)-reserved):
		l.log.Error("tool result too large", zap.String("tool", call.Name), zap.Int("bytes", len(out)))
		d = answer(i, call, OutcomeOK, codeTooLarge, "the call succeeded and was carried out, but its result is too large to show")
	default:
		d = done{index: i, record: ToolRecord{Call: call, Outcome: OutcomeOK},
			result: llm.ToolResult{CallID: call.ID, Content: string(out)}}
	}
	if d.result.IsError { // no result took the room
		take(room, -reserved)
	}
	d.record.StartedAt, d.record.Duration = started, time.Since(started)
	return d
}

// take uses n bytes of room, or nothing when there are not as many. Less than
// 0 gives some back, which always works: room is never below 0, not even for
// a moment.
func take(room *atomic.Int64, n int) bool {
	for {
		old := room.Load()
		left := old - int64(n)
		if left < 0 {
			return false
		}
		if room.CompareAndSwap(old, left) {
			return true
		}
	}
}

// invoke bounds the call's time, and turns a panic, which would end the whole
// process from this goroutine, into an error.
func (l *Loop) invoke(ctx context.Context, t tool.Tool, caller tool.Caller, input json.RawMessage) (out json.RawMessage, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = errors.Newf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, l.limits.ToolTimeout)
	defer cancel()
	return t.Run(ctx, caller, input)
}

func refuse(i int, call llm.ToolCall, code, message string) done {
	return answer(i, call, OutcomeRefused, code, message)
}

// answer tells the model why the call has no result.
func answer(i int, call llm.ToolCall, outcome Outcome, code, message string) done {
	return done{index: i, record: ToolRecord{Call: call, Outcome: outcome, Code: code, StartedAt: time.Now()},
		result: llm.ToolResult{CallID: call.ID, Content: fmt.Sprintf("%s: %s", code, message), IsError: true}}
}
