//go:build eval

package docs

import (
	"cmp"
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"aiagentdemo/agent/cmd/migrate/docs"
	"aiagentdemo/agent/internal/dao/docd"
	"aiagentdemo/agent/internal/embed"
	"aiagentdemo/agent/internal/testdb"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.yaml.in/yaml/v3"
)

// TestEval measures the search with the real embedding model in Ollama (task
// backend:eval:docs): whether the right section is found, and how alike it is
// compared with what comes up when there is no answer. It picks MinSimilarity.
// EMBEDDING_MODEL measures another model.
func TestEval(t *testing.T) {
	type question struct {
		Ask  string
		As   string
		Want []string
	}
	b, err := os.ReadFile("testdata/questions.yaml")
	require.NoError(t, err)
	var questions []question
	require.NoError(t, yaml.Unmarshal(b, &questions))

	e, err := embed.NewOllama(cmp.Or(os.Getenv("EMBEDDING_MODEL"), "qwen3-embedding:0.6b"))
	require.NoError(t, err)
	db := testdb.Component(t, &env)
	_, _, err = docs.Load(db.Session())
	require.NoError(t, err)
	s := &Service{db: db, docs: docd.NewDocDao(), embedder: e, log: zap.NewNop()}
	start := time.Now()
	n, err := s.index(t.Context())
	require.NoError(t, err)
	t.Logf("%s: %d sections indexed in %s", e.Name(), n, time.Since(start).Round(time.Millisecond))

	first, top, answerable := 0, 0, 0
	var good, bad []float64 // the similarity of the right section, and of the best one without an answer
	var took time.Duration
	for _, q := range questions {
		start := time.Now()
		v, err := e.Query(context.Background(), q.Ask)
		took += time.Since(start)
		require.NoError(t, err)
		found, err := s.docs.Search(db.Session(), e.Name(), v, q.As == "manager", maxPassages)
		require.NoError(t, err)
		name := func(c docd.Chunk) string { return c.Slug + "/" + c.Heading }
		if len(q.Want) == 0 {
			bad = append(bad, found[0].Similarity)
			t.Logf("  none   %.3f %s → %s", found[0].Similarity, q.Ask, name(found[0]))
			continue
		}
		answerable++
		rank := slices.IndexFunc(found, func(c docd.Chunk) bool { return slices.Contains(q.Want, name(c)) })
		if rank < 0 {
			t.Logf("  MISSED %.3f %s → %s", found[0].Similarity, q.Ask, name(found[0]))
			continue
		}
		top++
		if rank == 0 {
			first++
		}
		good = append(good, found[rank].Similarity)
		t.Logf("  rank %d %.3f %s", rank+1, found[rank].Similarity, q.Ask)
	}
	t.Logf("right section first: %d/%d, among the first %d: %d/%d; %s a question", first, answerable, maxPassages, top, answerable,
		(took / time.Duration(len(questions))).Round(time.Millisecond))
	for cut := 0.46; cut < 0.63; cut += 0.02 {
		above := func(list []float64) (n int) {
			for _, f := range list {
				if f >= cut {
					n++
				}
			}
			return n
		}
		t.Logf("at least %.2f: %d/%d right sections stay, %d/%d questions without an answer get one", cut, above(good), answerable, above(bad), len(bad))
	}
}
