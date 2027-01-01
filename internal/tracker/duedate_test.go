package tracker_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, domain.Manila)
}

// dueDate reads back when a Payable falls due, as it is stored.
func dueDate(t *testing.T, tr *tracker.Tracker, id int64) time.Time {
	t.Helper()
	p, snap, err := tr.Payable(id)
	require.NoError(t, err)
	return p.DueDate(snap.Cycle.Month)
}

func TestSetDueDateCorrectsOneMonthAndClearsAgain(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "Water")
	usual := day(2026, time.September, 28)
	require.Equal(t, usual, dueDate(t, tr, p.ID))

	change, err := tr.SetDueDate(sheena, p.ID, day(2026, time.October, 2))

	require.NoError(t, err)
	assert.Equal(t, day(2026, time.October, 2), change.After.CorrectedDueDate)
	assert.Equal(t, day(2026, time.October, 2), dueDate(t, tr, p.ID))
	row := lastEvent(t, db)
	assert.Equal(t, "payable.set_due_date", row.Action)
	assert.Equal(t, "Sheena", row.ActorName)
	assert.Contains(t, row.BeforeJSON, `"due_date":null`)
	assert.Contains(t, row.AfterJSON, `"due_date":"2026-10-02"`)

	_, err = tr.SetDueDate(kevin, p.ID, time.Time{})
	require.NoError(t, err)
	assert.Equal(t, usual, dueDate(t, tr, p.ID))
}

func TestSetDueDateRefusals(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "Water")

	for _, date := range []time.Time{day(2026, time.August, 31), day(2026, time.December, 1)} {
		_, err := tr.SetDueDate(kevin, p.ID, date)
		assert.ErrorIs(t, err, domain.ErrDueDateImplausible, date)
		assert.ErrorContains(t, err, "from 1 Sep 2026 to 30 Nov 2026")
	}
	for _, date := range []time.Time{day(2026, time.September, 1), day(2026, time.November, 30)} {
		_, err := tr.SetDueDate(kevin, p.ID, date)
		assert.NoError(t, err, date)
	}

	require.NoError(t, db.Exec("UPDATE cycles SET closed_at = CURRENT_TIMESTAMP").Error)
	_, err := tr.SetDueDate(kevin, p.ID, day(2026, time.September, 2))
	assert.ErrorIs(t, err, tracker.ErrCycleClosed)
}

func TestACorrectedDueDateSurvivesEveryOtherChange(t *testing.T) {
	tr, _ := newTracker(t)
	p := payableNamed(t, tr, "BDO Home Loan")
	corrected := day(2026, time.September, 24)
	_, err := tr.SetDueDate(kevin, p.ID, corrected)
	require.NoError(t, err)

	_, err = tr.SetAmount(kevin, p.ID, 1000)
	require.NoError(t, err)
	assert.Equal(t, corrected, dueDate(t, tr, p.ID), "setting the amount")
	sent, err := tr.RecordTransfer(kevin, p.CycleID, domain.SheenaBDO, 1000)
	require.NoError(t, err)
	assert.Equal(t, corrected, dueDate(t, tr, p.ID), "recording a Transfer")
	_, err = tr.UndoTransfer(kevin, sent.After.ID)
	require.NoError(t, err)
	assert.Equal(t, corrected, dueDate(t, tr, p.ID), "undoing a Transfer")
	_, err = tr.MarkPaid(sheena, p.ID)
	require.NoError(t, err)
	assert.Equal(t, corrected, dueDate(t, tr, p.ID), "marking it Paid")
	_, err = tr.Undo(sheena, p.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, corrected, dueDate(t, tr, p.ID), "undoing that")
}

