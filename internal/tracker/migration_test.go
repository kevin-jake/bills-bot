package tracker_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// openAtVersion3 returns a database as it stood before the cleanup, with its path to the
// migrations. Every figure put in it below is made up.
func openAtVersion3(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	goose.SetLogger(goose.NopLogger())
	db, err := storage.Open(filepath.Join(t.TempDir(), "bills.db"))
	require.NoError(t, err)
	dir, err := storage.FindMigrationsDir()
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, goose.SetDialect("sqlite3"))
	require.NoError(t, goose.UpTo(sqlDB, dir, 3))
	return db, dir
}

func TestCleanupMigration(t *testing.T) {
	db, dir := openAtVersion3(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		require.NoError(t, db.Exec(sql, args...).Error)
	}
	// Cycles 1 to 4 are open; 5 was closed long ago, 6 has no Payables and 7 is
	// the September that goes.
	exec(`INSERT INTO cycles (id, month, opened_at, closed_at) VALUES
		(1, '2026-10', '2026-10-01 00:00:00', NULL), (2, '2026-11', '2026-11-01 00:00:00', NULL),
		(3, '2026-12', '2026-12-01 00:00:00', NULL), (4, '2027-01', '2027-01-01 00:00:00', NULL),
		(5, '2026-07', '2026-07-01 00:00:00', '2026-07-20 00:00:00'), (6, '2026-08', '2026-08-01 00:00:00', NULL),
		(7, '2026-09', '2026-09-01 00:00:00', NULL)`)
	payable := func(id, cycle int, bill string, amount any, status string) {
		t.Helper()
		exec(`INSERT INTO payables (id, cycle_id, bill_id, amount_cents, status, channel)
			SELECT ?, ?, id, ?, ?, channel FROM bills WHERE name = ?`, id, cycle, amount, status, bill)
	}
	payable(10, 1, "Bahay", 1000, "paid")
	payable(11, 1, "GCash funds", 500, "due")        // has an amount: kept, and off the Board
	payable(12, 1, "BPI Investment", 700, "paid")    // paid: kept
	payable(13, 1, "BPI Wealth Builder", nil, "due") // goes
	payable(20, 2, "BDO Home Loan", 2000, "funded")  // becomes Paid
	payable(21, 2, "Batelec", nil, "due")            // goes, and has an event
	payable(22, 2, "Water", 300, "paid")
	payable(30, 3, "BDO Home Loan", 2000, "due") // another month's loan is left alone
	payable(31, 3, "Internet PLDT", nil, "due")  // goes
	payable(32, 3, "Water", 0, "due")            // zero is an amount: kept
	payable(33, 3, "Batelec", 900, "due")        // becomes Paid
	payable(40, 4, "Batelec", nil, "due")        // 2027: kept
	payable(41, 4, "GCash funds", nil, "due")    // goes, whatever the month
	payable(42, 4, "Bahay", nil, "due")          // not a utility: kept
	payable(50, 5, "Water", 300, "paid")
	payable(70, 7, "Water", 300, "paid") // September goes, Paid or not
	payable(71, 7, "Bahay", nil, "due")
	exec(`INSERT INTO transfers (cycle_id, channel, sent_cents, sent_at, sent_by)
		VALUES (2, 'sheena_bdo', 2000, '2026-11-10 00:00:00', 111),
		(7, 'sheena_bdo', 300, '2026-09-10 00:00:00', 111)`)
	exec(`INSERT INTO events (id, occurred_at, actor_telegram_id, actor_name, action, cycle_id, bill_id, payable_id)
		SELECT 1, '2026-11-02 00:00:00', 111, 'Kevin', 'payable.undo', 2, bill_id, id FROM payables WHERE id = 21
		UNION ALL SELECT 2, '2026-09-02 00:00:00', 111, 'Kevin', 'payable.mark_paid', 7, bill_id, id FROM payables WHERE id = 70`)

	require.NoError(t, storage.Migrate(db, dir))

	var ids []int
	require.NoError(t, db.Raw("SELECT id FROM payables ORDER BY id").Scan(&ids).Error)
	assert.Equal(t, []int{10, 11, 12, 20, 22, 30, 32, 33, 40, 42, 50}, ids)

	var orphan storage.Event
	require.NoError(t, db.First(&orphan, 1).Error)
	assert.Nil(t, orphan.PayableID, "the event lets go of the deleted payable")
	assert.NotNil(t, orphan.BillID, "and still says which bill it was about")

	var september storage.Event
	require.NoError(t, db.First(&september, 2).Error)
	assert.Nil(t, september.PayableID)
	assert.Nil(t, september.CycleID)
	var transfers []int
	require.NoError(t, db.Raw("SELECT cycle_id FROM transfers").Scan(&transfers).Error)
	assert.Equal(t, []int{2}, transfers)

	var archived []string
	require.NoError(t, db.Raw("SELECT name FROM bills WHERE archived_at IS NOT NULL ORDER BY id").Scan(&archived).Error)
	assert.Equal(t, []string{"BPI Investment", "BPI Wealth Builder", "GCash funds"}, archived)

	var open []string
	require.NoError(t, db.Raw("SELECT month FROM cycles WHERE closed_at IS NULL ORDER BY month").Scan(&open).Error)
	assert.Equal(t, []string{"2026-08", "2026-12", "2027-01"}, open)
	old, err := storage.FindCycle(db, 5)
	require.NoError(t, err)
	assert.Equal(t, "2026-07-20", old.ClosedAt.Format(time.DateOnly), "a closed month keeps its date")

	tr := tracker.New(db)
	loan, snap, err := tr.Payable(20)
	require.NoError(t, err)
	assert.True(t, loan.Paid())
	assert.False(t, loan.AutoPaid())
	assert.Nil(t, loan.PaidBy)
	assert.Nil(t, loan.PaidAt)
	assert.True(t, snap.Cycle.Closed())

	batelec, _, err := tr.Payable(33)
	require.NoError(t, err)
	assert.True(t, batelec.Paid())
	assert.Nil(t, batelec.PaidBy)

	var event storage.Event
	require.NoError(t, db.Where("payable_id = 20").First(&event).Error)
	assert.Equal(t, "payable.mark_paid", event.Action)
	assert.Equal(t, tracker.System, tracker.Actor{ID: event.ActorID, Name: event.ActorName})
	assert.Equal(t, `{"amount_cents":2000,"status":"funded","paid_by":null,"paid_at":null}`, *event.BeforeJSON)
	assert.Equal(t, `{"amount_cents":2000,"status":"paid","paid_by":null,"paid_at":null}`, *event.AfterJSON)

	change, err := undo(t, tr, kevin, 20)
	require.NoError(t, err)
	assert.Equal(t, domain.StatusFunded, change.After.Status)
	assert.False(t, change.Snap.Cycle.Closed(), "and its month is open again")
}

