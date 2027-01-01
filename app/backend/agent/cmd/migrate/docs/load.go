package docs

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"time"

	"aiagentdemo/agent/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

// Load makes the database hold the documents, and no others. It reports how
// many it wrote and deleted. One that has not changed is left alone, with the
// vectors of its sections.
func Load(db *gorm.DB) (written, deleted int, err error) { return load(db, files) }

func load(db *gorm.DB, fsys fs.FS) (written, deleted int, err error) {
	docs, err := readAll(fsys)
	if err != nil {
		return 0, 0, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		// two loads at once: the second waits, then finds the work done
		if err := tx.Exec("LOCK TABLE documents IN EXCLUSIVE MODE").Error; err != nil {
			return errors.WithStack(err)
		}
		var rows []entity.Document
		if err := tx.Find(&rows).Error; err != nil {
			return errors.WithStack(err)
		}
		old := make(map[string]entity.Document, len(rows))
		for _, r := range rows {
			old[r.Slug] = r
		}
		for _, d := range docs {
			hash, err := d.hash()
			if err != nil {
				return err
			}
			o, ok := old[d.Slug]
			delete(old, d.Slug)
			if ok && bytes.Equal(o.ContentHash, hash) {
				continue
			}
			if err := write(tx, o.ID, d, hash); err != nil {
				return err
			}
			written++
		}
		for _, o := range old { // their files are gone
			if err := tx.Delete(&o).Error; err != nil {
				return errors.WithStack(err)
			}
			deleted++
		}
		return nil
	})
	return written, deleted, err
}

// hash covers what parse made of the file, so that a change to parse counts
// too.
func (d document) hash() ([]byte, error) {
	b, err := json.Marshal(d)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	h := sha256.Sum256(b)
	return h[:], nil
}

// write replaces the document with the ID, or adds one when it is 0. Its
// sections are new rows, without vectors.
func write(tx *gorm.DB, id uint64, d document, hash []byte) error {
	row := entity.Document{ID: id, Slug: d.Slug, Title: d.Title, Audience: d.Audience, ContentHash: hash, UpdatedAt: time.Now().UTC()}
	if err := tx.Save(&row).Error; err != nil {
		return errors.WithStack(err)
	}
	if err := tx.Where("document_id = ?", row.ID).Delete(&entity.DocChunk{}).Error; err != nil {
		return errors.WithStack(err)
	}
	chunks := make([]entity.DocChunk, 0, len(d.Sections))
	for i, s := range d.Sections {
		chunks = append(chunks, entity.DocChunk{DocumentID: row.ID, Seq: i + 1, Heading: s.Heading, Content: s.Text})
	}
	return errors.WithStack(tx.Create(&chunks).Error)
}
