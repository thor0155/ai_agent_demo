package handler

import (
	"aiagentdemo/agent/internal/service/access"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpx"
)

// requestController shows employees their requests for access. A request is
// made in a conversation, not here.
type requestController struct {
	access   *access.Service
	verifier *authx.Verifier
}

func NewRequestController(s *access.Service, v *authx.Verifier) *requestController {
	return &requestController{access: s, verifier: v}
}

func (ctrl *requestController) Register(rg *gin.RouterGroup) {
	rg.GET(PathPrefix+"/requests", httpx.RequireAuth(ctrl.verifier), httpx.Handle(ctrl.list))
}

func (ctrl *requestController) list(c *gin.Context) error {
	id, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.access.List(c.Request.Context(), id, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}