func TestCleanupMigrationGoesDownAndUpOnAFreshDatabase(t *testing.T) {
	_, db := newTracker(t)
	dir, err := storage.FindMigrationsDir()
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)

	require.NoError(t, goose.DownTo(sqlDB, dir, 3))
	var dueDays int
	require.NoError(t, db.Raw(`SELECT COUNT(due_day) FROM bills
		WHERE name IN ('Batelec', 'Water', 'Internet PLDT')`).Scan(&dueDays).Error)
	assert.Zero(t, dueDays)

	require.NoError(t, storage.Migrate(db, dir))
}

func TestPayableCarriesItsCorrectedDueDate(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "BDO JCB CC")
	assert.Equal(t, time.Date(2026, time.October, 5, 0, 0, 0, 0, domain.Manila), p.DueDate(september))

	require.NoError(t, db.Exec("UPDATE payables SET due_date = '2026-10-07' WHERE id = ?", p.ID).Error)

	corrected := time.Date(2026, time.October, 7, 0, 0, 0, 0, domain.Manila)
	p, _, err := tr.Payable(p.ID)
	require.NoError(t, err)
	assert.Equal(t, corrected, p.DueDate(september))
	assert.True(t, p.DueNextMonth)
	history, err := tr.History(p.BillID)
	require.NoError(t, err)
	assert.Equal(t, corrected, history.Entries[0].Payable.DueDate(september))

	for _, bad := range []string{"soon", "2026-02-31", "2026-10-7"} {
		assert.Error(t, db.Exec("UPDATE payables SET due_date = ? WHERE id = ?", bad, p.ID).Error,
			"%q is not a date", bad)
	}
}
