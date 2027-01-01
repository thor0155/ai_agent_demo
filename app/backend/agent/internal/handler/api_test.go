package handler_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"aiagentdemo/agent/internal/agent"
	"aiagentdemo/agent/internal/dao/accountd"
	"aiagentdemo/agent/internal/dao/approvald"
	"aiagentdemo/agent/internal/dao/conversationd"
	"aiagentdemo/agent/internal/dao/rund"
	"aiagentdemo/agent/internal/handler"
	"aiagentdemo/agent/internal/llm/fake"
	"aiagentdemo/agent/internal/model"
	"aiagentdemo/agent/internal/service/access"
	"aiagentdemo/agent/internal/service/auth"
	"aiagentdemo/agent/internal/service/chat"
	"aiagentdemo/agent/internal/service/conversations"
	"aiagentdemo/agent/internal/testdb"
	"aiagentdemo/agent/internal/tool"
	"aiagentdemo/agent/internal/web"
	"aiagentdemo/pkg/idempotency"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpserver"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
)

const (
	password = testdb.Password
	irene    = "irene.lee@example.com"
	leo      = "leo.tsai@example.com"
)

var (
	env      = testenv.Postgres{Image: testdb.Image, Init: testdb.Init}
	redisEnv testenv.Redis
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	code := m.Run()
	env.Stop()
	redisEnv.Stop()
	os.Exit(code)
}

// api is the service's HTTP API on the demo accounts, with a model that
// follows the script given to newAPI. Each has its own Redis
// keys, so the rate limits of one test do not reach another.
type api struct {
	t   *testing.T
	h   http.Handler
	rdb redis.UniversalClient
}

func newAPI(t *testing.T, rateScale int64, model ...fake.Step) *api {
	db, rdb := testdb.Component(t, &env), redisEnv.Client(t)
	client := func() redis.UniversalClient { return rdb }
	pub, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	versions := authx.NewRedisVersionStore(client, t.Name()+":tv:")
	verifier := authx.NewVerifier(pub, "test", "employee", versions)
	limiter := httpx.NewRateLimiter(client, t.Name()+":rl:").Scaled(rateScale)
	a := auth.NewService(db, accountd.NewAccountDao(), authx.NewIssuer(key, "test", "employee", time.Hour), versions, limiter)
	c := conversations.NewService(db, conversationd.NewConversationDao())
	tools, err := tool.NewSet()
	require.NoError(t, err)
	loop := agent.NewLoop(fake.New(model...), tools, agent.DefaultLimits, zap.NewNop())
	m := chat.NewService(db, accountd.NewAccountDao(), conversationd.NewConversationDao(), rund.NewRunDao(), loop, time.Minute, zap.NewNop())
	r := access.NewService(db, accountd.NewAccountDao(), approvald.NewApprovalDao(), rund.NewRunDao(), nil, zap.NewNop())
	h := httpserver.NewGinRouter(zap.NewNop(), &httpserver.HttpServerConfig{}, handler.ProvideHttpRouters(
		handler.NewAuthController(a, verifier, limiter), handler.NewConversationController(c, verifier),
		handler.NewMessageController(m, verifier, limiter),
		handler.NewRequestController(r, verifier), handler.NewApprovalController(r, verifier), web.NewController()), nil, nil)
	return &api{t: t, h: h, rdb: rdb}
}

type resp struct {
	Status int
	Data   json.RawMessage
	Page   httpx.Page
	Error  struct{ Code, Message string }
}

func into[T any](t *testing.T, r resp) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(r.Data, &v), "%s", r.Data)
	return v
}

func (a *api) send(method, path, token, body string) resp {
	return a.sendKey(method, path, token, "", body)
}

// start creates a conversation.
func (a *api) start(token, key, title string) resp {
	b, err := json.Marshal(map[string]any{"title": title, "account_id": 1}) // the account changes nothing
	require.NoError(a.t, err)
	return a.sendKey("POST", "/conversations", token, key, string(b))
}

func (a *api) sendKey(method, path, token, key, body string) resp {
	req := httptest.NewRequestWithContext(context.Background(), method, handler.PathPrefix+path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set(idempotency.Header, key)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, req)
	r := resp{Status: w.Code}
	if w.Body.Len() > 0 {
		assert.NoError(a.t, json.Unmarshal(w.Body.Bytes(), &r), "%s", w.Body)
	}
	return r
}

func (a *api) login(email, password string) resp {
	b, err := json.Marshal(map[string]string{"email": email, "password": password})
	require.NoError(a.t, err)
	return a.send("POST", "/auth/login", "", string(b))
}

func (a *api) token(email string) string {
	r := a.login(email, password)
	require.Equal(a.t, http.StatusOK, r.Status)
	return into[model.Session](a.t, r).AccessToken
}

