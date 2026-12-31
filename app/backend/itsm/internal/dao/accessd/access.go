// Package accessd reads the access catalog, and reads and writes access
// requests.
package accessd

import (
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AccessDao interface {
	Items(db *gorm.DB) ([]*entity.AccessItem, error)
	// FindItem returns the item, or nil when there is none with that code.
	FindItem(db *gorm.DB, code string) (*entity.AccessItem, error)
	// FindByKey returns the user's request with the idempotency key and its
	// item, or nil when the key is unused.
	FindByKey(db *gorm.DB, userID uint64, key string) (*entity.AccessRequest, error)
	List(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.AccessRequest, int64, error)
	// Insert adds the request unless the user has one with its idempotency
	// key, and says whether it did. A concurrent insert of the same key is
	// waited for.
	Insert(db *gorm.DB, r *entity.AccessRequest) (bool, error)
}

type accessDao struct{}

func NewAccessDao() AccessDao { return &accessDao{} }

func (*accessDao) Items(db *gorm.DB) ([]*entity.AccessItem, error) {
	var items []*entity.AccessItem
	err := db.Order("id").Find(&items).Error
	return items, errors.WithStack(err)
}

func (*accessDao) FindItem(db *gorm.DB, code string) (*entity.AccessItem, error) {
	var i entity.AccessItem
	err := db.Where("code = ?", code).Take(&i).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &i, nil
}

func (*accessDao) FindByKey(db *gorm.DB, userID uint64, key string) (*entity.AccessRequest, error) {
	var r entity.AccessRequest
	err := db.Preload("Item").Where("user_id = ? AND idempotency_key = ?", userID, key).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &r, nil
}

func (*accessDao) List(db *gorm.DB, userID uint64, offset, limit int) ([]*entity.AccessRequest, int64, error) {
	q := db.Model(&entity.AccessRequest{}).Where("user_id = ?", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, errors.WithStack(err)
	}
	var list []*entity.AccessRequest
	err := q.Preload("Item").Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&list).Error
	return list, total, errors.WithStack(err)
}

func (*accessDao) Insert(db *gorm.DB, r *entity.AccessRequest) (bool, error) {
	res := db.Omit("Item").Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "idempotency_key"}},
		DoNothing: true,
	}).Create(r)
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}
