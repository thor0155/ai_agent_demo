// Package access takes employees' requests for access. ITSM says how risky an
// item is and who the requester's manager is: a low-risk request is carried
// out at once, a high-risk one waits for the manager to decide. Carrying one out is
// tried until ITSM has answered, also after a restart.
package access

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/approvald"
	"aiagentdemo/agent/internal/dao/rund"
	"aiagentdemo/agent/internal/llm"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/model/entity"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/pkg/apierr"

	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
	"go.uber.org/zap"
)

const (
	// maxText is the longest reason or comment, in characters.
	maxText = 500
	// maxMessages is how many of the employee's messages the approver sees.
	maxMessages = 10
	// retryAfter is the wait before the second attempt; it is longer than an
	// attempt takes.
	retryAfter = 30 * time.Second
	// expireAfter is how long a request waits for the manager.
	expireAfter = 7 * 24 * time.Hour
)

// Why a request was not taken (tool.Refusal).
const (
	CodeUnknownItem    = "UnknownItem"
	CodeAlreadyGranted = "AlreadyGranted"
	CodeNoApprover     = "NoApprover"
)

type Service struct {
	db        postgres.DB
	accounts  accountd.AccountDao
	approvals approvald.ApprovalDao
	runs      rund.RunDao
	itsm      *itsm.Client
	log       *zap.Logger
}

func NewService(db postgres.DB, accounts accountd.AccountDao, approvals approvald.ApprovalDao, runs rund.RunDao,
	c *itsm.Client, log *zap.Logger) *Service {
	return &Service{db: db, accounts: accounts, approvals: approvals, runs: runs, itsm: c, log: log.Named("access")}
}

// Request asks for the item in the caller's name. An open request for the
// item is returned instead of making a second one. The error is a
// *tool.Refusal when the request cannot be taken.
func (s *Service) Request(ctx context.Context, caller tool.Caller, itemCode, reason string) (*model.AccessRequest, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || !storable(reason) {
		return nil, tool.InvalidInput("reason must have 1 to 500 characters")
	}
	user := s.itsm.For(caller.ItsmUserID)
	item, err := findItem(ctx, user, itemCode)
	if err != nil {
		return nil, err
	}
	now := now()
	a := &entity.Approval{RunID: caller.RunID, AccountID: caller.AccountID, ItemCode: item.Code, ItemName: item.Name,
		RiskLevel: entity.RiskLow, Reason: reason, Status: entity.ApprovalApproved, IdempotencyKey: "approval-" + rand.Text(),
		Attempts: 1, NextAttemptAt: now.Add(retryAfter), CreatedAt: now}
	db := s.db.Session().WithContext(ctx)
	if item.RiskLevel != entity.RiskLow { // also a level this service does not know
		approver, err := s.approver(ctx, user)
		if err != nil {
			return nil, err
		}
		a.RiskLevel, a.Status, a.Attempts = entity.RiskHigh, entity.ApprovalPending, 0
		expires := now.Add(expireAfter)
		a.ApproverID, a.Approver, a.ExpiresAt = &approver.ID, approver, &expires
	}
	created, err := s.approvals.Create(db, a)
	if err != nil {
		return nil, err
	}
	if !created || a.Status == entity.ApprovalApproved {
		// of any status: an open one may have ended since
		if a, err = s.approvals.Latest(db, caller.AccountID, item.Code); err != nil {
			return nil, err
		}
	}
	if created && a.Status == entity.ApprovalApproved {
		s.execute(ctx, a)
	}
	v := model.NewAccessRequest(a)
	return &v, nil
}

// storable says whether the text fits its column; PostgreSQL stores no NUL.
func storable(s string) bool {
	return utf8.RuneCountInString(s) <= maxText && !strings.ContainsRune(s, 0)
}

// findItem returns the item with the code, which the user must not have yet.
func findItem(ctx context.Context, user *itsm.User, code string) (*itsm.AccessItem, error) {
	items, err := user.AccessItems(ctx)
	if err != nil {
		return nil, err
	}
	granted, err := user.AccessRequests(ctx)
	if err != nil {
		return nil, err
	}
	// ITSM checks it again; here it keeps a manager from deciding on nothing
	for _, g := range granted {
		if g.ItemCode == code && g.Status == itsm.AccessGranted {
			return nil, &tool.Refusal{Code: CodeAlreadyGranted, Message: "the employee has this access already"}
		}
	}
	for _, i := range items {
		if i.Code == code {
			return &i, nil
		}
	}
	return nil, &tool.Refusal{Code: CodeUnknownItem, Message: "no access item has this code; list_access_items has all of them"}
}

// approver is the account of the user's manager.
func (s *Service) approver(ctx context.Context, user *itsm.User) (*entity.Account, error) {
	me, err := user.Me(ctx)
	if err != nil {
		return nil, err
	}
	var approver *entity.Account
	if me.Manager != nil {
		if approver, err = s.accounts.FindByItsmUserID(s.db.Session().WithContext(ctx), me.Manager.ID); err != nil {
			return nil, err
		}
	}
	if approver == nil {
		return nil, &tool.Refusal{Code: CodeNoApprover, Message: "high-risk access needs the approval of a manager, and there is none for this employee"}
	}
	return approver, nil
}

// List returns a page of the account's requests, the newest first, and how
// many there are.
func (s *Service) List(ctx context.Context, accountID uint64, offset, limit int) ([]model.AccessRequest, int64, error) {
	rows, total, err := s.approvals.List(s.db.Session().WithContext(ctx), accountID, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AccessRequest, 0, len(rows)) // empty, never null
	for _, a := range rows {
		out = append(out, model.NewAccessRequest(a))
	}
	return out, total, nil
}