func TestLogin(t *testing.T) {
	a := newAPI(t, 1)
	r := a.login(" Irene.Lee@Example.com ", password)
	require.Equal(t, http.StatusOK, r.Status)
	s := into[model.Session](t, r)
	assert.NotEmpty(t, s.AccessToken)
	assert.True(t, s.ExpiresAt.After(time.Now()))

	wrong, unknown := a.login(irene, "wrong-password-1"), a.login("nobody@example.com", password)
	assert.Equal(t, http.StatusUnauthorized, wrong.Status)
	assert.Equal(t, "InvalidCredentials", wrong.Error.Code)
	assert.Equal(t, wrong, unknown, "no telling that the account exists")

	assert.Equal(t, http.StatusBadRequest, a.send("POST", "/auth/login", "", `{"email":"x"}`).Status)
}

func TestLoginIsRateLimited(t *testing.T) {
	a := newAPI(t, 1)
	// 25 tries span two one-minute windows at most: one has over 10
	last := 0
	for range 25 {
		if last = a.login(irene, "wrong-password-1").Status; last == http.StatusTooManyRequests {
			break
		}
	}
	assert.Equal(t, http.StatusTooManyRequests, last)
}

func TestSignInIsRequired(t *testing.T) {
	a := newAPI(t, 1)
	good := a.token(irene)
	for name, token := range map[string]string{"none": "", "garbage": "x.y.z", "tampered": good[:len(good)-8] + "AAAAAAAA"} {
		for _, call := range [][2]string{{"GET", "/conversations"}, {"POST", "/conversations"}, {"POST", "/auth/logout"}} {
			assert.Equal(t, http.StatusUnauthorized, a.send(call[0], call[1], token, `{"title":"x"}`).Status, "%s %v", name, call)
		}
	}
}

func TestLogoutRevokesEveryToken(t *testing.T) {
	a := newAPI(t, 1)
	first, second, other := a.token(irene), a.token(irene), a.token(leo)
	require.Equal(t, http.StatusNoContent, a.send("POST", "/auth/logout", first, "").Status)
	for _, token := range []string{first, second} {
		assert.Equal(t, http.StatusUnauthorized, a.send("GET", "/conversations", token, "").Status)
	}
	assert.Equal(t, http.StatusOK, a.send("GET", "/conversations", other, "").Status)
	assert.Equal(t, http.StatusOK, a.send("GET", "/conversations", a.token(irene), "").Status, "may sign in again")
}

func TestLostTokenVersionsMeanSigningInAgain(t *testing.T) {
	a := newAPI(t, 1)
	token := a.token(irene)
	keys, err := a.rdb.Keys(context.Background(), t.Name()+":tv:*").Result()
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	require.NoError(t, a.rdb.Del(context.Background(), keys...).Err())
	assert.Equal(t, http.StatusUnauthorized, a.send("GET", "/conversations", token, "").Status)
}

func TestConversationsAreTheAccountsOwn(t *testing.T) {
	a := newAPI(t, 1)
	mine, theirs := a.token("peggy.yang@example.com"), a.token("hank.wu@example.com")
	assert.JSONEq(t, "[]", string(a.send("GET", "/conversations", mine, "").Data), "empty, not null")

	r := a.start(mine, "own-1", "VPN 連不上")
	require.Equal(t, http.StatusCreated, r.Status)
	first := into[model.Conversation](t, r)
	second := into[model.Conversation](t, a.start(mine, "own-2", "second"))

	list := a.send("GET", "/conversations", mine, "")
	assert.Equal(t, []model.Conversation{second, first}, into[[]model.Conversation](t, list), "the newest first")
	assert.EqualValues(t, 2, list.Page.Total)
	assert.Equal(t, []model.Conversation{first}, into[[]model.Conversation](t, a.send("GET", "/conversations?size=1&page=2", mine, "")))
	assert.EqualValues(t, 0, a.send("GET", "/conversations", theirs, "").Page.Total)

	for _, title := range []string{"", strings.Repeat("字", 201)} {
		assert.Equal(t, http.StatusBadRequest, a.start(mine, "own-3", title).Status)
	}
	assert.Equal(t, http.StatusCreated, a.start(mine, "own-3", strings.Repeat("字", 200)).Status)
}

func TestConversationIsCreatedOnce(t *testing.T) {
	a := newAPI(t, 1)
	gary, sean := a.token("gary.kuo@example.com"), a.token("sean.chou@example.com")
	const n = 10
	got := make([]resp, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { got[i] = a.start(gary, "once-1", "x") })
	}
	wg.Wait()
	created := 0
	for _, r := range got {
		if r.Status == http.StatusCreated {
			created++
		} else {
			assert.Equal(t, http.StatusOK, r.Status)
		}
		assert.Equal(t, into[model.Conversation](t, got[0]), into[model.Conversation](t, r))
	}
	assert.Equal(t, 1, created)
	assert.EqualValues(t, 1, a.send("GET", "/conversations", gary, "").Page.Total)

	other := a.start(gary, "once-1", "y")
	assert.Equal(t, http.StatusConflict, other.Status)
	assert.Equal(t, "IdempotencyKeyReused", other.Error.Code)
	assert.Equal(t, http.StatusCreated, a.start(sean, "once-1", "y").Status, "keys belong to their account")

	for _, key := range []string{"", strings.Repeat("k", idempotency.MaxKey+1)} {
		assert.Equal(t, http.StatusBadRequest, a.start(gary, key, "x").Status)
	}
}

