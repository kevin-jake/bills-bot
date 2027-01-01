// Package scheduler does the one thing nobody types: it opens a month on the 1st. It owns no
// state. What it has done is written in job_runs, so an app that was restarted, or was switched
// off over the hour the month was due, catches up rather than either repeating itself or
// skipping the month.
package scheduler

import (
	"log"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// Cycles is the part of the Tracker the scheduler uses.
type Cycles interface {
	OpenCycle(actor tracker.Actor, month domain.Month) (domain.Snapshot, bool, error)
	JobDone(key string) (bool, error)
	ClaimJob(key string, when time.Time) (bool, error)
}

// When a month is opened, in Manila.
const (
	openDay    = 1
	workHour   = 8
	tickPeriod = time.Minute
)

// Scheduler opens each month on a ticker.
type Scheduler struct {
	cycles Cycles
	now    func() time.Time
	every  time.Duration
	stop   chan struct{}
	done   chan struct{}
}

// New returns a Scheduler that reads the real clock.
func New(cycles Cycles) *Scheduler {
	return &Scheduler{cycles: cycles, now: time.Now, every: tickPeriod}
}

// Start runs in the background until Stop. It ticks once straight away, so an app that comes
// back up after the hour a month was due does not wait a minute to notice.
func (s *Scheduler) Start() {
	s.stop = make(chan struct{})
	s.done = make(chan struct{})

	go func() {
		defer close(s.done)
		ticker := time.NewTicker(s.every)
		defer ticker.Stop()

		s.Tick(s.now())
		for {
			select {
			case <-s.stop:
				return
			case now := <-ticker.C:
				s.Tick(now)
			}
		}
	}()
}

// Stop ends the background loop and waits for the tick in progress to finish.
func (s *Scheduler) Stop() {
	if s.stop == nil {
		return
	}
	close(s.stop)
	<-s.done
	s.stop, s.done = nil, nil
}

// Tick opens the current month once it is due. The marker is written last: a crash before it
// costs a second attempt next minute, which opening is built to survive, whereas a marker
// written first would cost the household the month altogether. It is exported so that tests can
// drive it from a clock of their own rather than waiting for one.
func (s *Scheduler) Tick(now time.Time) {
	month := domain.MonthOf(now)
	if now.Before(dueAt(month)) {
		return
	}

	key := "open:" + month.String()
	if done, err := s.cycles.JobDone(key); err != nil {
		log.Printf("scheduler: could not check %s: %v", key, err)
		return
	} else if done {
		return
	}

	_, opened, err := s.cycles.OpenCycle(tracker.System, month)
	if err != nil {
		log.Printf("scheduler: could not open %s: %v", month, err)
		return
	}
	if _, err := s.cycles.ClaimJob(key, now); err != nil {
		log.Printf("scheduler: could not record %s: %v", key, err)
		return
	}
	if opened {
		log.Printf("scheduler: opened %s", month)
	}
}

// dueAt is the moment month is to be opened. Comparing against it with "not before" rather than
// "equals" is what gives the catch-up: an app that was down all morning still finds the month
// owed when it comes back.
func dueAt(month domain.Month) time.Time {
	return time.Date(month.Year, month.Month, openDay, workHour, 0, 0, 0, domain.Manila)
}
