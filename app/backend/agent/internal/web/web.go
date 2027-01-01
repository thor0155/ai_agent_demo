// Package web serves the two pages: the chat and the approvals. They are
// plain files, built into the binary, and use the API like any other client:
// what they show or hide protects nothing.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"net/http"
	"path"
	"time"

	"github.com/gin-gonic/gin"
)

//go:embed static
var static embed.FS

// csp lets a page load and call only this service. Inline scripts do not run,
// and trusted types make the browser refuse to parse a string as HTML, so the
// words of the model or of an employee stay text.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; require-trusted-types-for 'script'"

// contentTypes are set here because mime.TypeByExtension asks the operating
// system, and Windows may answer text/plain for a script.
var contentTypes = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".svg":  "image/svg+xml",
}

type Controller struct{}

func NewController() *Controller { return &Controller{} }

func (*Controller) Register(rg *gin.RouterGroup) {
	files, err := static.ReadDir("static")
	if err != nil { // built into the binary
		panic(err)
	}
	for _, f := range files {
		route := "/assets/" + f.Name()
		switch f.Name() {
		case "chat.html":
			route = "/"
		case "approvals.html":
			route = "/approvals"
		}
		rg.GET(route, serve(f.Name()))
	}
}

func serve(name string) gin.HandlerFunc {
	content, err := static.ReadFile("static/" + name)
	if err != nil {
		panic(err)
	}
	contentType, ok := contentTypes[path.Ext(name)]
	if !ok {
		panic("no content type for " + name)
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(content))
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("Content-Type", contentType)
		h.Set("Content-Security-Policy", csp)
		// ask every time, so that a page never runs with the script of
		// another version; the answer is a 304 when nothing changed
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", etag)
		http.ServeContent(c.Writer, c.Request, name, time.Time{}, bytes.NewReader(content))
	}
}
