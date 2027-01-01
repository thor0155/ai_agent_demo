// Package rund reads and writes runs, with their messages and tool calls. The
// caller must have checked whose conversation it is
// (conversationd.LockOwned, FindOwned).
package rund

import (
	"time"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

type RunDao interface {
	// FindByKey returns the conversation's run with the idempotency key, or
	// nil when there is none.
	FindByKey(db *gorm.DB, conversationID uint64, key string) (*entity.Run, error)
	// ExpireRunning fails a run that is still running after its deadline: its
	// process is gone.
	ExpireRunning(db *gorm.DB, conversationID uint64, now time.Time, errorCode string) error
	HasRunning(db *gorm.DB, conversationID uint64) (bool, error)
	CountCompleted(db *gorm.DB, conversationID uint64) (int64, error)
	Create(db *gorm.DB, r *entity.Run) error
	// Finish writes how the run ended and reports true, or reports false when
	// it is not running any more.
	Finish(db *gorm.DB, r *entity.Run) (bool, error)

	// AppendMessages numbers the messages after the conversation's last one
	// and inserts them.
	AppendMessages(db *gorm.DB, conversationID uint64, messages []*entity.Message) error
	// History returns the messages of the conversation's completed runs, in
	// order.
	History(db *gorm.DB, conversationID uint64) ([]*entity.Message, error)
	RunMessages(db *gorm.DB, runID uint64) ([]*entity.Message, error)

	// List returns a page of the conversation's runs, the newest first, and
	// how many there are.
	List(db *gorm.DB, conversationID uint64, offset, limit int) ([]*entity.Run, int64, error)
	// Ends returns the first and the last message of each run, in order: the
	// question and, for a completed run, the answer.
	Ends(db *gorm.DB, runIDs []uint64) ([]*entity.Message, error)

	// Questions returns, for each run, what the employee had written in the
	// conversation when the model answered: the run's own message and those of
	// the completed runs before it. They are in order, by run, and the newest
	// limit of each.
	Questions(db *gorm.DB, runIDs []uint64, limit int) ([]*Question, error)

	CreateToolCall(db *gorm.DB, c *entity.ToolCall) error
}

type Question struct {
	ForRun    uint64 // the run asked about
	Role      string
	Content   string
	CreatedAt time.Time
	Total     int // how many there are for the run, without the limit
}

type runDao struct{}

func NewRunDao() RunDao { return &runDao{} }

func (*runDao) FindByKey(db *gorm.DB, conversationID uint64, key string) (*entity.Run, error) {
	var r entity.Run
	res := db.Where("conversation_id = ? AND idempotency_key = ?", conversationID, key).Limit(1).Find(&r)
	if res.Error != nil {
		return nil, errors.WithStack(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &r, nil
}

func (*runDao) ExpireRunning(db *gorm.DB, conversationID uint64, now time.Time, errorCode string) error {
	return errors.WithStack(db.Model(&entity.Run{}).
		Where("conversation_id = ? AND status = ? AND deadline_at < ?", conversationID, entity.RunRunning, now).
		Updates(map[string]any{"status": entity.RunFailed, "error_code": errorCode, "finished_at": now}).Error)
}

func (*runDao) HasRunning(db *gorm.DB, conversationID uint64) (bool, error) {
	n, err := count(db, conversationID, entity.RunRunning)
	return n > 0, err
}

func (*runDao) CountCompleted(db *gorm.DB, conversationID uint64) (int64, error) {
	return count(db, conversationID, entity.RunCompleted)
}

func count(db *gorm.DB, conversationID uint64, status string) (int64, error) {
	var n int64
	err := db.Model(&entity.Run{}).Where("conversation_id = ? AND status = ?", conversationID, status).Count(&n).Error
	return n, errors.WithStack(err)
}

func (*runDao) Create(db *gorm.DB, r *entity.Run) error { return errors.WithStack(db.Create(r).Error) }

func (*runDao) Finish(db *gorm.DB, r *entity.Run) (bool, error) {
	res := db.Model(r).Where("status = ?", entity.RunRunning).
		Select("status", "error_code", "model_calls", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens",
			"sources", "looked_up", "finished_at").
		Updates(r)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*runDao) AppendMessages(db *gorm.DB, conversationID uint64, messages []*entity.Message) error {
	if len(messages) == 0 {
		return nil
	}
	var last int
	if err := db.Model(&entity.Message{}).Where("conversation_id = ?", conversationID).
		Select("COALESCE(MAX(seq), 0)").Scan(&last).Error; err != nil {
		return errors.WithStack(err)
	}
	for i, m := range messages {
		m.ConversationID, m.Seq = conversationID, last+1+i
	}
	return errors.WithStack(db.Create(&messages).Error)
}

func (*runDao) History(db *gorm.DB, conversationID uint64) ([]*entity.Message, error) {
	var list []*entity.Message
	err := db.Where("conversation_id = ? AND run_id IN (?)", conversationID,
		db.Model(&entity.Run{}).Select("id").Where("conversation_id = ? AND status = ?", conversationID, entity.RunCompleted)).
		Order("seq").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*runDao) RunMessages(db *gorm.DB, runID uint64) ([]*entity.Message, error) {
	var list []*entity.Message
	err := db.Where("run_id = ?", runID).Order("seq").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*runDao) List(db *gorm.DB, conversationID uint64, offset, limit int) ([]*entity.Run, int64, error) {
	q := db.Model(&entity.Run{}).Where("conversation_id = ?", conversationID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.Run
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*runDao) Ends(db *gorm.DB, runIDs []uint64) ([]*entity.Message, error) {
	var list []*entity.Message
	err := db.Where(`(run_id, seq) IN (SELECT run_id, MIN(seq) FROM messages WHERE run_id IN ? GROUP BY run_id
		UNION SELECT run_id, MAX(seq) FROM messages WHERE run_id IN ? GROUP BY run_id)`, runIDs, runIDs).
		Order("seq").Find(&list).Error
	return list, errors.WithStack(err)
}

func (*runDao) Questions(db *gorm.DB, runIDs []uint64, limit int) ([]*Question, error) {
	var list []*Question
	err := db.Raw(`SELECT r.id AS for_run, q.role, q.content, q.created_at, q.total
		FROM runs r CROSS JOIN LATERAL (
			SELECT m.seq, m.role, m.content, m.created_at, count(*) OVER () AS total
			FROM runs e JOIN messages m ON m.run_id = e.id
			WHERE e.conversation_id = r.conversation_id AND (e.id = r.id OR e.id < r.id AND e.status = ?)
				AND m.seq = (SELECT min(seq) FROM messages WHERE run_id = e.id)
			ORDER BY m.seq DESC LIMIT ?) q
		WHERE r.id IN ? ORDER BY r.id, q.seq`, entity.RunCompleted, limit, runIDs).Scan(&list).Error
	return list, errors.WithStack(err)
}

func (*runDao) CreateToolCall(db *gorm.DB, c *entity.ToolCall) error {
	return errors.WithStack(db.Create(c).Error)
}
