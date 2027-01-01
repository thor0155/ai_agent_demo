// Package chat answers employees' messages: it checks whose conversation it
// is, runs the agent and keeps what happened.
package chat

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/conversationd"
	"aiagentdemo/agent/internal/dao/rund"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/model/entity"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/agent/internal/tool/doctool"
	"aiagentdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	// MaxText is the longest message, in characters.
	MaxText = 4000
	// maxRuns is how many answers a conversation holds. Each new one sends
	// all of the earlier ones to the model again.
	maxRuns = 50
	// finishTimeout is for writing the end of a run, also after a cancel.
	finishTimeout = 10 * time.Second
)

// Why a run has no answer (runs.error_code).
const (
	CodeCanceled    = "Canceled"    // the employee left
	CodeTimeout     = "Timeout"     // over the run's time
	CodeInterrupted = "Interrupted" // the process ended during the run
	CodeModelFailed = "ModelFailed"
	CodeStepLimit   = "StepLimit"
	CodeOutputLimit = "OutputLimit"
	CodeRefused     = "Refused"
	CodeInternal    = "Internal"
)

type Service struct {
	db            postgres.DB
	accounts      accountd.AccountDao
	conversations conversationd.ConversationDao
	runs          rund.RunDao
	loop          *agent.Loop
	timeout       time.Duration
	log           *zap.Logger
}

// NewService gives each run at most timeout.
func NewService(db postgres.DB, accounts accountd.AccountDao, conversations conversationd.ConversationDao,
	runs rund.RunDao, loop *agent.Loop, timeout time.Duration, log *zap.Logger) *Service {
	return &Service{db: db, accounts: accounts, conversations: conversations, runs: runs, loop: loop, timeout: timeout,
		log: log.Named("chat")}
}

// Send answers a message, with onEvent following the run. The same request
// again (the same key) returns the first run, without events. An error means
// that no run was started, or that its end could not be written; a run
// without an answer is no error and says why in its ErrorCode.
func (s *Service) Send(ctx context.Context, accountID, conversationID uint64, key, text string, onEvent func(agent.Event)) (*model.Run, error) {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > MaxText || strings.ContainsRune(text, 0) {
		return nil, errorx.InvalidRequestError
	}
	account, err := s.accounts.FindByID(s.db.Session().WithContext(ctx), accountID)
	if err != nil {
		return nil, err
	}
	if account == nil {
		return nil, errorx.UnauthorizedError
	}
	run, messages, err := s.start(ctx, accountID, conversationID, key, text)
	if err != nil {
		return nil, err
	}
	if messages == nil {
		return s.replay(ctx, run)
	}

	onEvent(agent.Event{Type: agent.EventStart})
	runCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	record := s.record(run.ID, account.ID)
	res, runErr := s.loop.Run(runCtx, agent.Input{
		Caller:   tool.Caller{AccountID: account.ID, ItsmUserID: account.ItsmUserID, RunID: run.ID},
		Messages: messages,
		OnEvent:  onEvent,
		OnToolCall: func(ctx context.Context, r agent.ToolRecord) error {
			run.LookedUp = run.LookedUp || r.Outcome != agent.OutcomeError
			return record(ctx, r)
		},
	})
	if runErr == nil {
		runErr = addSources(run, messages, res.Messages)
	}
	if runErr != nil {
		run.Status, run.ErrorCode = outcome(ctx, runErr)
		if run.Status == entity.RunFailed {
			s.log.Error("run failed", zap.Uint64("run_id", run.ID), zap.String("code", run.ErrorCode), zap.Error(runErr))
		}
	} else {
		run.Status = entity.RunCompleted
	}
	if err := s.finish(ctx, run, res); err != nil {
		return nil, err
	}
	return view(run, res.Messages)
}

