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
	// CodeAlreadyGranted: the user has the access they request.
	CodeAlreadyGranted errorx.ErrorCode = "AlreadyGranted"
	// CodeIdempotencyKeyReused: the key belongs to a different request.
	CodeIdempotencyKeyReused errorx.ErrorCode = "IdempotencyKeyReused"
	// CodeAlreadyDecided: the request was decided on, and differently.
	CodeAlreadyDecided errorx.ErrorCode = "AlreadyDecided"
	// CodeRequestExpired: nobody decided on the request in time.
	CodeRequestExpired errorx.ErrorCode = "RequestExpired"
	// CodeRunInProgress: the conversation's last message is still being answered.
	CodeRunInProgress errorx.ErrorCode = "RunInProgress"
	// CodeConversationFull: the conversation takes no more messages.
	CodeConversationFull errorx.ErrorCode = "ConversationFull"
)

var (
	InvalidCredentialsError   = errorx.NewCodeError(CodeInvalidCredentials, "wrong email or password")
	ApprovalRequiredError     = errorx.NewCodeError(CodeApprovalRequired, "this access needs the approval of the requester's manager")
	InvalidApproverError      = errorx.NewCodeError(CodeInvalidApprover, "the approver is not the requester's manager")
	AlreadyGrantedError       = errorx.NewCodeError(CodeAlreadyGranted, "the user has this access already")
	IdempotencyKeyReusedError = errorx.NewCodeError(CodeIdempotencyKeyReused, "the idempotency key was used for a different request")
	AlreadyDecidedError       = errorx.NewCodeError(CodeAlreadyDecided, "the request was decided on differently")
	RequestExpiredError       = errorx.NewCodeError(CodeRequestExpired, "the request has expired")
	RunInProgressError        = errorx.NewCodeError(CodeRunInProgress, "the last message is still being answered")
	ConversationFullError     = errorx.NewCodeError(CodeConversationFull, "the conversation is full; start a new one")
)

func init() {
	for code, status := range map[errorx.ErrorCode]int{
		CodeInvalidCredentials:   http.StatusUnauthorized,
		CodeApprovalRequired:     http.StatusForbidden,
		CodeInvalidApprover:      http.StatusForbidden,
		CodeAlreadyGranted:       http.StatusConflict,
		CodeIdempotencyKeyReused: http.StatusConflict,
		CodeAlreadyDecided:       http.StatusConflict,
		CodeRequestExpired:       http.StatusConflict,
		CodeRunInProgress:        http.StatusConflict,
		CodeConversationFull:     http.StatusConflict,
	} {
		httpx.RegisterStatus(code, status)
	}
}
