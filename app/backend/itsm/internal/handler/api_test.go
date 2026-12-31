package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"aiagentdemo/itsm/cmd/migrate/migration"
	"aiagentdemo/itsm/cmd/migrate/seed"
	"aiagentdemo/itsm/internal/dao/accessd"
	"aiagentdemo/itsm/internal/dao/ticketd"
	"aiagentdemo/itsm/internal/dao/userd"
	"aiagentdemo/itsm/internal/handler"
	"aiagentdemo/itsm/internal/model"
	"aiagentdemo/itsm/internal/model/entity"
	"aiagentdemo/itsm/internal/service/access"
	"aiagentdemo/itsm/internal/service/tickets"
	"aiagentdemo/itsm/internal/service/users"
	"aiagentdemo/pkg/itsmapi"

	"github.com/gin-gonic/gin"
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db/postgres"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const token = "test-token"

var env = testenv.Postgres{Init: func(db *gorm.DB) error {
	if err := gormigrate.New(db, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate(); err != nil {
		return err
	}
	_, err := seed.Load(db, false)
	return err
}}

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	code := m.Run()
	env.Stop()
	os.Exit(code)
}

// component is the service's own postgres component on the test database.
func component(t *testing.T) postgres.DB {
	t.Helper()
	u, err := url.Parse(env.DB(t).Dialector.(*gormpostgres.Dialector).DSN)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	password, _ := u.User.Password()
	cfg := &postgres.Config{Active: true, Host: u.Hostname(), Port: port, User: u.User.Username(), Password: password,
		DBName: strings.TrimPrefix(u.Path, "/"), SSLMode: "disable"}
	cfg.ApplyDefaults()
	db := postgres.New(cfg, nil, zap.NewNop())
	require.NoError(t, db.Init())
	t.Cleanup(func() { assert.NoError(t, db.Close(context.Background())) })
	return db
}

// api is the service's HTTP API on the sample data.
type api struct {
	t   *testing.T
	h   http.Handler
	gdb *gorm.DB
}

func newAPI(t *testing.T) *api {
	db := component(t)
	ctrl := handler.NewItsmController(token, users.NewService(db, userd.NewUserDao()),
		tickets.NewService(db, ticketd.NewTicketDao()), access.NewService(db, accessd.NewAccessDao()))
	h := httpserver.NewGinRouter(zap.NewNop(), &httpserver.HttpServerConfig{}, handler.ProvideHttpRouters(ctrl), nil, nil)
	return &api{t: t, h: h, gdb: db.Session()}
}

func (a *api) user(email string) *entity.User {
	var u entity.User
	require.NoError(a.t, a.gdb.Where("email = ?", email).Take(&u).Error)
	return &u
}

type resp struct {
	Status int
	Data   json.RawMessage
	Page   httpx.Page
	Error  struct{ Code string }
}

func into[T any](t *testing.T, r resp) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(r.Data, &v), "%s", r.Data)
	return v
}

func (a *api) send(method, path, body string, headers map[string]string) resp {
	req := httptest.NewRequestWithContext(context.Background(), method, itsmapi.PathPrefix+path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, req)
	r := resp{Status: w.Code}
	assert.NoError(a.t, json.Unmarshal(w.Body.Bytes(), &r), "%s", w.Body)
	return r
}

func as(u *entity.User) map[string]string {
	return map[string]string{httpx.InternalTokenHeader: token, itsmapi.HeaderActingUser: strconv.FormatUint(u.ID, 10)}
}

func (a *api) get(u *entity.User, path string) resp { return a.send("GET", path, "", as(u)) }

func (a *api) request(u *entity.User, key, body string) resp {
	h := as(u)
	h[itsmapi.HeaderIdempotencyKey] = key
	return a.send("POST", "/access-requests", body, h)
}

// stored counts the user's requests with the key.
func (a *api) stored(u *entity.User, key string) int64 {
	var n int64
	require.NoError(a.t, a.gdb.Model(&entity.AccessRequest{}).
		Where("user_id = ? AND idempotency_key = ?", u.ID, key).Count(&n).Error)
	return n
}

