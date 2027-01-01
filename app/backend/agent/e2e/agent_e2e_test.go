//go:build e2e

// Package e2e tests the running stack (task backend:up): the image, its
// configuration, the migration, the demo accounts and the HTTP API. AGENT_URL
// (http://localhost:8092) and DEMO_PASSWORD can be overridden.
package e2e

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"aiagentdemo/pkg/idempotency"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/httpx"
)

func client(opts ...httpx.ClientOption) *httpx.Client {
	return httpx.NewClient(baseURL(), 10*time.Second, opts...)
}

func baseURL() string {
	return cmp.Or(os.Getenv("AGENT_URL"), "http://localhost:8092") + "/api/agent/v1"
}

func signIn(t *testing.T, email string, opts ...httpx.ClientOption) *httpx.Client {
	t.Helper()
	return client(append(opts, httpx.WithHeader("Authorization", "Bearer "+accessToken(t, email)))...)
}

func accessToken(t *testing.T, email string) string {
	t.Helper()
	var s struct {
		AccessToken string `json:"access_token"`
	}
	body := map[string]string{"email": email, "password": cmp.Or(os.Getenv("DEMO_PASSWORD"), "demo-password-1")}
	require.NoError(t, client().Do(context.Background(), http.MethodPost, "/auth/login", body, &s))
	return s.AccessToken
}

func TestSignInAndConversations(t *testing.T) {
	ctx := context.Background()
	key := httpx.WithHeader(idempotency.Header, fmt.Sprintf("e2e-%d", time.Now().UnixNano()))
	irene, leo := signIn(t, "irene.lee@example.com", key), signIn(t, "leo.tsai@example.com")

	type conversation struct{ ID uint64 }
	var created conversation
	require.NoError(t, irene.Do(ctx, http.MethodPost, "/conversations", map[string]string{"title": "e2e"}, &created))
	var mine, theirs []conversation
	require.NoError(t, irene.Do(ctx, http.MethodGet, "/conversations", nil, &mine))
	assert.Contains(t, mine, created)
	require.NoError(t, leo.Do(ctx, http.MethodGet, "/conversations?size=100", nil, &theirs))
	assert.NotContains(t, theirs, created)

	require.NoError(t, irene.Do(ctx, http.MethodPost, "/auth/logout", nil, nil))
	refused, ok := httpx.AsRefused(irene.Do(ctx, http.MethodGet, "/conversations", nil, nil))
	require.True(t, ok)
	assert.Equal(t, http.StatusUnauthorized, refused.Status)
}

// The pages are in the image, with the scripts they load.
func TestPages(t *testing.T) {
	for path, contentType := range map[string]string{
		"/": "text/html; charset=utf-8", "/approvals": "text/html; charset=utf-8", "/assets/chat.js": "text/javascript; charset=utf-8",
	} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, cmp.Or(os.Getenv("AGENT_URL"), "http://localhost:8092")+path, nil)
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, res.Body.Close())
		assert.Equal(t, http.StatusOK, res.StatusCode, path)
		assert.Equal(t, contentType, res.Header.Get("Content-Type"), path)
		assert.Contains(t, res.Header.Get("Content-Security-Policy"), "script-src 'self'", path)
	}
}
