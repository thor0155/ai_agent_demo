package handler

import (
	"net/http"
	"strings"

	"aiagentdemo/agent/internal/service/conversations"
	"aiagentdemo/pkg/idempotency"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

type conversationController struct {
	conversations *conversations.Service
	verifier      *authx.Verifier
}

func NewConversationController(s *conversations.Service, v *authx.Verifier) *conversationController {
	return &conversationController{conversations: s, verifier: v}
}

func (ctrl *conversationController) Register(rg *gin.RouterGroup) {
	g := rg.Group(PathPrefix+"/conversations", limitBody, httpx.RequireAuth(ctrl.verifier))
	g.GET("", httpx.Handle(ctrl.list))
	g.POST("", httpx.Handle(ctrl.create))
}

func (ctrl *conversationController) list(c *gin.Context) error {
	id, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.conversations.List(c.Request.Context(), id, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type createConversationRequest struct {
	Title string `json:"title" binding:"required,max=200"`
}

// create answers 201 for a new conversation, 200 when the request had already
// been carried out.
func (ctrl *conversationController) create(c *gin.Context) error {
	id, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	key, err := idempotency.Key(c)
	if err != nil {
		return err
	}
	var req createConversationRequest
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if strings.ContainsRune(req.Title, 0) { // PostgreSQL stores no NUL
		return errorx.InvalidRequestError
	}
	conv, created, err := ctrl.conversations.Create(c.Request.Context(), id, key, req.Title)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.Status(c, status, conv)
	return nil
}
