package handler

import (
	"strconv"

	"aiagentdemo/itsm/internal/model/entity"
	"aiagentdemo/itsm/internal/service/users"
	"aiagentdemo/pkg/itsmapi"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

const actingUserKey = "itsm.actingUser"

// requireActingUser loads the user the call is made for. It must come after
// httpx.RequireInternalToken: the header alone proves nothing.
func requireActingUser(s *users.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		// a column's BIGINT is signed: 63 bits
		id, err := strconv.ParseUint(c.GetHeader(itsmapi.HeaderActingUser), 10, 63)
		if err != nil {
			httpx.Error(c, errorx.Errorf(errorx.ErrorCodeUnauthorized, "missing or invalid "+itsmapi.HeaderActingUser))
			return
		}
		u, err := s.Acting(c.Request.Context(), id)
		if err != nil {
			httpx.Error(c, err)
			return
		}
		c.Set(actingUserKey, u)
		c.Next()
	}
}

// actingUser is the user requireActingUser loaded.
func actingUser(c *gin.Context) *entity.User {
	return c.MustGet(actingUserKey).(*entity.User)
}
