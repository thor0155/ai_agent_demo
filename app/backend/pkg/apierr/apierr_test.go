package apierr

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/thor0155/go-framework/httpx"
)

// An unregistered code would reach clients as a 500 Failure. Add each new
// error here.
func TestStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		err  error
		want int
	}{
		{InvalidCredentialsError, http.StatusUnauthorized},
		{ApprovalRequiredError, http.StatusForbidden},
		{InvalidApproverError, http.StatusForbidden},
		{AlreadyGrantedError, http.StatusConflict},
		{AlreadyDecidedError, http.StatusConflict},
		{RequestExpiredError, http.StatusConflict},
		{IdempotencyKeyReusedError, http.StatusConflict},
		{RunInProgressError, http.StatusConflict},
		{ConversationFullError, http.StatusConflict},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		status, _ := httpx.StatusOf(c, tc.err)
		assert.Equal(t, tc.want, status, "%v", tc.err)
	}
}
