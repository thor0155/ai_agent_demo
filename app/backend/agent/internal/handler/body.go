package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// maxBody is the largest request body, in bytes.
const maxBody = 64 << 10

// limitBody stops reading a body at maxBody: field limits are checked only
// once the whole body is decoded in memory. Binding a longer one answers 400.
func limitBody(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	c.Next()
}
