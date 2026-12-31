// Package handler serves the ITSM API to the other services.
package handler

import (
	"net/http"

	"aiagentdemo/itsm/internal/model"
	"aiagentdemo/itsm/internal/service/access"
	"aiagentdemo/itsm/internal/service/infra"
	"aiagentdemo/itsm/internal/service/tickets"
	"aiagentdemo/itsm/internal/service/users"
	"aiagentdemo/pkg/itsmapi"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

type itsmController struct {
	token   infra.InternalToken
	users   *users.Service
	tickets *tickets.Service
	access  *access.Service
}

func NewItsmController(token infra.InternalToken, u *users.Service, t *tickets.Service, a *access.Service) *itsmController {
	return &itsmController{token: token, users: u, tickets: t, access: a}
}

func (ctrl *itsmController) Register(rg *gin.RouterGroup) {
	g := rg.Group(itsmapi.PathPrefix, httpx.RequireInternalToken(string(ctrl.token)), requireActingUser(ctrl.users))
	g.GET("/me", httpx.Handle(ctrl.me))
	g.GET("/tickets", httpx.Handle(ctrl.listTickets))
	g.GET("/tickets/:no", httpx.Handle(ctrl.getTicket))
	g.GET("/access-items", httpx.Handle(ctrl.listItems))
	g.GET("/access-requests", httpx.Handle(ctrl.listRequests))
	g.POST("/access-requests", httpx.Handle(ctrl.createRequest))
}

func (ctrl *itsmController) me(c *gin.Context) error {
	httpx.OK(c, model.NewMe(actingUser(c)))
	return nil
}

type listTicketsQuery struct {
	httpx.PageQuery
	Status string `form:"status" binding:"omitempty,oneof=open in_progress resolved closed"`
}

func (ctrl *itsmController) listTickets(c *gin.Context) error {
	var q listTicketsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.tickets.List(c.Request.Context(), actingUser(c), q.Status, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

func (ctrl *itsmController) getTicket(c *gin.Context) error {
	t, err := ctrl.tickets.Get(c.Request.Context(), actingUser(c), c.Param("no"))
	if err != nil {
		return err
	}
	httpx.OK(c, t)
	return nil
}

func (ctrl *itsmController) listItems(c *gin.Context) error {
	items, err := ctrl.access.Items(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, items)
	return nil
}

func (ctrl *itsmController) listRequests(c *gin.Context) error {
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.access.List(c.Request.Context(), actingUser(c), q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

// createRequest answers 201 when the access was given now, 200 when the
// request had already been carried out.
func (ctrl *itsmController) createRequest(c *gin.Context) error {
	key := c.GetHeader(itsmapi.HeaderIdempotencyKey)
	if key == "" || len(key) > itsmapi.MaxIdempotencyKey {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "missing or too long "+itsmapi.HeaderIdempotencyKey)
	}
	var req access.Request
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	r, created, err := ctrl.access.Create(c.Request.Context(), actingUser(c), key, req)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.Status(c, status, r)
	return nil
}
