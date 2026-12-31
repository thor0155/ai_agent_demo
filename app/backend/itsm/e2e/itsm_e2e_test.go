//go:build e2e

// Package e2e tests the running stack (task backend:up): the image, its
// configuration, the migration, the sample data and the HTTP API. ITSM_URL
// (http://localhost:8091) and SECRETS_DIR (<repo>/.secrets) can be overridden.
package e2e

import (
	"cmp"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aiagentdemo/pkg/itsmapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/httpx"
	"github.com/thor0155/go-framework/security"
)

// The sample data's IDs are fixed (cmd/migrate/seed).
const (
	irene = "6"
	leo   = "9"
)

func client(t *testing.T, user string, opts ...httpx.ClientOption) *httpx.Client {
	t.Helper()
	dir := cmp.Or(os.Getenv("SECRETS_DIR"), "../../../../.secrets")
	token, err := security.ReadSecretFile(filepath.Join(dir, "internal.token"))
	require.NoError(t, err)
	opts = append(opts, httpx.WithInternalToken(token), httpx.WithHeader(itsmapi.HeaderActingUser, user))
	return httpx.NewClient(cmp.Or(os.Getenv("ITSM_URL"), "http://localhost:8091")+itsmapi.PathPrefix, 10*time.Second, opts...)
}

func TestUsersSeeTheirOwnTickets(t *testing.T) {
	ctx := context.Background()
	var me struct{ Email string }
	require.NoError(t, client(t, irene).Do(ctx, http.MethodGet, "/me", nil, &me))
	assert.Equal(t, "irene.lee@example.com", me.Email)

	var tickets []struct {
		TicketNo string `json:"ticket_no"`
	}
	require.NoError(t, client(t, irene).Do(ctx, http.MethodGet, "/tickets", nil, &tickets))
	require.NotEmpty(t, tickets)
	path := "/tickets/" + tickets[0].TicketNo
	require.NoError(t, client(t, irene).Do(ctx, http.MethodGet, path, nil, nil))

	refused, ok := httpx.AsRefused(client(t, leo).Do(ctx, http.MethodGet, path, nil, nil))
	require.True(t, ok)
	assert.Equal(t, http.StatusNotFound, refused.Status)
}

// The key stays the same from run to run: the access can be given only once.
func TestAccessRequestRunsOnce(t *testing.T) {
	ctx := context.Background()
	c := client(t, irene, httpx.WithHeader(itsmapi.HeaderIdempotencyKey, "e2e-bi"))
	body := map[string]any{"item_code": "bi-dashboard", "reason": "e2e"}
	var first, again struct{ ID uint64 }
	require.NoError(t, c.Do(ctx, http.MethodPost, "/access-requests", body, &first))
	require.NoError(t, c.Do(ctx, http.MethodPost, "/access-requests", body, &again))
	assert.NotZero(t, first.ID)
	assert.Equal(t, first.ID, again.ID)

	refused, ok := httpx.AsRefused(client(t, irene, httpx.WithHeader(itsmapi.HeaderIdempotencyKey, "e2e-high")).
		Do(ctx, http.MethodPost, "/access-requests", map[string]any{"item_code": "aws-admin", "reason": "e2e"}, nil))
	require.True(t, ok)
	assert.Equal(t, "ApprovalRequired", refused.Code)
}