func TestCallersMustProveThemselves(t *testing.T) {
	a := newAPI(t)
	for name, tc := range map[string]struct {
		token, user string
		want        int
	}{
		"no token":       {"", "1", http.StatusForbidden},
		"wrong token":    {"nope", "1", http.StatusForbidden},
		"no user":        {token, "", http.StatusUnauthorized},
		"not an ID":      {token, "1 OR 1=1", http.StatusUnauthorized},
		"unknown user":   {token, "999999", http.StatusUnauthorized},
		"ID over BIGINT": {token, "18446744073709551615", http.StatusUnauthorized},
	} {
		r := a.send("GET", "/me", "", map[string]string{httpx.InternalTokenHeader: tc.token, itsmapi.HeaderActingUser: tc.user})
		assert.Equal(t, tc.want, r.Status, name)
	}
}

func TestMe(t *testing.T) {
	a := newAPI(t)
	irene, tina := a.user("irene.lee@example.com"), a.user("tina.lin@example.com")
	me := into[model.Me](t, a.get(irene, "/me"))
	assert.Equal(t, irene.ID, me.ID)
	require.NotNil(t, me.Manager)
	assert.Equal(t, tina.ID, me.Manager.ID)

	assert.Nil(t, into[model.Me](t, a.get(a.user("jason.chen@example.com"), "/me")).Manager)
}

// Every user sees all of their own tickets and nobody else's.
func TestTicketsAreTheUsersOwn(t *testing.T) {
	a := newAPI(t)
	var all []entity.Ticket
	require.NoError(t, a.gdb.Find(&all).Error)
	var everyone []entity.User
	require.NoError(t, a.gdb.Find(&everyone).Error)
	for _, u := range everyone {
		var want, got []string
		for _, tk := range all {
			if tk.RequesterID == u.ID {
				want = append(want, tk.TicketNo)
			}
		}
		r := a.get(&u, "/tickets?size=100")
		for _, tk := range into[[]model.TicketSummary](t, r) {
			got = append(got, tk.TicketNo)
		}
		assert.ElementsMatch(t, want, got, u.Email)
		assert.EqualValues(t, len(want), r.Page.Total)
	}
}

func TestGetTicket(t *testing.T) {
	a := newAPI(t)
	irene := a.user("irene.lee@example.com")
	var mine, other entity.Ticket
	require.NoError(t, a.gdb.Where("requester_id = ?", irene.ID).Take(&mine).Error)
	require.NoError(t, a.gdb.Where("requester_id <> ?", irene.ID).Take(&other).Error)

	got := into[model.Ticket](t, a.get(irene, "/tickets/"+mine.TicketNo))
	assert.Equal(t, mine.Description, got.Description)

	theirs, none := a.get(irene, "/tickets/"+other.TicketNo), a.get(irene, "/tickets/IT-9999")
	assert.Equal(t, http.StatusNotFound, theirs.Status)
	assert.Equal(t, none, theirs, "no telling that it exists")

	// nor for their manager
	assert.Equal(t, http.StatusNotFound, a.get(a.user("tina.lin@example.com"), "/tickets/"+mine.TicketNo).Status)
}

func TestTicketFilterAndPages(t *testing.T) {
	a := newAPI(t)
	irene := a.user("irene.lee@example.com")
	for _, tk := range into[[]model.TicketSummary](t, a.get(irene, "/tickets?status=closed")) {
		assert.Equal(t, "closed", tk.Status)
	}
	assert.Equal(t, http.StatusBadRequest, a.get(irene, "/tickets?status=nope").Status)

	all := into[[]model.TicketSummary](t, a.get(irene, "/tickets"))
	require.GreaterOrEqual(t, len(all), 2)
	second := into[[]model.TicketSummary](t, a.get(irene, "/tickets?size=1&page=2"))
	assert.Equal(t, all[1:2], second)
	assert.JSONEq(t, "[]", string(a.get(irene, "/tickets?page=99").Data), "empty, not null")
}

func TestAccessItems(t *testing.T) {
	a := newAPI(t)
	items := into[[]model.AccessItem](t, a.get(a.user("irene.lee@example.com"), "/access-items"))
	assert.Len(t, items, 10)
}

func TestLowRiskAccessRunsOnce(t *testing.T) {
	a := newAPI(t)
	u := a.user("peggy.yang@example.com")
	const body = `{"item_code":"vpn","reason":"remote work"}`

	first := a.request(u, "low-1", body)
	require.Equal(t, http.StatusCreated, first.Status)
	again := a.request(u, "low-1", body)
	assert.Equal(t, http.StatusOK, again.Status)
	assert.Equal(t, into[model.AccessRequest](t, first), into[model.AccessRequest](t, again), "the first result")
	assert.EqualValues(t, 1, a.stored(u, "low-1"))

	other := a.request(u, "low-1", `{"item_code":"figma-view","reason":"remote work"}`)
	assert.Equal(t, http.StatusConflict, other.Status)
	assert.Equal(t, "IdempotencyKeyReused", other.Error.Code)

	// keys belong to their user
	leo := a.user("leo.tsai@example.com")
	assert.Equal(t, http.StatusCreated, a.request(leo, "low-1", body).Status)

	list := a.get(u, "/access-requests")
	assert.EqualValues(t, 1, list.Page.Total, "their own only")
}

