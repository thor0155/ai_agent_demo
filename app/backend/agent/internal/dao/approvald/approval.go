// Package approvald reads and writes requests for access. What it returns
// comes with the requester's and the approver's accounts.
package approvald

import (
	"time"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ApprovalDao interface {
	// Create inserts a and reports true, or reports false when the account has
	// an open request for the item. A concurrent insert of one is waited for.
	Create(db *gorm.DB, a *entity.Approval) (bool, error)
	// Latest returns the account's newest request for the item, or nil when
	// there is none.
	Latest(db *gorm.DB, accountID uint64, itemCode string) (*entity.Approval, error)
	// List returns a page of the account's requests, the newest first, and how
	// many there are.
	List(db *gorm.DB, accountID uint64, offset, limit int) ([]*entity.Approval, int64, error)
	// ListForApprover returns a page of the requests the account decides on, the
	// newest first, and how many there are. An empty status is every status.
	ListForApprover(db *gorm.DB, approverID uint64, status string, offset, limit int) ([]*entity.Approval, int64, error)
	// FindForApprover returns the request when the account decides on it, or
	// nil.
	FindForApprover(db *gorm.DB, approverID, id uint64) (*entity.Approval, error)
	// Approve makes a pending request approved, with its first attempt taken by
	// the caller and the next one due at next. It reports false, and changes
	// nothing, unless the account decides on the request, and it is pending and
	// has not expired at now.
	Approve(db *gorm.DB, approverID, id uint64, comment string, now, next time.Time) (bool, error)
	// Reject is Approve for the other decision.
	Reject(db *gorm.DB, approverID, id uint64, comment string, now time.Time) (bool, error)
	// Expire ends the pending requests that have expired at now.
	Expire(db *gorm.DB, now time.Time) (int64, error)
	// ClaimDue returns the approved request that has waited longest for its
	// next attempt, or nil when none is due at now. The attempt after this one
	// is put off by first, and by twice as long each time, so that no other
	// process takes the request at the same time.
	ClaimDue(db *gorm.DB, now time.Time, first time.Duration) (*entity.Approval, error)
	// Finish writes how an approved request ended. It changes nothing when
	// another attempt has written it.
	Finish(db *gorm.DB, id uint64, status, errorCode string, at time.Time) error
}

type approvalDao struct{}

func NewApprovalDao() ApprovalDao { return &approvalDao{} }

func (*approvalDao) Create(db *gorm.DB, a *entity.Approval) (bool, error) {
	res := db.Omit("Account", "Approver").Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "account_id"}, {Name: "item_code"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "status IN ('pending', 'approved')"}}},
		DoNothing:   true,
	}).Create(a)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*approvalDao) Latest(db *gorm.DB, accountID uint64, itemCode string) (*entity.Approval, error) {
	return one(db.Where("account_id = ? AND item_code = ?", accountID, itemCode).Order("id DESC"))
}

func one(db *gorm.DB) (*entity.Approval, error) {
	var a entity.Approval
	res := db.Preload("Account").Preload("Approver").Limit(1).Find(&a)
	if res.Error != nil {
		return nil, errors.WithStack(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &a, nil
}

func (*approvalDao) List(db *gorm.DB, accountID uint64, offset, limit int) ([]*entity.Approval, int64, error) {
	return page(db.Model(&entity.Approval{}).Where("account_id = ?", accountID), offset, limit)
}

func (*approvalDao) ListForApprover(db *gorm.DB, approverID uint64, status string, offset, limit int) ([]*entity.Approval, int64, error) {
	q := db.Model(&entity.Approval{}).Where("approver_id = ?", approverID)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	return page(q, offset, limit)
}

func (*approvalDao) FindForApprover(db *gorm.DB, approverID, id uint64) (*entity.Approval, error) {
	return one(db.Where("id = ? AND approver_id = ?", id, approverID))
}

func (*approvalDao) Approve(db *gorm.DB, approverID, id uint64, comment string, now, next time.Time) (bool, error) {
	return decide(db, approverID, id, now, map[string]any{"status": entity.ApprovalApproved, "comment": comment, "decided_at": now,
		"attempts": 1, "next_attempt_at": next})
}

func (*approvalDao) Reject(db *gorm.DB, approverID, id uint64, comment string, now time.Time) (bool, error) {
	return decide(db, approverID, id, now, map[string]any{"status": entity.ApprovalRejected, "comment": comment, "decided_at": now,
		"finished_at": now})
}

// decide checks and writes in one statement: of two decisions at once the
// second finds the request no longer pending.
func decide(db *gorm.DB, approverID, id uint64, now time.Time, to map[string]any) (bool, error) {
	res := db.Model(&entity.Approval{}).
		Where("id = ? AND approver_id = ? AND status = ? AND expires_at > ?", id, approverID, entity.ApprovalPending, now).Updates(to)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*approvalDao) Expire(db *gorm.DB, now time.Time) (int64, error) {
	res := db.Model(&entity.Approval{}).Where("status = ? AND expires_at <= ?", entity.ApprovalPending, now).
		Updates(map[string]any{"status": entity.ApprovalExpired, "finished_at": now})
	return res.RowsAffected, errors.WithStack(res.Error)
}

func page(q *gorm.DB, offset, limit int) ([]*entity.Approval, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.Approval
	err := q.Preload("Account").Preload("Approver").Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*approvalDao) ClaimDue(db *gorm.DB, now time.Time, first time.Duration) (*entity.Approval, error) {
	var ids []uint64
	// 2^6: the wait stops growing there
	err := db.Raw(`UPDATE approvals SET attempts = attempts + 1,
			next_attempt_at = CAST(? AS timestamptz) + ? * interval '1 second' * power(2, least(attempts, 6))
		WHERE id = (SELECT id FROM approvals WHERE status = 'approved' AND next_attempt_at <= ?
			ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id`, now, first.Seconds(), now).Scan(&ids).Error
	if err != nil || len(ids) == 0 {
		return nil, errors.WithStack(err)
	}
	return one(db.Where("id = ?", ids[0]))
}

func (*approvalDao) Finish(db *gorm.DB, id uint64, status, errorCode string, at time.Time) error {
	return errors.WithStack(db.Model(&entity.Approval{}).Where("id = ? AND status = ?", id, entity.ApprovalApproved).
		Updates(map[string]any{"status": status, "error_code": errorCode, "finished_at": at}).Error)
}
