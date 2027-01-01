package docs

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"aiagentdemo/agent/cmd/migrate/migration"
	"aiagentdemo/agent/internal/dao/docd"
	"aiagentdemo/agent/internal/model/entity"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/testenv"
	"gorm.io/gorm"
)

var env = testenv.Postgres{Image: "pgvector/pgvector:pg17", Init: func(db *gorm.DB) error {
	return gormigrate.New(db, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
}}

func TestMain(m *testing.M) {
	code := m.Run()
	env.Stop()
	os.Exit(code)
}

const header = "---\ntitle: T\naudience: all\n---\n"

func TestParse(t *testing.T) {
	d, err := parse(strings.ReplaceAll(header+"## A\none\n\ntwo\n## B\n### b\nthree\n", "\n", "\r\n"))
	require.NoError(t, err)
	assert.Equal(t, document{Title: "T", Audience: "all", Sections: []section{{"A", "one\n\ntwo"}, {"B", "### b\nthree"}}}, d)

	for name, text := range map[string]string{
		"no header":           "## A\none",
		"no title":            "---\naudience: all\n---\n## A\none",
		"no audience":         "---\ntitle: T\n---\n## A\none",
		"unknown audience":    "---\ntitle: T\naudience: manager\n---\n## A\none",
		"misspelled field":    "---\ntitle: T\naudience: all\naudiense: managers\n---\n## A\none",
		"no section":          header + "one",
		"text before the 1st": header + "one\n## A\ntwo",
		"empty section":       header + "## A\n## B\ntwo",
		"same heading twice":  header + "## A\none\n## A\ntwo",
		"too long":            header + "## A\n" + strings.Repeat("長", maxSection+1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parse(text)
			assert.Error(t, err)
		})
	}
}

func TestLoad(t *testing.T) {
	db := env.DB(t)
	written, deleted, err := Load(db)
	require.NoError(t, err)
	assert.Equal(t, 12, written)
	assert.Zero(t, deleted)
	var managers []string
	require.NoError(t, db.Model(&entity.Document{}).Where("audience = ?", entity.AudienceManagers).Order("slug").Pluck("slug", &managers).Error)
	assert.Equal(t, []string{"approval-guide", "offboarding"}, managers)
}

// Only what changed is written, so that only that needs new vectors.
func TestLoadAgain(t *testing.T) {
	db, dao := env.DB(t), docd.NewDocDao()
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	fsys := fstest.MapFS{"data/a.md": file(header + "## A\none"), "data/b.md": file(header + "## B\ntwo"), "data/c.md": file(header + "## C\nthree")}
	_, _, err := load(db, fsys)
	require.NoError(t, err)
	chunks, err := dao.Unindexed(db, "m", 10)
	require.NoError(t, err)
	require.Len(t, chunks, 3)
	for _, c := range chunks {
		require.NoError(t, dao.SetVector(db, c.ID, "m", []float32{1, 2}))
	}

	written, deleted, err := load(db, fsys)
	require.NoError(t, err)
	assert.Zero(t, written+deleted)

	fsys["data/b.md"] = file(strings.Replace(header, "all", "managers", 1) + "## B\ntwo")
	delete(fsys, "data/c.md")
	written, deleted, err = load(db, fsys)
	require.NoError(t, err)
	assert.Equal(t, 1, written)
	assert.Equal(t, 1, deleted)
	chunks, err = dao.Unindexed(db, "m", 10)
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	assert.Equal(t, "b", chunks[0].Slug)
	var n int64
	require.NoError(t, db.Model(&entity.DocChunk{}).Count(&n).Error)
	assert.EqualValues(t, 2, n)
	found, err := dao.Search(db, "m", []float32{1, 2}, false, 10)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "a", found[0].Slug)

	// a file that cannot be read changes nothing
	fsys["data/a.md"] = file("x")
	_, _, err = load(db, fsys)
	require.ErrorContains(t, err, "a.md")
	require.NoError(t, db.Model(&entity.Document{}).Count(&n).Error)
	assert.EqualValues(t, 2, n)
}
