package handler

import (
	"math"

	"aiagentdemo/agent/internal/service/access"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// approvalController lets managers decide on the requests that wait for them.
// This is the only way to approve one: the agent has no tool for it.
type approvalController struct {
	access   *access.Service
	verifier *authx.Verifier
}

func NewApprovalController(s *access.Service, v *authx.Verifier) *approvalController {
	return &approvalController{access: s, verifier: v}
}

func (ctrl *approvalController) Register(rg *gin.RouterGroup) {
	g := rg.Group(PathPrefix+"/approvals", limitBody, httpx.RequireAuth(ctrl.verifier))
	g.GET("", httpx.Handle(ctrl.list))
	g.POST("/:id/approve", httpx.Handle(ctrl.decide(true)))
	g.POST("/:id/reject", httpx.Handle(ctrl.decide(false)))
}

type listApprovalsQuery struct {
	httpx.PageQuery
	Status string `form:"status" binding:"omitempty,oneof=pending approved executed failed rejected expired"`
}

func (ctrl *approvalController) list(c *gin.Context) error {
	account, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q listApprovalsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.access.Approvals(c.Request.Context(), account, q.Status, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type decideRequest struct {
	Comment string `json:"comment" binding:"max=500"`
}

// decide needs no idempotency key: a request is decided on once, and the same
// decision again returns it as it is.
func (ctrl *approvalController) decide(approve bool) func(*gin.Context) error {
	return func(c *gin.Context) error {
		account, err := httpx.SubjectID(c)
		if err != nil {
			return err
		}
		id, err := httpx.PathUint64(c, "id")
		if err != nil {
			return err
		}
		if id > math.MaxInt64 { // more than the column holds
			return errorx.NotFoundError
		}
		var req decideRequest
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
		a, err := ctrl.access.Decide(c.Request.Context(), account, id, approve, req.Comment)
		if err != nil {
			return err
		}
		httpx.OK(c, a)
		return nil
	}
}
