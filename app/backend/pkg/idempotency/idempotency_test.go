package idempotency

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/thor0155/go-framework/errorx"
)

func TestKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for key, ok := range map[string]bool{
		"3f1c-~!": true, strings.Repeat("k", MaxKey): true,
		"": false, strings.Repeat("k", MaxKey+1): false, "\xff\xfe": false, "a\x00": false, "鍵": false, "a b": false,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", nil)
		c.Request.Header.Set(Header, key)
		got, err := Key(c)
		if ok {
			assert.NoError(t, err)
			assert.Equal(t, key, got)
		} else {
			assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err), "%q", key)
		}
	}
}
