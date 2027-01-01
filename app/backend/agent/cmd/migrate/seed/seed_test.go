package seed

import (
	"os"
	"testing"
	"time"

	"aiagentdemo/agent/cmd/migrate/migration"
	"aiagentdemo/agent/internal/model/entity"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/security"
	"github.com/thor0155/go-framework/testenv"
	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
)

const password = "test-password-1"

func migrator(db *gorm.DB) *gormigrate.Gormigrate {
	return gormigrate.New(db, gormigrate.DefaultOptions, migration.GetGormMigrations())
}

var env = testenv.Postgres{Image: "pgvector/pgvector:pg17", Init: func(db *gorm.DB) error { return migrator(db).Migrate() }}

func TestMain(m *testing.M) {
	code := m.Run()
	env.Stop()
	os.Exit(code)
}

// ITSM numbers its users in the order of its file: an account with another
// user's ID would sign its owner in as that user.
func TestAccountsAreTheItsmUsers(t *testing.T) {
	b, err := os.ReadFile("../../../../itsm/cmd/migrate/seed/data/users.yaml")
	require.NoError(t, err)
	var users []struct{ Email string }
	require.NoError(t, yaml.Unmarshal(b, &users))
	var want []accountRow
	for i, u := range users {
		want = append(want, accountRow{ItsmUserID: uint64(i + 1), Email: u.Email})
	}
	got, err := readAccounts()
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestLoad(t *testing.T) {
	db := env.DB(t)
	_, err := Load(db, "", false)
	require.Error(t, err, "no password")

	loaded, err := Load(db, password, false)
	require.NoError(t, err)
	assert.True(t, loaded)
	var accounts []entity.Account
	require.NoError(t, db.Order("id").Find(&accounts).Error)
	require.Len(t, accounts, 20)
	assert.NotEqual(t, accounts[0].PasswordHash, accounts[1].PasswordHash)
	ok, err := security.VerifyPassword(accounts[0].PasswordHash, password)
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, db.Exec("INSERT INTO conversations (account_id, title, idempotency_key, created_at, updated_at) VALUES (1, 'x', 'k', now(), now())").Error)
	loaded, err = Load(db, password, false)
	require.NoError(t, err)
	assert.False(t, loaded)

	loaded, err = Load(db, password, true)
	require.NoError(t, err)
	assert.True(t, loaded)
	var after entity.Account
	require.NoError(t, db.Take(&after, accounts[0].ID).Error)
	assert.InDelta(t, time.Now().Unix(), after.TokenVersion, 60, "starts above what Redis may still hold")
	var n int64
	require.NoError(t, db.Model(&entity.Conversation{}).Count(&n).Error)
	assert.Zero(t, n)
}

func TestResetIsRefusedInProduction(t *testing.T) {
	assert.Error(t, checkReset(true, config.EnvironmentProduction))
	assert.NoError(t, checkReset(false, config.EnvironmentProduction))
	assert.NoError(t, checkReset(true, config.EnvironmentLocal))
}

func TestOneRunAtATime(t *testing.T) {
	db := env.DB(t)
	_, err := Load(db, password, true)
	require.NoError(t, err)
	require.NoError(t, db.Exec("INSERT INTO conversations (account_id, title, idempotency_key, created_at, updated_at) VALUES (1, 'x', 'k', now(), now())").Error)
	const start = "INSERT INTO runs (conversation_id, status, model, idempotency_key, request_hash, started_at, deadline_at) VALUES (1, 'running', 'm', ?, '', now(), now())"
	require.NoError(t, db.Exec(start, "a").Error)
	assert.ErrorContains(t, db.Exec(start, "b").Error, "uq_runs_running")
	require.NoError(t, db.Exec("UPDATE runs SET status = 'completed', finished_at = now()").Error)
	assert.NoError(t, db.Exec(start, "b").Error)
}

func TestMigrationRollsBack(t *testing.T) {
	db := env.DB(t)
	m := migrator(db)
	for range migration.GetGormMigrations() {
		require.NoError(t, m.RollbackLast())
	}
	assert.False(t, db.Migrator().HasTable("accounts"))
	require.NoError(t, m.Migrate())
	assert.True(t, db.Migrator().HasTable("accounts"))
}

// Requests in every state survive a rollback and the upgrade after it.
func TestDecisionsSurviveARollback(t *testing.T) {
	db := env.DB(t)
	_, err := Load(db, password, true)
	require.NoError(t, err)
	require.NoError(t, db.Exec("INSERT INTO conversations (account_id, title, idempotency_key, created_at, updated_at) VALUES (6, 'x', 'k', now(), now())").Error)
	require.NoError(t, db.Exec("INSERT INTO runs (conversation_id, status, model, idempotency_key, request_hash, started_at, deadline_at, finished_at) VALUES (1, 'completed', 'm', 'k', '', now(), now(), now())").Error)
	require.NoError(t, db.Exec(`INSERT INTO approvals (run_id, account_id, approver_id, item_code, item_name, risk_level, reason, status, error_code,
			idempotency_key, next_attempt_at, created_at, expires_at, decided_at, finished_at)
		SELECT 1, 6, 2, s, s, 'high', 'x', s, CASE WHEN s = 'failed' THEN 'InvalidApprover' ELSE '' END, s, now(), now(), now() + interval '7 days',
			CASE WHEN s NOT IN ('pending', 'expired') THEN now() END, CASE WHEN s NOT IN ('pending', 'approved') THEN now() END
		FROM unnest(ARRAY['pending', 'approved', 'executed', 'failed', 'rejected', 'expired']) s`).Error)
	require.NoError(t, db.Exec(`INSERT INTO approvals (run_id, account_id, item_code, item_name, risk_level, reason, status, idempotency_key, next_attempt_at, created_at, finished_at)
		VALUES (1, 6, 'low', 'low', 'low', 'x', 'executed', 'low', now(), now(), now())`).Error)
	state := func() []entity.Approval {
		var list []entity.Approval
		require.NoError(t, db.Order("id").Find(&list).Error)
		return list
	}
	before := state()
	require.Len(t, before, 7)
	m := migrator(db)
	require.NoError(t, m.RollbackTo("202701020000"))
	assert.False(t, db.Migrator().HasColumn(&entity.Approval{}, "decided_at"))
	require.NoError(t, m.Migrate())
	assert.Equal(t, before, state())
}
