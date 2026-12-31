// Package handler serves the agent API to the web pages.
package handler

import (
	"net/http"
	"time"

	"aiagentdemo/agent/internal/service/auth"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpx"
)

// PathPrefix is where the API lives.
const PathPrefix = "/api/agent/v1"

var loginIPLimit = httpx.Limit{Max: 30, Window: time.Minute}

type authController struct {
	auth     *auth.Service
	verifier *authx.Verifier
	limiter  *httpx.RateLimiter
}

func NewAuthController(a *auth.Service, v *authx.Verifier, l *httpx.RateLimiter) *authController {
	return &authController{auth: a, verifier: v, limiter: l}
}

func (ctrl *authController) Register(rg *gin.RouterGroup) {
	g := rg.Group(PathPrefix+"/auth", limitBody)
	g.POST("/login", ctrl.limiter.ByIP("login-ip", loginIPLimit), httpx.Handle(ctrl.login))
	g.POST("/logout", httpx.RequireAuth(ctrl.verifier), httpx.Handle(ctrl.logout))
}

type loginRequest struct {
	Email    string `json:"email" binding:"required,max=254,printascii"`
	Password string `json:"password" binding:"required,max=128"`
}

func (ctrl *authController) login(c *gin.Context) error {
	var req loginRequest
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.auth.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		return err
	}
	c.Header("Cache-Control", "no-store")
	httpx.OK(c, s)
	return nil
}

func (ctrl *authController) logout(c *gin.Context) error {
	id, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	if err := ctrl.auth.Logout(c.Request.Context(), id); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}
