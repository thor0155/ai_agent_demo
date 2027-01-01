// Package access gives users access to systems, once for each idempotency
// key, and to high-risk systems only with their manager's approval.
package access

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"aiagentdemo/itsm/internal/dao/accessd"
	"aiagentdemo/itsm/internal/model"
	"aiagentdemo/itsm/internal/model/entity"
	"aiagentdemo/pkg/apierr"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/utils/slicetool"
)

type Service struct {
	db     postgres.DB
	access accessd.AccessDao
}

func NewService(db postgres.DB, access accessd.AccessDao) *Service {
	return &Service{db: db, access: access}
}

func (s *Service) Items(ctx context.Context) ([]model.AccessItem, error) {
	items, err := s.access.Items(s.db.Session().WithContext(ctx))
	if err != nil {
		return nil, err
	}
	return slicetool.Map(items, model.NewAccessItem), nil
}

func (s *Service) List(ctx context.Context, user *entity.User, offset, limit int) ([]model.AccessRequest, int64, error) {
	list, total, err := s.access.List(s.db.Session().WithContext(ctx), user.ID, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	return slicetool.Map(list, model.NewAccessRequest), total, nil
}

// Request is what a user asks for. ApprovedBy is the manager who approved
// it, which a high-risk item needs.
type Request struct {
	ItemCode   string  `json:"item_code" binding:"required,max=64"`
	Reason     string  `json:"reason" binding:"required,max=500"`
	ApprovedBy *uint64 `json:"approved_by"`
}

func (r Request) hash() ([]byte, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// Create gives the user the access and reports true; the same request with
// the same key again returns the first result and false. Unique constraints
// keep two requests at once from both being stored: on the key, and on the
// item, which a user holds once.
func (s *Service) Create(ctx context.Context, user *entity.User, key string, req Request) (model.AccessRequest, bool, error) {
	var none model.AccessRequest
	db := s.db.Session().WithContext(ctx)
	hash, err := req.hash()
	if err != nil {
		return none, false, err
	}

	// A repeated request gets its first result even if it would be refused
	// today, after a change of manager say.
	if first, err := s.access.FindByKey(db, user.ID, key); err != nil {
		return none, false, err
	} else if first != nil {
		return replay(first, hash)
	}

	item, err := s.access.FindItem(db, req.ItemCode)
	if err != nil {
		return none, false, err
	}
	if item == nil {
		return none, false, errorx.Errorf(errorx.ErrorCodeNotFound, "access item not found")
	}
	if err := checkApproval(user, item, req.ApprovedBy); err != nil {
		return none, false, err
	}

	r := &entity.AccessRequest{UserID: user.ID, ItemID: item.ID, Item: item, Reason: req.Reason,
		Status: entity.AccessGranted, ApprovedBy: req.ApprovedBy, IdempotencyKey: key, RequestHash: hash,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond)} // what the column keeps
	inserted, err := s.access.Insert(db, r)
	if err != nil {
		return none, false, err
	}
	if inserted {
		return model.NewAccessRequest(r), true, nil
	}
	// either another request with the key was stored since the check above, or
	// the user has the item
	first, err := s.access.FindByKey(db, user.ID, key)
	if err != nil {
		return none, false, err
	}
	if first == nil {
		return none, false, apierr.AlreadyGrantedError
	}
	return replay(first, hash)
}

func replay(first *entity.AccessRequest, hash []byte) (model.AccessRequest, bool, error) {
	if !bytes.Equal(first.RequestHash, hash) {
		return model.AccessRequest{}, false, apierr.IdempotencyKeyReusedError
	}
	return model.NewAccessRequest(first), false, nil
}

// checkApproval is the last line of defence: the agent runs the approval, but
// this service does not give high-risk access on its word alone. Anything
// not low risk counts as high.
func checkApproval(user *entity.User, item *entity.AccessItem, approver *uint64) error {
	if approver == nil {
		if item.RiskLevel != entity.RiskLow {
			return apierr.ApprovalRequiredError
		}
		return nil
	}
	if user.ManagerID == nil || *user.ManagerID != *approver {
		return apierr.InvalidApproverError
	}
	return nil
}
