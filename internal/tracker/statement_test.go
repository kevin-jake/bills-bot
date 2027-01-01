package tracker_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAStatementIsOneChangeThatOneUndoTakesBack(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "Water")
	_, err := tr.SetAmount(kevin, p.ID, 500)
	require.NoError(t, err)
	cents, due := int64(123456), day(2026, time.September, 30)

	change, err := tr.RecordStatement(tracker.StatementReader, p.BillID, &cents, due)

	require.NoError(t, err)
	assert.Equal(t, cents, *change.After.AmountCents)
	assert.Equal(t, due, dueDate(t, tr, p.ID))
	row := lastEvent(t, db)
	assert.Equal(t, "payable.record_statement", row.Action)
	assert.Zero(t, row.ActorID)
	assert.Equal(t, "the statement reader", row.ActorName)

	change, err = tr.Undo(kevin, p.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(500), *change.After.AmountCents)
	assert.Equal(t, day(2026, time.September, 28), dueDate(t, tr, p.ID))
}

func TestAStatementLeavesAloneWhatItDoesNotSay(t *testing.T) {
	tr, _ := newTracker(t)
	p := payableNamed(t, tr, "Water")
	cents, due := int64(123456), day(2026, time.September, 30)

	change, err := tr.RecordStatement(tracker.StatementReader, p.BillID, nil, due)
	require.NoError(t, err)
	assert.False(t, change.After.AmountKnown())
	change, err = tr.RecordStatement(tracker.StatementReader, p.BillID, &cents, time.Time{})
	require.NoError(t, err)
	assert.Equal(t, cents, *change.After.AmountCents)
	assert.Equal(t, due, change.After.CorrectedDueDate)
}

func TestAStatementGoesToTheCurrentCycleAndKeepsItFunded(t *testing.T) {
	tr, _ := newTracker(t)
	older := payableNamed(t, tr, "Bahay")
	snap, _, err := tr.OpenCycle(kevin, september.Next())
	require.NoError(t, err)
	_, err = tr.RecordTransfer(kevin, snap.Cycle.ID, domain.SheenaBPI, 1000)
	require.NoError(t, err)
	cents := int64(100)

	change, err := tr.RecordStatement(tracker.StatementReader, older.BillID, &cents, time.Time{})

	require.NoError(t, err)
	assert.Equal(t, snap.Cycle.ID, change.After.CycleID)
	assert.Equal(t, domain.StatusFunded, change.After.Status)
	older, _, err = tr.Payable(older.ID)
	require.NoError(t, err)
	assert.False(t, older.AmountKnown())
}

func TestStatementRefusalsChangeNothing(t *testing.T) {
	tr, db := newTracker(t)
	cents, negative := int64(100), int64(-1)
	_, err := tr.RecordStatement(tracker.StatementReader, 1, &cents, time.Time{})
	assert.ErrorIs(t, err, tracker.ErrNoCycle)

	p := payableNamed(t, tr, "Water")
	refused := func(why error, billID int64, cents *int64, due time.Time) {
		t.Helper()
		before, _, err := tr.Payable(p.ID)
		require.NoError(t, err)
		event := lastEvent(t, db)

		_, err = tr.RecordStatement(tracker.StatementReader, billID, cents, due)

		assert.ErrorIs(t, err, why)
		after, _, err := tr.Payable(p.ID)
		require.NoError(t, err)
		assert.Equal(t, before, after)
		assert.Equal(t, event, lastEvent(t, db), "a refusal leaves no trace")
	}
	good := day(2026, time.September, 30)
	refused(tracker.ErrPayableUnknown, 99999, &cents, good)
	refused(domain.ErrDueDateImplausible, p.BillID, &cents, day(2027, time.September, 30))
	refused(domain.ErrAmountNegative, p.BillID, &negative, good)

	_, err = tr.SetAmount(kevin, p.ID, 500)
	require.NoError(t, err)
	_, err = tr.MarkPaid(kevin, p.ID)
	require.NoError(t, err)
	refused(domain.ErrAlreadyPaid, p.BillID, &cents, good)

	require.NoError(t, db.Exec("UPDATE cycles SET closed_at = CURRENT_TIMESTAMP").Error)
	refused(tracker.ErrCycleClosed, p.BillID, &cents, good)
}
