package scheduler_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/scheduler"
	"github.com/kevin-jake/bills-bot/internal/storage/storagetest"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The tests drive Tick from a clock of their own against a real Tracker, because what is
// being tested is mostly what the database remembers between ticks and between restarts.

var september = domain.Month{Year: 2026, Month: time.September}

func manila(day, hour, minute int) time.Time {
	return time.Date(2026, time.September, day, hour, minute, 0, 0, domain.Manila)
}

func newScheduler(t *testing.T) (*scheduler.Scheduler, *tracker.Tracker, *gorm.DB) {
	t.Helper()
	db := storagetest.Open(t)
	tr := tracker.New(db)
	return scheduler.New(tr), tr, db
}

// timesOpened counts how often the audit trail says a month was opened.
func timesOpened(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var opened int64
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM events WHERE action = 'cycle.open'").Scan(&opened).Error)
	return opened
}

func jobDone(t *testing.T, tr *tracker.Tracker) bool {
	t.Helper()
	done, err := tr.JobDone("open:2026-09")
	require.NoError(t, err)
	return done
}

func TestNothingHappensBeforeEightOnTheFirst(t *testing.T) {
	jobs, tr, _ := newScheduler(t)

	jobs.Tick(manila(1, 7, 59))

	_, err := tr.MonthSnapshot(september)
	require.ErrorIs(t, err, tracker.ErrCycleUnknown, "the month opens at eight, not at midnight")
	assert.False(t, jobDone(t, tr))
}

func TestTheMonthOpensOnceAtEightOnTheFirst(t *testing.T) {
	jobs, tr, db := newScheduler(t)

	jobs.Tick(manila(1, 8, 0))
	jobs.Tick(manila(1, 8, 1))
	jobs.Tick(manila(15, 8, 0))

	assert.EqualValues(t, 1, timesOpened(t, db), "once a month, however often it ticks")
	assert.True(t, jobDone(t, tr))
	snap, err := tr.MonthSnapshot(september)
	require.NoError(t, err)
	assert.Len(t, snap.Payables, 13, "the standing list was copied in")
	assert.Equal(t, 12, snap.Billed().Unknown, "every amount starts blank")
}

func TestARestartDoesNotOpenTheMonthAgain(t *testing.T) {
	jobs, _, db := newScheduler(t)
	jobs.Tick(manila(1, 8, 0))

	// A restart is a new scheduler over the same database, which is the only place the
	// first one wrote down what it had done.
	scheduler.New(tracker.New(db)).Tick(manila(1, 9, 30))

	assert.EqualValues(t, 1, timesOpened(t, db))
}

func TestAnAppThatWasDownOpensTheMonthLate(t *testing.T) {
	jobs, tr, _ := newScheduler(t)

	// Nothing ran on the 1st; the app comes back on the 3rd.
	jobs.Tick(manila(3, 14, 12))

	_, err := tr.MonthSnapshot(september)
	require.NoError(t, err, "a missed morning is caught up, not skipped")
}

func TestAMonthOpenedByHandIsLeftAlone(t *testing.T) {
	jobs, tr, db := newScheduler(t)
	_, opened, err := tr.OpenCycle(tracker.Actor{ID: 111, Name: "Kevin"}, september)
	require.NoError(t, err)
	require.True(t, opened)

	jobs.Tick(manila(1, 8, 0))

	assert.EqualValues(t, 1, timesOpened(t, db))
	assert.True(t, jobDone(t, tr), "the job is still done, so it is not tried again every minute")
}

func TestStartRunsATickStraightAway(t *testing.T) {
	jobs, _, db := newScheduler(t)
	// On the real clock the month is due from eight on the 1st; before that, nothing is.
	now := time.Now().In(domain.Manila)
	want := int64(1)
	if now.Day() == 1 && now.Hour() < 8 {
		want = 0
	}

	jobs.Start()
	jobs.Stop()

	assert.Equal(t, want, timesOpened(t, db), "not a minute later")
}