// The manager is susan (4) of brian (16) and elsa.
func TestRequestsAndApprovals(t *testing.T) {
	a := newAPI(t, 1)
	brian, elsa, susan := a.token("brian.tseng@example.com"), a.token("elsa.chiu@example.com"), a.token("susan.chang@example.com")
	id := into[model.Conversation](t, a.start(brian, "requests-1", "x")).ID
	require.NoError(t, env.DB(t).Exec(`WITH r AS (INSERT INTO runs (conversation_id, status, model, idempotency_key, request_hash, started_at, deadline_at, finished_at)
			VALUES (?, 'completed', 'fake', 'x', '', now(), now(), now()) RETURNING id, conversation_id),
			m AS (INSERT INTO messages (conversation_id, run_id, seq, role, content, created_at)
				SELECT conversation_id, id, 1, 'user', '[{"type":"text","text":"give me payroll"}]', now() FROM r)
		INSERT INTO approvals (run_id, account_id, approver_id, item_code, item_name, risk_level, reason, status, idempotency_key, next_attempt_at, created_at, expires_at)
			SELECT id, 16, 4, 'payroll', '薪資系統', 'high', 'month end', 'pending', 'x', now(), now(), now() + interval '1 day' FROM r`, id).Error)

	r := a.send("GET", "/requests", brian, "")
	assert.EqualValues(t, 1, r.Page.Total)
	got := into[[]model.AccessRequest](t, r)[0]
	assert.Equal(t, []string{"payroll", "pending", "susan.chang@example.com"}, []string{got.ItemCode, got.Status, got.Approver})
	assert.JSONEq(t, "[]", string(a.send("GET", "/requests", elsa, "").Data), "empty, not null")
	assert.Equal(t, http.StatusUnauthorized, a.send("GET", "/requests", "", "").Status)

	r = a.send("GET", "/approvals?status=pending", susan, "")
	assert.EqualValues(t, 1, r.Page.Total)
	waiting := into[[]model.Approval](t, r)[0]
	assert.Equal(t, []string{"brian.tseng@example.com", "give me payroll"}, []string{waiting.Requester, waiting.Messages[0].Text})
	assert.EqualValues(t, 0, a.send("GET", "/approvals?status=rejected", susan, "").Page.Total)
	assert.Equal(t, http.StatusBadRequest, a.send("GET", "/approvals?status=x", susan, "").Status)
	assert.JSONEq(t, "[]", string(a.send("GET", "/approvals", brian, "").Data), "asking is not deciding")

	path := fmt.Sprintf("/approvals/%d/", waiting.ID)
	for _, token := range []string{brian, elsa} {
		assert.Equal(t, http.StatusNotFound, a.send("POST", path+"approve", token, `{}`).Status)
	}
	assert.Equal(t, http.StatusUnauthorized, a.send("POST", path+"approve", "", `{}`).Status)
	assert.Equal(t, http.StatusNotFound, a.send("POST", "/approvals/18446744073709551615/approve", susan, `{}`).Status)
	for range 2 {
		r = a.send("POST", path+"reject", susan, `{"comment":"no"}`)
		require.Equal(t, http.StatusOK, r.Status)
		assert.Equal(t, "rejected", into[model.Approval](t, r).Status)
	}
	r = a.send("POST", path+"approve", susan, `{}`)
	assert.Equal(t, http.StatusConflict, r.Status)
	assert.Equal(t, "AlreadyDecided", r.Error.Code)
	assert.Equal(t, "no", into[[]model.AccessRequest](t, a.send("GET", "/requests", brian, ""))[0].Comment, "the requester sees why")
}

func TestBadInputIsRefused(t *testing.T) {
	a := newAPI(t, 1)
	token := a.token("cindy.lai@example.com")
	huge := strings.Repeat("a", 1<<20)
	// read no further than the limit, whatever the client sends
	body := strings.NewReader(`{"email":"x","password":"` + huge + `"}`)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), "POST", handler.PathPrefix+"/auth/login", body))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Greater(t, body.Len(), 1<<19, "most of the body stays unread")

	assert.Equal(t, http.StatusBadRequest, a.start(token, "bad-1", huge).Status)
	assert.Equal(t, http.StatusBadRequest, a.start(token, "bad-1", "a\x00b").Status)
	assert.Equal(t, http.StatusBadRequest, a.login("a\x00b", password).Status)
}
