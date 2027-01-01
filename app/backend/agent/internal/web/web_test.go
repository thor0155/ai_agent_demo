package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func get(t *testing.T, path, etag string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewController().Register(r.Group("/"))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

var (
	links   = regexp.MustCompile(`(?:src|href)="(/[^"]*)"`)
	imports = regexp.MustCompile(`from '\./([^']+)'`)
)

// Every page comes with the files it names, and every script with its imports.
func TestPagesAreComplete(t *testing.T) {
	seen := map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		w := get(t, path, "")
		require.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, csp, w.Header().Get("Content-Security-Policy"), path)
		for _, m := range links.FindAllStringSubmatch(w.Body.String(), -1) {
			visit(m[1])
		}
		for _, m := range imports.FindAllStringSubmatch(w.Body.String(), -1) {
			visit("/assets/" + m[1])
		}
		if strings.HasSuffix(path, ".js") {
			assert.Equal(t, "text/javascript; charset=utf-8", w.Header().Get("Content-Type"), path)
		}
	}
	visit("/")
	visit("/approvals")
	files, err := static.ReadDir("static")
	require.NoError(t, err)
	assert.Len(t, seen, len(files), "no file that nothing uses: %v", seen)
	assert.Equal(t, http.StatusNotFound, get(t, "/assets/nope.js", "").Code)
}

func TestUnchangedFilesAreNotSentAgain(t *testing.T) {
	first := get(t, "/", "")
	assert.Equal(t, "no-cache", first.Header().Get("Cache-Control"))
	again := get(t, "/", first.Header().Get("ETag"))
	assert.Equal(t, http.StatusNotModified, again.Code)
	assert.Empty(t, again.Body.String())
}

// The policy blocks these in the browser; this finds them before that.
func TestPagesKeepTheirPolicy(t *testing.T) {
	files, err := static.ReadDir("static")
	require.NoError(t, err)
	unsafe := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|\sstyle="|\son[a-z]+="|<style|<script>`)
	for _, f := range files {
		b, err := static.ReadFile("static/" + f.Name())
		require.NoError(t, err)
		assert.Empty(t, unsafe.FindString(string(b)), f.Name())
	}
}