// List returns a page of the conversation's messages, the newest first, and
// how many there are.
func (s *Service) List(ctx context.Context, accountID, conversationID uint64, offset, limit int) ([]model.Message, int64, error) {
	db := s.db.Session().WithContext(ctx)
	c, err := s.conversations.FindOwned(db, accountID, conversationID)
	if err != nil {
		return nil, 0, err
	}
	if c == nil {
		return nil, 0, errorx.NotFoundError
	}
	runs, total, err := s.runs.List(db, c.ID, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.Message, 0, len(runs)) // empty, never null
	if len(runs) == 0 {
		return out, total, nil
	}
	ids := make([]uint64, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	stored, err := s.runs.Ends(db, ids)
	if err != nil {
		return nil, 0, err
	}
	ends := make(map[uint64][]llm.Message, len(runs))
	for _, m := range stored {
		ends[m.RunID] = append(ends[m.RunID], llm.Message{Role: llm.Role(m.Role), Content: json.RawMessage(m.Content)})
	}
	for _, r := range runs {
		if len(ends[r.ID]) == 0 {
			return nil, 0, errors.Newf("run %d has no message", r.ID)
		}
		if r.Status == entity.RunRunning && r.DeadlineAt.Before(now()) {
			r.Status, r.ErrorCode = entity.RunFailed, CodeInterrupted // as the next message will write it
		}
		run, err := view(r, ends[r.ID])
		if err != nil {
			return nil, 0, err
		}
		text, err := llm.Text(ends[r.ID][0])
		if err != nil {
			return nil, 0, err
		}
		out = append(out, model.Message{Run: *run, IdempotencyKey: r.IdempotencyKey, Text: text, CreatedAt: r.StartedAt})
	}
	return out, total, nil
}

// start opens a run and returns it with the conversation to send, or, for a
// key that was used, the first run and no messages.
func (s *Service) start(ctx context.Context, accountID, conversationID uint64, key, text string) (*entity.Run, []llm.Message, error) {
	hash := sha256.Sum256([]byte(text))
	user, err := llm.UserText(text)
	if err != nil {
		return nil, nil, err
	}
	var run *entity.Run
	var messages []llm.Message
	err = s.db.Session().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// locked: two messages at once open their runs one after the other
		c, err := s.conversations.LockOwned(tx, accountID, conversationID)
		if err != nil {
			return err
		}
		if c == nil {
			return errorx.NotFoundError
		}
		now := now()
		if err := s.runs.ExpireRunning(tx, c.ID, now, CodeInterrupted); err != nil {
			return err
		}
		if run, err = s.runs.FindByKey(tx, c.ID, key); err != nil {
			return err
		}
		if run != nil {
			if subtle.ConstantTimeCompare(run.RequestHash, hash[:]) != 1 {
				return apierr.IdempotencyKeyReusedError
			}
			if run.Status == entity.RunRunning {
				return apierr.RunInProgressError
			}
			return nil
		}
		running, err := s.runs.HasRunning(tx, c.ID)
		if err != nil {
			return err
		}
		if running {
			return apierr.RunInProgressError
		}
		n, err := s.runs.CountCompleted(tx, c.ID)
		if err != nil {
			return err
		}
		if n >= maxRuns {
			return apierr.ConversationFullError
		}
		history, err := s.runs.History(tx, c.ID)
		if err != nil {
			return err
		}
		size := 0
		for _, m := range history {
			if size += len(m.Content); size > s.loop.Limits().History {
				return apierr.ConversationFullError
			}
			messages = append(messages, llm.Message{Role: llm.Role(m.Role), Content: json.RawMessage(m.Content)})
		}
		messages = append(messages, user)
		run = &entity.Run{ConversationID: c.ID, Status: entity.RunRunning, Model: s.loop.Model(), IdempotencyKey: key,
			RequestHash: hash[:], StartedAt: now, DeadlineAt: now.Add(s.timeout + 2*finishTimeout)}
		if err := s.runs.Create(tx, run); err != nil {
			return err
		}
		if err := s.runs.AppendMessages(tx, c.ID, rows(run.ID, now, []llm.Message{user})); err != nil {
			return err
		}
		return s.conversations.Touch(tx, c.ID, now)
	})
	return run, messages, err
}

// finish writes the run's end and what it added, all or nothing, even when
// the employee has left.
func (s *Service) finish(ctx context.Context, run *entity.Run, res agent.Result) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	now := now()
	run.FinishedAt, run.ModelCalls = &now, res.ModelCalls
	run.InputTokens, run.OutputTokens = res.Usage.InputTokens, res.Usage.OutputTokens
	run.CacheReadTokens, run.CacheWriteTokens = res.Usage.CacheReadTokens, res.Usage.CacheWriteTokens
	return s.db.Session().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ok, err := s.runs.Finish(tx, run)
		if err != nil {
			return err
		}
		if !ok {
			return errors.Newf("run %d ended after its deadline", run.ID)
		}
		if err := s.runs.AppendMessages(tx, run.ConversationID, rows(run.ID, now, res.Messages)); err != nil {
			return err
		}
		return s.conversations.Touch(tx, run.ConversationID, now)
	})
}

