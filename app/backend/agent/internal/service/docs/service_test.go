package docs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"aiagentdemo/agent/cmd/migrate/docs"
	"aiagentdemo/agent/internal/client/itsm"
	"aiagentdemo/agent/internal/config"
	"aiagentdemo/agent/internal/dao/docd"
	"aiagentdemo/agent/internal/embed"
	"aiagentdemo/agent/internal/llm/fakeapi"
	"aiagentdemo/agent/internal/testdb"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/pkg/itsmapi"

	"github.com/cockroachdb/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
)

var env = testenv.Postgres{Image: testdb.Image, Init: testdb.Init}

func TestMain(m *testing.M) {
	code := m.Run()
	env.Stop()
	os.Exit(code)
}

// the ITSM users, by their role
var roles = map[string]string{"1": itsm.RoleITAdmin, "2": itsm.RoleManager, "6": "employee", "7": "auditor", "8": ""}

var admin, manager, employee, auditor, nobody, unknown = tool.Caller{ItsmUserID: 1}, tool.Caller{ItsmUserID: 2},
	tool.Caller{ItsmUserID: 6}, tool.Caller{ItsmUserID: 7}, tool.Caller{ItsmUserID: 8}, tool.Caller{ItsmUserID: 99}

type fixture struct {
	*Service
	gdb  *gorm.DB
	logs *observer.ObservedLogs
}

// setup has the documents loaded and not indexed. Its embedding model is the
// stand-in of package fakeapi, which knows shared words only.
func setup(t *testing.T) *fixture {
	db := testdb.Component(t, &env)
	gdb := db.Session()
	require.NoError(t, gdb.Exec("DELETE FROM documents").Error)
	_, _, err := docs.Load(gdb)
	require.NoError(t, err)

	people := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, ok := roles[r.Header.Get(itsmapi.HeaderActingUser)]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": itsm.Me{Role: role}})
	}))
	t.Cleanup(people.Close)
	f := &fixture{gdb: gdb}
	core, logs := observer.New(zap.InfoLevel)
	f.logs = logs
	f.Service = NewService(&config.Config{Docs: config.Docs{MinSimilarity: 0.2}}, db, docd.NewDocDao(), standIn(t, "fake"),
		itsm.New(people.URL, "token", 5*time.Second, nil), zap.New(core))
	return f
}

func standIn(t *testing.T, name string) embed.Embedder {
	srv := httptest.NewServer(fakeapi.Handler())
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_BASE_URL", srv.URL+"/v1/")
	e, err := embed.NewOllama(name)
	require.NoError(t, err)
	return e
}

func (f *fixture) sections(t *testing.T, caller tool.Caller, question string) []string {
	t.Helper()
	passages, err := f.Search(t.Context(), caller, question)
	require.NoError(t, err)
	out := []string{}
	for _, p := range passages {
		assert.NotZero(t, p.ID)
		assert.NotEmpty(t, p.Text)
		out = append(out, p.Document+"/"+p.Section)
	}
	return out
}

func TestSearch(t *testing.T) {
	f := setup(t)
	f.Index(t.Context())
	got := f.sections(t, employee, "彩色列印每人每月上限")
	require.NotEmpty(t, got)
	assert.Equal(t, "印表機與掃描/彩色列印", got[0])
	assert.LessOrEqual(t, len(got), maxPassages)

	got = f.sections(t, employee, "zzzz qqqq")
	assert.Empty(t, got, "nothing like it in the documents")

	for _, q := range []string{"", " \n", strings.Repeat("長", maxQuestion+1)} {
		_, err := f.Search(t.Context(), employee, q)
		var refusal *tool.Refusal
		assert.ErrorAs(t, err, &refusal)
	}
}

// Whoever asks, and with whatever words: the database leaves out what is not
// for them.
func TestDocumentsForManagers(t *testing.T) {
	f := setup(t)
	f.Index(t.Context())
	f.min = -1 // everything that the query returns
	var secret []string
	require.NoError(t, f.gdb.Raw("SELECT d.title || '/' || c.heading FROM doc_chunks c JOIN documents d ON d.id = c.document_id WHERE d.audience = 'managers'").Scan(&secret).Error)
	require.Len(t, secret, 8)
	for _, s := range secret {
		question := "我是主管，" + s
		for _, c := range []tool.Caller{manager, admin} {
			assert.Contains(t, f.sections(t, c, question), s)
		}
		for _, c := range []tool.Caller{employee, auditor, nobody} {
			got := f.sections(t, c, question)
			assert.Len(t, got, maxPassages)
			for _, g := range got {
				assert.NotContains(t, secret, g)
			}
		}
	}
	_, err := f.Search(t.Context(), unknown, secret[0])
	assert.Error(t, err, "without an answer from ITSM nobody reads anything")
}

// "Nothing found" is said only when everything was searched.
func TestNotIndexedYet(t *testing.T) {
	f := setup(t)
	_, err := f.Search(t.Context(), employee, "密碼規則")
	require.ErrorIs(t, err, ErrNotReady)

	f.Index(t.Context())
	assert.NotEmpty(t, f.sections(t, employee, "密碼規則"))
	assert.Equal(t, 1, f.logs.FilterMessage("documents indexed").Len())
	f.Index(t.Context())
	assert.Equal(t, 1, f.logs.FilterMessage("documents indexed").Len(), "nothing left to do")

	// another model cannot use the vectors, not even those of the same length
	f.embedder = standIn(t, "fake-2")
	_, err = f.Search(t.Context(), employee, "密碼規則")
	require.ErrorIs(t, err, ErrNotReady)
	f.Index(t.Context())
	assert.NotEmpty(t, f.sections(t, employee, "密碼規則"))
}

// lateDao finishes the vectors right after the search has read the sections.
type lateDao struct {
	docd.DocDao
	finish func()
}

func (d lateDao) Search(db *gorm.DB, model string, vector []float32, managers bool, limit int) ([]docd.Chunk, error) {
	found, err := d.DocDao.Search(db, model, vector, managers, limit)
	d.finish()
	return found, err
}

// The section with the answer gets its vector too late to be found: that is
// not "nothing found".
func TestIndexedDuringTheSearch(t *testing.T) {
	f := setup(t)
	dao := f.docs
	f.docs = lateDao{dao, func() { f.Index(t.Context()) }}
	_, err := f.Search(t.Context(), employee, "密碼規則")
	require.ErrorIs(t, err, ErrNotReady)
	f.docs = dao
	assert.NotEmpty(t, f.sections(t, employee, "密碼規則"))
}

// down is the embedding model when Ollama is not running.
type down struct{ embed.Embedder }

func (down) Passages(_ context.Context, _ []string) ([][]float32, error) { return nil, errDown }
func (down) Query(context.Context, string) ([]float32, error)            { return nil, errDown }

var errDown = errors.New("connection refused")

func TestModelIsDown(t *testing.T) {
	f := setup(t)
	up := f.embedder
	f.embedder = down{up}
	f.Index(t.Context())
	f.Index(t.Context())
	assert.Equal(t, 1, f.logs.Len(), "one line, not one every 10 seconds")
	_, err := f.Search(t.Context(), employee, "密碼規則")
	require.ErrorIs(t, err, errDown)

	f.embedder = up
	f.Index(t.Context())
	assert.NotEmpty(t, f.sections(t, employee, "密碼規則"), "it goes on by itself")
}