func TestUndoRestoresTheDueDate(t *testing.T) {
	tr, _ := newTracker(t)
	p := payableNamed(t, tr, "Water")
	first, second := day(2026, time.October, 1), day(2026, time.October, 2)
	_, err := tr.SetDueDate(kevin, p.ID, first)
	require.NoError(t, err)

	_, err = tr.Undo(kevin, p.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, day(2026, time.September, 28), dueDate(t, tr, p.ID))
	_, err = tr.Undo(kevin, p.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, first, dueDate(t, tr, p.ID), "a second undo takes back the first")

	_, err = tr.SetDueDate(kevin, p.ID, second)
	require.NoError(t, err)
	_, err = tr.Undo(kevin, p.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, first, dueDate(t, tr, p.ID))
}

func TestUndoOfAnEventFromBeforeDueDatesCouldBeCorrected(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "Water")
	_, err := tr.SetAmount(kevin, p.ID, 100)
	require.NoError(t, err)
	_, err = tr.MarkPaid(kevin, p.ID)
	require.NoError(t, err)
	require.NoError(t, db.Exec(`UPDATE events SET before_json = json_remove(before_json, '$.due_date'),
		after_json = json_remove(after_json, '$.due_date') WHERE payable_id = ?`, p.ID).Error)
	require.NotContains(t, lastEvent(t, db).BeforeJSON, "due_date")
	require.NoError(t, db.Exec("UPDATE payables SET due_date = '2026-10-01' WHERE id = ?", p.ID).Error)

	change, err := tr.Undo(kevin, p.ID, 0)

	require.NoError(t, err)
	assert.Equal(t, domain.StatusDue, change.After.Status)
	assert.Equal(t, int64(100), *change.After.AmountCents)
	assert.Equal(t, day(2026, time.October, 1), dueDate(t, tr, p.ID), "the event has no say in the Due date")
}

func TestLastChangeNamesWhatUndoWouldTakeBack(t *testing.T) {
	tr, _ := newTracker(t)
	p := payableNamed(t, tr, "BDO Home Loan")

	last, err := tr.LastChange(p.ID)
	require.NoError(t, err)
	assert.Nil(t, last)

	_, err = tr.SetAmount(sheena, p.ID, 1000)
	require.NoError(t, err)
	_, err = tr.RecordTransfer(kevin, p.CycleID, domain.SheenaBDO, 1000)
	require.NoError(t, err)
	last, err = tr.LastChange(p.ID)
	require.NoError(t, err)
	require.NotNil(t, last)
	assert.Equal(t, "payable.set_amount", last.Action, "a Transfer is not undone from here")
	assert.Equal(t, "Sheena", last.ActorName)
	assert.WithinDuration(t, time.Now(), last.At, time.Minute)
}

func TestEarlierAmountIsTheNewestBeforeThisCycle(t *testing.T) {
	tr, _ := newTracker(t)
	open := func(month time.Month, cents int64) int64 {
		t.Helper()
		snap, _, err := tr.OpenCycle(kevin, domain.Month{Year: 2026, Month: month})
		require.NoError(t, err)
		for _, p := range snap.Payables {
			if p.BillName != "Water" {
				continue
			}
			if cents >= 0 {
				_, err := tr.SetAmount(kevin, p.ID, cents)
				require.NoError(t, err)
			}
			return p.ID
		}
		t.Fatal("no Water")
		return 0
	}
	july := open(time.July, 700)
	august := open(time.August, 0)
	open(time.September, -1)
	october := open(time.October, -1)
	open(time.November, 1100)

	earlier, err := tr.EarlierAmount(july)
	require.NoError(t, err)
	assert.Nil(t, earlier, "nothing came before")

	earlier, err = tr.EarlierAmount(august)
	require.NoError(t, err)
	assert.Equal(t, &tracker.EarlierAmount{Month: domain.Month{Year: 2026, Month: time.July}, Cents: 700}, earlier)

	earlier, err = tr.EarlierAmount(october)
	require.NoError(t, err)
	assert.Equal(t, &tracker.EarlierAmount{Month: domain.Month{Year: 2026, Month: time.August}, Cents: 0}, earlier,
		"past the month with no amount; zero is one, and a later month is not earlier")

	_, err = tr.EarlierAmount(9999)
	assert.ErrorIs(t, err, tracker.ErrPayableUnknown)
}