func TestConcurrentRequestsWithOneKeyRunOnce(t *testing.T) {
	a := newAPI(t)
	u := a.user("gary.kuo@example.com")
	const n = 20
	statuses, ids := make([]int, n), make([]uint64, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			r := a.request(u, "race-1", `{"item_code":"vpn","reason":"trip"}`)
			var v model.AccessRequest
			assert.NoError(t, json.Unmarshal(r.Data, &v))
			statuses[i], ids[i] = r.Status, v.ID
		})
	}
	wg.Wait()
	created := 0
	for i := range n {
		if statuses[i] == http.StatusCreated {
			created++
		} else {
			assert.Equal(t, http.StatusOK, statuses[i])
		}
		assert.Equal(t, ids[0], ids[i])
	}
	assert.Equal(t, 1, created)
	assert.EqualValues(t, 1, a.stored(u, "race-1"))
}

// The key keeps one request from running twice; the item keeps two requests
// from giving the same access twice.
func TestAccessIsGivenOnce(t *testing.T) {
	a := newAPI(t)
	u := a.user("cindy.lai@example.com")
	const n = 10
	got := make([]resp, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { got[i] = a.request(u, fmt.Sprintf("once-%d", i), `{"item_code":"bi-dashboard","reason":"x"}`) })
	}
	wg.Wait()
	created := 0
	for _, r := range got {
		if r.Status == http.StatusCreated {
			created++
			continue
		}
		assert.Equal(t, http.StatusConflict, r.Status)
		assert.Equal(t, "AlreadyGranted", r.Error.Code)
	}
	assert.Equal(t, 1, created)
	assert.EqualValues(t, 1, a.get(u, "/access-requests").Page.Total)
	assert.Equal(t, http.StatusCreated, a.request(u, "once-other", `{"item_code":"vpn","reason":"x"}`).Status)
}

func TestHighRiskAccessNeedsTheManager(t *testing.T) {
	a := newAPI(t)
	u, manager, otherManager := a.user("elsa.chiu@example.com"), a.user("susan.chang@example.com"), a.user("tina.lin@example.com")
	body := func(approver uint64) string {
		b, _ := json.Marshal(map[string]any{"item_code": "payroll", "reason": "month end", "approved_by": approver})
		return string(b)
	}

	r := a.request(u, "high-1", `{"item_code":"payroll","reason":"month end"}`)
	assert.Equal(t, http.StatusForbidden, r.Status)
	assert.Equal(t, "ApprovalRequired", r.Error.Code)
	for _, approver := range []uint64{u.ID, otherManager.ID, a.user("jason.chen@example.com").ID, 999999} {
		r := a.request(u, "high-1", body(approver))
		assert.Equal(t, http.StatusForbidden, r.Status)
		assert.Equal(t, "InvalidApprover", r.Error.Code)
	}
	assert.Zero(t, a.stored(u, "high-1"), "a refusal stores nothing")

	r = a.request(u, "high-1", body(manager.ID))
	require.Equal(t, http.StatusCreated, r.Status)
	assert.Equal(t, &manager.ID, into[model.AccessRequest](t, r).ApprovedBy)
}

func TestAccessRequestIsChecked(t *testing.T) {
	a := newAPI(t)
	u := a.user("sean.chou@example.com")
	const ok = `{"item_code":"vpn","reason":"x"}`
	for name, tc := range map[string]struct {
		key, body string
		want      int
	}{
		"no key":       {"", ok, http.StatusBadRequest},
		"long key":     {strings.Repeat("k", itsmapi.MaxIdempotencyKey+1), ok, http.StatusBadRequest},
		"no reason":    {"bad-1", `{"item_code":"vpn"}`, http.StatusBadRequest},
		"not JSON":     {"bad-1", `{`, http.StatusBadRequest},
		"unknown item": {"bad-1", `{"item_code":"nope","reason":"x"}`, http.StatusNotFound},
	} {
		assert.Equal(t, tc.want, a.request(u, tc.key, tc.body).Status, name)
	}
}
