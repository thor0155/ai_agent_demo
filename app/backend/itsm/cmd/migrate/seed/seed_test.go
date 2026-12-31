package seed

import (
	"os"
	"testing"

	"aiagentdemo/itsm/cmd/migrate/migration"
	"aiagentdemo/itsm/internal/model/entity"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/config"
	"github.com/thor0155/go-framework/testenv"
	"gorm.io/gorm"
)

func migrator(db *gorm.DB) *gormigrate.Gormigrate {
	return gormigrate.New(db, gormigrate.DefaultOptions, migration.GetGormMigrations())
}

var env = testenv.Postgres{Init: func(db *gorm.DB) error { return migrator(db).Migrate() }}

func TestMain(m *testing.M) {
	code := m.Run()
	env.Stop()
	os.Exit(code)
}

type snapshot struct {
	Users    []entity.User
	Tickets  []entity.Ticket
	Items    []entity.AccessItem
	Requests []entity.AccessRequest
}

func take(t *testing.T, db *gorm.DB) snapshot {
	var s snapshot
	require.NoError(t, db.Order("id").Find(&s.Users).Error)
	require.NoError(t, db.Order("id").Find(&s.Tickets).Error)
	require.NoError(t, db.Order("id").Find(&s.Items).Error)
	require.NoError(t, db.Order("id").Find(&s.Requests).Error)
	return s
}

func TestLoad(t *testing.T) {
	db := env.DB(t)
	loaded, err := Load(db, true)
	require.NoError(t, err)
	assert.True(t, loaded)
	first := take(t, db)

	assert.Len(t, first.Users, 20)
	assert.Len(t, first.Tickets, 100)
	assert.Len(t, first.Items, 10)
	assert.NotEmpty(t, first.Requests)
	assert.EqualValues(t, 1, first.Users[0].ID)

	roles, perUser := map[string]int{}, map[uint64]int{}
	for _, u := range first.Users {
		roles[u.Role]++
	}
	assert.Equal(t, map[string]int{entity.RoleITAdmin: 1, entity.RoleManager: 4, entity.RoleEmployee: 15}, roles)
	for i, tk := range first.Tickets {
		perUser[tk.RequesterID]++
		assert.False(t, tk.UpdatedAt.Before(tk.CreatedAt), tk.TicketNo)
		if i > 0 {
			assert.True(t, tk.CreatedAt.After(first.Tickets[i-1].CreatedAt), "numbers follow time: %s", tk.TicketNo)
		}
	}
	assert.Len(t, perUser, 20, "everyone has tickets")

	// again: nothing happens, even after a change
	require.NoError(t, db.Exec("UPDATE users SET name = 'changed' WHERE id = 1").Error)
	loaded, err = Load(db, false)
	require.NoError(t, err)
	assert.False(t, loaded)
	assert.Equal(t, "changed", take(t, db).Users[0].Name)

	// reset: the very same data
	loaded, err = Load(db, true)
	require.NoError(t, err)
	assert.True(t, loaded)
	assert.Equal(t, first, take(t, db))
}

func TestResetIsRefusedInProduction(t *testing.T) {
	assert.Error(t, checkReset(true, config.EnvironmentProduction))
	assert.NoError(t, checkReset(false, config.EnvironmentProduction))
	assert.NoError(t, checkReset(true, config.EnvironmentLocal))
}

func TestMigrationRollsBack(t *testing.T) {
	db := env.DB(t)
	m := migrator(db)
	for range migration.GetGormMigrations() {
		require.NoError(t, m.RollbackLast())
	}
	assert.False(t, db.Migrator().HasTable("users"))
	require.NoError(t, m.Migrate())
	assert.True(t, db.Migrator().HasTable("users"))
}

// Access given twice before there was a rule against it: the first stays.
func TestMigrationRevokesDoubleAccess(t *testing.T) {
	db := env.DB(t)
	_, err := Load(db, true)
	require.NoError(t, err)
	m := migrator(db)
	require.NoError(t, m.RollbackLast())
	for _, key := range []string{"twice", "three times"} {
		require.NoError(t, db.Exec(`INSERT INTO access_requests (user_id, item_id, reason, status, approved_by, idempotency_key, request_hash, created_at)
			SELECT user_id, item_id, reason, status, approved_by, ?, '', now() FROM access_requests WHERE id = 1`, key).Error)
	}
	require.NoError(t, m.Migrate())
	var granted []uint64
	require.NoError(t, db.Raw(`SELECT r.id FROM access_requests r JOIN access_requests first USING (user_id, item_id)
		WHERE first.id = 1 AND r.status = 'granted'`).Scan(&granted).Error)
	assert.Equal(t, []uint64{1}, granted)
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM access_requests WHERE status = 'granted'").Scan(&n).Error)
	assert.EqualValues(t, 8, n, "nobody else lost anything")
}
