// Package docd finds passages of the IT documents by their vectors.
package docd

import (
	"strconv"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Chunk is a passage with the title of its document.
type Chunk struct {
	ID      uint64
	Slug    string
	Title   string
	Heading string
	Content string
	// Similarity to what was searched for, at most 1. Only Search sets it.
	Similarity float64
}

type DocDao interface {
	// Search returns the limit chunks most like the vector, the best first. Only
	// chunks with a vector of the model count, and those of documents for
	// managers only when managers is set.
	Search(db *gorm.DB, model string, vector []float32, managers bool, limit int) ([]Chunk, error)
	// Unindexed returns up to limit chunks without a vector of the model.
	Unindexed(db *gorm.DB, model string, limit int) ([]Chunk, error)
	// SetVector writes the chunk's vector; a chunk that is gone is no error.
	SetVector(db *gorm.DB, id uint64, model string, vector []float32) error
}

type docDao struct{}

func NewDocDao() DocDao { return &docDao{} }

const columns = "SELECT c.id, d.slug, d.title, c.heading, c.content"

func (*docDao) Search(db *gorm.DB, model string, vector []float32, managers bool, limit int) ([]Chunk, error) {
	audiences := []string{entity.AudienceAll}
	if managers {
		audiences = append(audiences, entity.AudienceManagers)
	}
	var list []Chunk
	// <=> is the cosine distance
	err := quiet(db).Raw(columns+`, 1 - (c.embedding <=> CAST(? AS vector)) AS similarity
		FROM doc_chunks c JOIN documents d ON d.id = c.document_id
		WHERE c.embedding_model = ? AND d.audience IN ?
		ORDER BY similarity DESC, c.id LIMIT ?`, text(vector), model, audiences, limit).Scan(&list).Error
	return list, errors.WithStack(err)
}

func (*docDao) Unindexed(db *gorm.DB, model string, limit int) ([]Chunk, error) {
	var list []Chunk
	err := db.Raw(columns+` FROM doc_chunks c JOIN documents d ON d.id = c.document_id
		WHERE c.embedding_model IS DISTINCT FROM ? ORDER BY c.id LIMIT ?`, model, limit).Scan(&list).Error
	return list, errors.WithStack(err)
}

func (*docDao) SetVector(db *gorm.DB, id uint64, model string, vector []float32) error {
	return errors.WithStack(quiet(db).Exec("UPDATE doc_chunks SET embedding = CAST(? AS vector), embedding_model = ? WHERE id = ?",
		text(vector), model, id).Error)
}

// quiet keeps statements with a vector, thousands of numbers each, out of the
// log of every statement (the local environment). Errors are still logged.
func quiet(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Error)})
}

// text is the vector as PostgreSQL reads it: [1,2,3].
func text(v []float32) string {
	b := []byte{'['}
	for i, f := range v {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendFloat(b, float64(f), 'g', -1, 32)
	}
	return string(append(b, ']'))
}
