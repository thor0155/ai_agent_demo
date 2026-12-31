// Package apierr holds the project's error codes on top of the generic ones in
// go-framework's errorx, and maps each to its HTTP status. Clients branch on
// the code, never on the message.
package apierr

import (
	"net/http"

	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

const (
	// CodeInvalidCredentials: no account has this email and password.
	CodeInvalidCredentials errorx.ErrorCode = "InvalidCredentials"
	// CodeApprovalRequired: the item is high risk and the request names no approver.
	CodeApprovalRequired errorx.ErrorCode = "ApprovalRequired"
	// CodeInvalidApprover: the approver is not the requester's manager.
	CodeInvalidApprover errorx.ErrorCode = "InvalidApprover"
	// CodeIdempotencyKeyReused: the key belongs to a different request.
	CodeIdempotencyKeyReused errorx.ErrorCode = "IdempotencyKeyReused"
)

var (
	InvalidCredentialsError   = errorx.NewCodeError(CodeInvalidCredentials, "wrong email or password")
	ApprovalRequiredError     = errorx.NewCodeError(CodeApprovalRequired, "this access needs the approval of the requester's manager")
	InvalidApproverError      = errorx.NewCodeError(CodeInvalidApprover, "the approver is not the requester's manager")
	IdempotencyKeyReusedError = errorx.NewCodeError(CodeIdempotencyKeyReused, "the idempotency key was used for a different request")
)

func init() {
	for code, status := range map[errorx.ErrorCode]int{
		CodeInvalidCredentials:   http.StatusUnauthorized,
		CodeApprovalRequired:     http.StatusForbidden,
		CodeInvalidApprover:      http.StatusForbidden,
		CodeIdempotencyKeyReused: http.StatusConflict,
	} {
		httpx.RegisterStatus(code, status)
	}
}
