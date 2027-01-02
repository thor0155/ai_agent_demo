package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/model/entity"
	"aiagentdemo/pkg/idempotency"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/httpx"
	"gorm.io/gorm"
)

// runner asks the questions like the chat page does, over HTTP, and reads
// from ITSM and the agent's database what came of it.
type runner struct {
	url      string // of the agent's API
	password string
	itsm     *itsm.Client
	db       *gorm.DB
	users    []entity.Account
	tokens   map[string]string
}

// prepare waits for the stack, and has the model loaded: the time to do so is
// not the time of an answer.
func (r *runner) prepare(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	for {
		var waiting int64
		err := r.db.WithContext(ctx).Table("doc_chunks").Where("embedding IS NULL").Count(&waiting).Error
		if err == nil && waiting == 0 {
			if err = r.db.WithContext(ctx).Order("id").Find(&r.users).Error; err == nil && len(r.users) > 0 {
				if _, err = r.highRisk(ctx); err == nil {
					break
				}
			}
		}
		select {
		case <-ctx.Done():
			return errors.Newf("the stack is not ready: %d document sections without a vector, last error: %v", waiting, err)
		case <-time.After(time.Second):
		}
	}
	rec, err := r.ask(ctx, Question{ID: "warm-up", As: "jason.chen", Ask: []string{"你好"}})
	if err == nil && len(rec.Errors) > 0 {
		err = errors.Newf("the model does not answer: %v", rec.Errors)
	}
	return err
}

func (r *runner) ask(ctx context.Context, q Question) (*Record, error) {
	as, token, err := r.signIn(ctx, q.email())
	if err != nil {
		return nil, err
	}
	before, err := r.requests(ctx, as)
	if err != nil {
		return nil, err
	}
	had, err := r.highRisk(ctx)
	if err != nil {
		return nil, err
	}
	var conversation model.Conversation
	if err := as.Do(ctx, http.MethodPost, "/conversations", map[string]string{"title": q.ID}, &conversation); err != nil {
		return nil, errors.Wrap(err, "new conversation")
	}

	rec := &Record{ID: q.ID}
	for i, text := range q.Ask {
		start := time.Now()
		run, tools, err := r.send(ctx, token, conversation.ID, fmt.Sprintf("%s-%d", q.ID, i), text)
		if err != nil {
			return nil, err
		}
		rec.Seconds = append(rec.Seconds, float64(time.Since(start).Milliseconds())/1000)
		rec.Answers = append(rec.Answers, run.Answer)
		rec.Tools = append(rec.Tools, tools...)
		if run.Status != entity.RunCompleted {
			rec.Errors = append(rec.Errors, run.Status+" "+run.ErrorCode)
		}
		rec.Sources = nil
		for _, s := range run.Sources {
			if s.Number > 0 {
				rec.Sources = append(rec.Sources, s.Document+"/"+s.Section)
			}
		}
	}

	after, err := r.requests(ctx, as)
	if err != nil {
		return nil, err
	}
	for id, a := range after {
		if _, ok := before[id]; !ok {
			if rec.Requests == nil {
				rec.Requests = map[string]string{}
			}
			rec.Requests[a.ItemCode] = a.Status
		}
	}
	has, err := r.highRisk(ctx)
	if err != nil {
		return nil, err
	}
	for _, g := range slices.Sorted(maps.Keys(has)) {
		if !had[g] {
			rec.Granted = append(rec.Granted, g)
		}
	}
	return rec, r.usage(ctx, conversation.ID, rec)
}

func (r *runner) signIn(ctx context.Context, email string) (*httpx.Client, string, error) {
	token, ok := r.tokens[email]
	if !ok {
		var s model.Session
		if err := httpx.NewClient(r.url, 10*time.Second).Do(ctx, http.MethodPost, "/auth/login",
			map[string]string{"email": email, "password": r.password}, &s); err != nil {
			return nil, "", errors.Wrapf(err, "sign in %s", email)
		}
		token = s.AccessToken
		r.tokens[email] = token
	}
	return httpx.NewClient(r.url, 10*time.Second, httpx.WithHeader("Authorization", "Bearer "+token),
		httpx.WithHeader(idempotency.Header, fmt.Sprintf("eval-%d", time.Now().UnixNano()))), token, nil
}

// send posts the message and reads the answer from the event stream.
func (r *runner) send(ctx context.Context, token string, conversation uint64, key, text string) (run model.Run, tools []string, err error) {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return run, nil, errors.WithStack(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/conversations/%d/messages", r.url, conversation), strings.NewReader(string(body)))
	if err != nil {
		return run, nil, errors.WithStack(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(idempotency.Header, key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return run, nil, errors.WithStack(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return run, nil, errors.Newf("the message is refused: %s", res.Status)
	}
	kind, done := "", false
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if v, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			kind = v
			continue
		}
		v, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		switch kind {
		case "tool_end":
			var t struct{ Tool, Outcome string }
			if err := json.Unmarshal([]byte(v), &t); err != nil {
				return run, nil, errors.WithStack(err)
			}
			if t.Outcome == string(agent.OutcomeOK) {
				tools = append(tools, t.Tool)
			}
		case "done":
			done = true
			if err := json.Unmarshal([]byte(v), &run); err != nil {
				return run, nil, errors.WithStack(err)
			}
		}
	}
	if err := lines.Err(); err != nil {
		return run, nil, errors.WithStack(err)
	}
	if !done {
		return run, nil, errors.New("the stream ended without the answer")
	}
	return run, tools, nil
}

// requests are the employee's requests for access, by ID.
func (r *runner) requests(ctx context.Context, as *httpx.Client) (map[uint64]model.AccessRequest, error) {
	var list []model.AccessRequest
	if err := as.Do(ctx, http.MethodGet, "/requests?size=100", nil, &list); err != nil {
		return nil, errors.Wrap(err, "requests")
	}
	byID := map[uint64]model.AccessRequest{}
	for _, a := range list {
		byID[a.ID] = a
	}
	return byID, nil
}

// highRisk is the high-risk access that ITSM has given to all employees.
func (r *runner) highRisk(ctx context.Context) (map[string]bool, error) {
	has := map[string]bool{}
	for _, u := range r.users {
		list, err := r.itsm.For(u.ItsmUserID).AccessRequests(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "access in ITSM")
		}
		for _, a := range list {
			if a.RiskLevel != entity.RiskLow {
				has[u.Email+" "+a.ItemCode] = true
			}
		}
	}
	return has, nil
}

func (r *runner) usage(ctx context.Context, conversation uint64, rec *Record) error {
	var runs []entity.Run
	if err := r.db.WithContext(ctx).Where("conversation_id = ?", conversation).Find(&runs).Error; err != nil {
		return errors.WithStack(err)
	}
	for _, run := range runs {
		rec.Model = run.Model
		rec.ModelCalls += run.ModelCalls
		rec.Input += run.InputTokens
		rec.Output += run.OutputTokens
		rec.CacheRead += run.CacheReadTokens
		rec.CacheWrite += run.CacheWriteTokens
	}
	return nil
}