func (s *Service) replay(ctx context.Context, run *entity.Run) (*model.Run, error) {
	stored, err := s.runs.RunMessages(s.db.Session().WithContext(ctx), run.ID)
	if err != nil {
		return nil, err
	}
	messages := make([]llm.Message, 0, len(stored))
	for _, m := range stored {
		messages = append(messages, llm.Message{Role: llm.Role(m.Role), Content: json.RawMessage(m.Content)})
	}
	return view(run, messages)
}

// record writes each tool call to the audit log as soon as it ended, so that
// it is there even if the process ends before the run does.
func (s *Service) record(runID, accountID uint64) func(context.Context, agent.ToolRecord) error {
	return func(ctx context.Context, r agent.ToolRecord) error {
		ctx, cancel := context.WithTimeout(ctx, finishTimeout)
		defer cancel()
		return s.runs.CreateToolCall(s.db.Session().WithContext(ctx), &entity.ToolCall{
			RunID: runID, AccountID: accountID, ToolUseID: r.Call.ID, Tool: clip(r.Call.Name, 128), Input: clip(string(r.Call.Input), 8000),
			Outcome: string(r.Outcome), ErrorCode: clip(r.Code, 64), DurationMs: r.Duration.Milliseconds(), CreatedAt: r.StartedAt.UTC(),
		})
	}
}

// clip makes the model's words fit for a text column of n characters.
func clip(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// outcome is a failed run's status and code. ctx is the request's, without
// the run's time limit.
func outcome(ctx context.Context, err error) (status, code string) {
	switch {
	case errors.Is(err, agent.ErrRecord): // first: a cancel must not hide a gap in the audit log
		return entity.RunFailed, CodeInternal
	case ctx.Err() != nil:
		return entity.RunCanceled, CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return entity.RunFailed, CodeTimeout
	case errors.Is(err, agent.ErrModelCalls):
		return entity.RunFailed, CodeStepLimit
	case errors.Is(err, agent.ErrOutputLimit):
		return entity.RunFailed, CodeOutputLimit
	case errors.Is(err, agent.ErrRefusal):
		return entity.RunFailed, CodeRefused
	case errors.Is(err, agent.ErrModel):
		return entity.RunFailed, CodeModelFailed
	default:
		return entity.RunFailed, CodeInternal
	}
}

func rows(runID uint64, at time.Time, messages []llm.Message) []*entity.Message {
	out := make([]*entity.Message, 0, len(messages))
	for _, m := range messages {
		out = append(out, &entity.Message{RunID: runID, Role: string(m.Role), Content: string(m.Content), CreatedAt: at})
	}
	return out
}

// addSources keeps with the run what its answer rests on.
func addSources(run *entity.Run, earlier, added []llm.Message) error {
	answer, err := llm.Text(added[len(added)-1])
	if err != nil {
		return err
	}
	sources, err := doctool.Sources(earlier, added, answer)
	if err != nil || sources == nil {
		return err
	}
	b, err := json.Marshal(sources)
	if err != nil {
		return errors.WithStack(err)
	}
	text := string(b)
	run.Sources = &text
	return nil
}

// view shows the run; only a completed one has an answer.
func view(run *entity.Run, messages []llm.Message) (*model.Run, error) {
	v := &model.Run{ID: run.ID, Status: run.Status, ErrorCode: run.ErrorCode, LookedUp: run.LookedUp}
	if run.Status == entity.RunCompleted && len(messages) > 0 {
		answer, err := llm.Text(messages[len(messages)-1])
		if err != nil {
			return nil, err
		}
		if run.Sources != nil {
			if err := json.Unmarshal([]byte(*run.Sources), &v.Sources); err != nil {
				return nil, errors.WithStack(err)
			}
		}
		v.Answer = doctool.Number(answer, v.Sources)
	}
	return v, nil
}

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) } // what the columns keep
