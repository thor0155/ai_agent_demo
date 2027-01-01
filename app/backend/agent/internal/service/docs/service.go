// Package docs searches the IT documents for the passages that answer a
// question. What the caller may not read is left out by the query itself, so
// the model never sees it.
package docs

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/config"
	"aiagentdemo/agent/internal/dao/docd"
	"aiagentdemo/agent/internal/embed"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/tool"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/db/postgres"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	// maxPassages is how many a search returns: few, because a model on a CPU
	// reads slowly.
	maxPassages = 3
	// maxQuestion is the longest question, in characters.
	maxQuestion = 500
	// batch is how many chunks are sent to the embedding model at once, and
	// batchTimeout how long it may take, loading the model included.
	batch        = 8
	batchTimeout = 2 * time.Minute
)

// ErrNotReady: nothing was found, but some chunks have no vector yet, so that
// does not mean that the documents lack the answer.
var ErrNotReady = errors.New("the documents are not indexed yet")

type Service struct {
	db       postgres.DB
	docs     docd.DocDao
	embedder embed.Embedder
	itsm     *itsm.Client
	min      float64
	log      *zap.Logger

	failing bool // the last Index failed; only the worker uses it
}

func NewService(cfg *config.Config, db postgres.DB, docs docd.DocDao, e embed.Embedder, c *itsm.Client, log *zap.Logger) *Service {
	return &Service{db: db, docs: docs, embedder: e, itsm: c, min: cfg.Docs.MinSimilarity, log: log.Named("docs")}
}

// Search returns the passages that the caller may read and that are close
// enough to the question, the best first. None means that the documents do
// not hold the answer.
func (s *Service) Search(ctx context.Context, caller tool.Caller, question string) ([]model.Passage, error) {
	question = strings.TrimSpace(question)
	if question == "" || utf8.RuneCountInString(question) > maxQuestion {
		return nil, tool.InvalidInput("the question must have 1 to 500 characters")
	}
	me, err := s.itsm.For(caller.ItsmUserID).Me(ctx)
	if err != nil {
		return nil, err
	}
	managers := me.Role == itsm.RoleManager || me.Role == itsm.RoleITAdmin // no other role, known or not
	vector, err := s.embedder.Query(ctx, question)
	if err != nil {
		return nil, err
	}
	out := []model.Passage{} // empty, never null
	// One snapshot for both queries: a vector written between them would make
	// a section that was not searched look like one that was.
	err = s.db.Session().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		chunks, err := s.docs.Search(tx, s.embedder.Name(), vector, managers, maxPassages)
		if err != nil {
			return err
		}
		for _, c := range chunks {
			if c.Similarity >= s.min {
				out = append(out, model.Passage{ID: c.ID, Document: c.Title, Section: c.Heading, Text: c.Content})
			}
		}
		if len(out) > 0 {
			return nil
		}
		missing, err := s.docs.Unindexed(tx, s.embedder.Name(), 1)
		if err == nil && len(missing) > 0 {
			err = errors.WithStack(ErrNotReady)
		}
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Index computes the vectors that are missing: of new chunks, and of all after
// a change of the embedding model. Two processes at once do the same work
// twice, which does no harm.
func (s *Service) Index(ctx context.Context) {
	n, err := s.index(ctx)
	if n > 0 {
		s.log.Info("documents indexed", zap.Int("chunks", n), zap.String("model", s.embedder.Name()))
	}
	if err != nil && ctx.Err() == nil && !s.failing { // once, not every 10 seconds
		s.log.Warn("documents not indexed, trying on; is Ollama running, with the embedding model? (task ollama:setup)",
			zap.String("model", s.embedder.Name()), zap.Error(err))
	}
	s.failing = err != nil
}

func (s *Service) index(ctx context.Context) (int, error) {
	db, name := s.db.Session().WithContext(ctx), s.embedder.Name()
	for n := 0; ; {
		chunks, err := s.docs.Unindexed(db, name, batch)
		if err != nil || len(chunks) == 0 {
			return n, err
		}
		vectors, err := s.embed(ctx, chunks)
		if err != nil {
			return n, err
		}
		for i, c := range chunks {
			if err := s.docs.SetVector(db, c.ID, name, vectors[i]); err != nil {
				return n, err
			}
			n++
		}
	}
}

func (s *Service) embed(ctx context.Context, chunks []docd.Chunk) ([][]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()
	texts := make([]string, 0, len(chunks))
	for _, c := range chunks {
		// a section alone often does not say what it is about
		texts = append(texts, c.Title+"："+c.Heading+"\n"+c.Content)
	}
	return s.embedder.Passages(ctx, texts)
}