// Approvals returns a page of the requests the account decides on, the newest
// first, and how many there are. An empty status is every status.
func (s *Service) Approvals(ctx context.Context, accountID uint64, status string, offset, limit int) ([]model.Approval, int64, error) {
	rows, total, err := s.approvals.ListForApprover(s.db.Session().WithContext(ctx), accountID, status, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.forApprover(ctx, rows)
	return out, total, err
}

// Decide approves or rejects a request that waits for the account, and carries
// it out when approved. Only the first decision counts: the same one again
// returns the request as it is now, the other one is refused.
func (s *Service) Decide(ctx context.Context, accountID, id uint64, approve bool, comment string) (*model.Approval, error) {
	comment = strings.TrimSpace(comment)
	if !storable(comment) {
		return nil, errorx.InvalidRequestError
	}
	db, now := s.db.Session().WithContext(ctx), now()
	var decided bool
	var err error
	if approve {
		decided, err = s.approvals.Approve(db, accountID, id, comment, now, now.Add(retryAfter))
	} else {
		decided, err = s.approvals.Reject(db, accountID, id, comment, now)
	}
	if err != nil {
		return nil, err
	}
	a, err := s.approvals.FindForApprover(db, accountID, id)
	if err != nil {
		return nil, err
	}
	switch {
	case a == nil: // also when it exists, but is not theirs to decide on
		return nil, errorx.NotFoundError
	case decided && approve:
		s.execute(ctx, a)
	case decided:
	case a.DecidedAt == nil:
		return nil, apierr.RequestExpiredError
	case approve != (a.Status != entity.ApprovalRejected):
		return nil, apierr.AlreadyDecidedError
	}
	out, err := s.forApprover(ctx, []*entity.Approval{a})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// forApprover adds to each request what the employee wrote before it: the
// model asks when the reason is missing, so the last message alone may be no
// more than "yes, go on".
func (s *Service) forApprover(ctx context.Context, rows []*entity.Approval) ([]model.Approval, error) {
	out := make([]model.Approval, 0, len(rows)) // empty, never null
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uint64, 0, len(rows))
	for _, a := range rows {
		ids = append(ids, a.RunID)
	}
	questions, err := s.runs.Questions(s.db.Session().WithContext(ctx), ids, maxMessages)
	if err != nil {
		return nil, err
	}
	messages, total := make(map[uint64][]model.QuotedMessage, len(ids)), make(map[uint64]int, len(ids))
	for _, q := range questions {
		text, err := llm.Text(llm.Message{Role: llm.Role(q.Role), Content: json.RawMessage(q.Content)})
		if err != nil {
			return nil, err
		}
		messages[q.ForRun] = append(messages[q.ForRun], model.QuotedMessage{Text: text, CreatedAt: q.CreatedAt})
		total[q.ForRun] = q.Total
	}
	for _, a := range rows {
		shown := messages[a.RunID]
		out = append(out, model.Approval{AccessRequest: model.NewAccessRequest(a), Requester: a.Account.Email,
			Messages: shown, EarlierMessages: total[a.RunID] - len(shown)})
	}
	return out, nil
}

// execute gives the access in ITSM and writes the end into a. Without a clear
// answer from ITSM a stays approved, and Retry tries again: ITSM knows the
// request by its key and gives the access once.
func (s *Service) execute(ctx context.Context, a *entity.Approval) {
	log := s.log.With(zap.Uint64("approval_id", a.ID), zap.Int("attempt", a.Attempts))
	req := itsm.NewAccess{ItemCode: a.ItemCode, Reason: a.Reason}
	if a.Approver != nil {
		req.ApprovedBy = &a.Approver.ItsmUserID
	}
	status, code := entity.ApprovalExecuted, ""
	if err := s.itsm.For(a.Account.ItsmUserID).RequestAccess(ctx, a.IdempotencyKey, req); err != nil {
		if code = refused(err); code == "" {
			log.Error("access not given yet", zap.Error(err))
			return
		}
		log.Warn("access refused by itsm", zap.String("code", code))
		status = entity.ApprovalFailed
	}
	at := now()
	if err := s.approvals.Finish(s.db.Session().WithContext(ctx), a.ID, status, code, at); err != nil {
		log.Error("end of the request not written", zap.Error(err))
		return
	}
	a.Status, a.ErrorCode, a.FinishedAt = status, code, &at
}

// refused is ITSM's error code when it refused the request for good. A 401 is
// our own fault, and an answer without a code is not from ITSM: both may be
// mended, so they are tried again.
func refused(err error) string {
	r, ok := httpx.AsRefused(err)
	if !ok {
		return ""
	}
	switch r.Status {
	case 400, 403, 404, 409:
		return r.Code
	}
	return ""
}

// Expire ends the requests nobody decided on in time.
func (s *Service) Expire(ctx context.Context) {
	n, err := s.approvals.Expire(s.db.Session().WithContext(ctx), now())
	if err != nil && ctx.Err() == nil {
		s.log.Error("expire requests", zap.Error(err))
	}
	if n > 0 {
		s.log.Info("requests expired", zap.Int64("count", n))
	}
}

// Retry carries out the approved requests that are due.
func (s *Service) Retry(ctx context.Context) {
	for ctx.Err() == nil {
		a, err := s.approvals.ClaimDue(s.db.Session().WithContext(ctx), now(), retryAfter)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Error("claim a request", zap.Error(err))
			}
			return
		}
		if a == nil {
			return
		}
		s.execute(ctx, a)
	}
}

func now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) } // what the columns keep
