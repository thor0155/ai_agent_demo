package handler

import (
	"math"
	"time"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/service/chat"
	"aiagentdemo/pkg/idempotency"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// Every message costs model tokens.
var (
	messageLimit    = httpx.Limit{Max: 10, Window: time.Minute}
	messageDayLimit = httpx.Limit{Max: 200, Window: 24 * time.Hour}
)

type messageController struct {
	chat     *chat.Service
	verifier *authx.Verifier
	limiter  *httpx.RateLimiter
}

func NewMessageController(s *chat.Service, v *authx.Verifier, l *httpx.RateLimiter) *messageController {
	return &messageController{chat: s, verifier: v, limiter: l}
}

func (ctrl *messageController) Register(rg *gin.RouterGroup) {
	g := rg.Group(PathPrefix+"/conversations/:id/messages", limitBody, httpx.RequireAuth(ctrl.verifier))
	g.GET("", httpx.Handle(ctrl.list))
	g.POST("", ctrl.limiter.BySubject("message", messageLimit), ctrl.limiter.BySubject("message-day", messageDayLimit),
		httpx.Handle(ctrl.send))
}

// ids are the account that signed in and the conversation in the path.
func ids(c *gin.Context) (account, conversation uint64, err error) {
	if account, err = httpx.SubjectID(c); err != nil {
		return 0, 0, err
	}
	if conversation, err = httpx.PathUint64(c, "id"); err != nil {
		return 0, 0, err
	}
	if conversation > math.MaxInt64 { // more than the column holds
		return 0, 0, errorx.NotFoundError
	}
	return account, conversation, nil
}

func (ctrl *messageController) list(c *gin.Context) error {
	account, conversation, err := ids(c)
	if err != nil {
		return err
	}
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.chat.List(c.Request.Context(), account, conversation, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type sendMessageRequest struct {
	Text string `json:"text" binding:"required,max=4000"` // chat.MaxText
}

type textEvent struct {
	Text string `json:"text"`
}

type toolEvent struct {
	ID      string `json:"id"`
	Tool    string `json:"tool"`
	Outcome string `json:"outcome,omitempty"`
}

type errorEvent struct {
	Code errorx.ErrorCode `json:"code"`
}

// send streams the answer as server-sent events, the last one with the run.
// What is refused before the run starts is answered as JSON, with its status.
func (ctrl *messageController) send(c *gin.Context) error {
	account, conversation, err := ids(c)
	if err != nil {
		return err
	}
	key, err := idempotency.Key(c)
	if err != nil {
		return err
	}
	var req sendMessageRequest
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s := newEventStream(c.Writer)
	defer s.close()
	run, err := ctrl.chat.Send(c.Request.Context(), account, conversation, key, req.Text, func(e agent.Event) {
		switch e.Type {
		case agent.EventStart:
			s.send("start", struct{}{})
		case agent.EventText:
			s.send("text", textEvent{Text: e.Text})
		case agent.EventToolStart, agent.EventToolEnd:
			s.send(string(e.Type), toolEvent{ID: e.CallID, Tool: e.Tool, Outcome: string(e.Outcome)})
		}
	})
	if err != nil {
		if !s.started() {
			return err
		}
		_, code := httpx.StatusOf(c, err) // logs it
		s.send("error", errorEvent{Code: code})
		return nil
	}
	s.send("done", run)
	return nil
}
