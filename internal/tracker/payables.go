package tracker

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"gorm.io/gorm"
)

var (
	// ErrPayableUnknown means a button or reply named a Payable that no longer exists.
	ErrPayableUnknown = errors.New("that bill is no longer on the board")
	// ErrCycleClosed means the Payable's month has been settled and put away.
	ErrCycleClosed = errors.New("that month is closed")
	// ErrNothingToUndo means nobody has done anything to the Payable yet.
	ErrNothingToUndo = errors.New("there is nothing to undo")
	// ErrChangedSince means an Undo named a change that is no longer the latest.
	ErrChangedSince = errors.New("that bill has changed since; look again before undoing")
)

// PayableState is the part of a Payable a use case changes. It is what every payable.*
// event stores before and after, so that Undo can put a Payable back exactly as it was.
type PayableState struct {
	AmountCents *int64     `json:"amount_cents"`
	Status      string     `json:"status"`
	PaidBy      *int64     `json:"paid_by"`
	PaidAt      *time.Time `json:"paid_at"`
	// DueDate is the corrected Due date, "YYYY-MM-DD", or nil while the Bill's Due day stands.
	// Events from before Due dates could be corrected do not have it.
	DueDate *string `json:"due_date"`
}

func stateOf(p domain.Payable) PayableState {
	state := PayableState{AmountCents: p.AmountCents, Status: string(p.Status), PaidBy: p.PaidBy, PaidAt: p.PaidAt}
	if !p.CorrectedDueDate.IsZero() {
		date := p.CorrectedDueDate.Format(time.DateOnly)
		state.DueDate = &date
	}
	return state
}

// writeState stores everything about p that a use case may have changed.
func writeState(tx *gorm.DB, p domain.Payable) error {
	state := stateOf(p)
	return storage.UpdatePayableState(tx, &storage.Payable{
		ID:          p.ID,
		AmountCents: state.AmountCents,
		DueDate:     state.DueDate,
		Status:      state.Status,
		PaidAt:      state.PaidAt,
		PaidBy:      state.PaidBy,
	})
}

// Change is what a Payable use case did: the Payable before and after, and its Cycle as it
// now stands, ready for the Board to be re-rendered.
type Change struct {
	Before domain.Payable
	After  domain.Payable
	Snap   domain.Snapshot
	// Closed reports that the change paid the last thing in the Cycle, which closed it.
	// Reopened reports that it left something unpaid in a Cycle that had been closed.
	Closed   bool
	Reopened bool
}

// Payable reads one Payable and the Cycle it belongs to, for a button that is about to act
// on it.
func (t *Tracker) Payable(payableID int64) (domain.Payable, domain.Snapshot, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var p domain.Payable
	var snap domain.Snapshot
	err := t.db.Transaction(func(tx *gorm.DB) error {
		var err error
		p, snap, err = readPayable(tx, payableID)
		return err
	})
	return p, snap, err
}

// SetAmount records what a Payable comes to this month. Zero means nothing is due, and
// pays the Payable at once; see domain.SetAmount for the rest.
func (t *Tracker) SetAmount(actor Actor, payableID, cents int64) (Change, error) {
	return t.changePayable(actor, payableID, "payable.set_amount", false,
		func(tx *gorm.DB, before domain.Payable) (domain.Payable, error) {
			sent, err := transferSent(tx, before)
			if err != nil {
				return domain.Payable{}, err
			}
			return domain.SetAmount(before, cents, time.Now().UTC(), sent)
		})
}

// MarkPaid records that the actor settled a Payable.
func (t *Tracker) MarkPaid(actor Actor, payableID int64) (Change, error) {
	return t.changePayable(actor, payableID, "payable.mark_paid", false,
		func(_ *gorm.DB, before domain.Payable) (domain.Payable, error) {
			return domain.MarkPaid(before, actor.ID, time.Now().UTC())
		})
}

// SetDueDate corrects when a Payable falls due, for a month whose statement says otherwise.
// The zero date clears the correction, back to the Bill's Due day.
func (t *Tracker) SetDueDate(actor Actor, payableID int64, date time.Time) (Change, error) {
	return t.changePayable(actor, payableID, "payable.set_due_date", false,
		func(tx *gorm.DB, before domain.Payable) (domain.Payable, error) {
			snap, err := readSnapshotByID(tx, before.CycleID)
			if err != nil {
				return domain.Payable{}, err
			}
			return domain.SetDueDate(before, snap.Cycle.Month, date)
		})
}

// RecordStatement fills in a Bill's Payable in the current Cycle from its statement: the amount,
// the Due date, or both as one change that one Undo takes back. nil cents or the zero dueDate
// leaves that part as it is. A Paid Payable is refused, because a person has settled it.
func (t *Tracker) RecordStatement(actor Actor, billID int64, cents *int64, dueDate time.Time) (Change, error) {
	snap, err := t.CurrentSnapshot()
	if err != nil {
		return Change{}, err
	}
	i := slices.IndexFunc(snap.Payables, func(p domain.Payable) bool { return p.BillID == billID })
	if i < 0 {
		return Change{}, ErrPayableUnknown
	}
	return t.changePayable(actor, snap.Payables[i].ID, "payable.record_statement", false,
		func(_ *gorm.DB, p domain.Payable) (domain.Payable, error) {
			if p.Paid() {
				return domain.Payable{}, domain.ErrAlreadyPaid
			}
			if !dueDate.IsZero() {
				var err error
				if p, err = domain.SetDueDate(p, snap.Cycle.Month, dueDate); err != nil {
					return domain.Payable{}, err
				}
			}
			if cents == nil {
				return p, nil
			}
			return domain.SetAmount(p, *cents, time.Now().UTC(), p.Status == domain.StatusFunded)
		})
}

// Undo puts a Payable back as it was before the last thing done to it. An Undo is itself
// something done to the Payable, so a second Undo reverses the first. The Payable's status
// is then fitted to the Transfers as they stand now, because Undo never touches a Transfer.
//
// Undo is the one change a closed Cycle accepts, since taking back the payment that closed
// a month is exactly how a month is reopened.
//
// seen is the LastChange the actor was shown, and anything newer refuses the Undo: otherwise
// it would take back what the other person did meanwhile. 0 takes back whatever is latest.
func (t *Tracker) Undo(actor Actor, payableID, seen int64) (Change, error) {
	return t.changePayable(actor, payableID, "payable.undo", true,
		func(tx *gorm.DB, before domain.Payable) (domain.Payable, error) {
			last, err := storage.LatestPayableEvent(tx, payableID)
			if err != nil {
				return domain.Payable{}, err
			}
			if last == nil || last.BeforeJSON == nil {
				return domain.Payable{}, fmt.Errorf("%w: %s", ErrNothingToUndo, before.BillName)
			}
			if seen != 0 && last.ID != seen {
				return domain.Payable{}, fmt.Errorf("%w: %s", ErrChangedSince, before.BillName)
			}
			// An event that says nothing about the Due date leaves it as it is.
			earlier := PayableState{DueDate: stateOf(before).DueDate}
			if err := json.Unmarshal([]byte(*last.BeforeJSON), &earlier); err != nil {
				return domain.Payable{}, fmt.Errorf("read event %d to undo it: %w", last.ID, err)
			}

			restored := before
			restored.AmountCents = earlier.AmountCents
			restored.Status = domain.Status(earlier.Status)
			restored.PaidBy = earlier.PaidBy
			restored.PaidAt = earlier.PaidAt
			restored.CorrectedDueDate = toDueDate(earlier.DueDate)
			sent, err := transferSent(tx, before)
			if err != nil {
				return domain.Payable{}, err
			}
			return domain.FitToTransfers(restored, sent), nil
		})
}

// LastChange is the thing done to a Payable that Undo would take back.
type LastChange struct {
	ID int64
	// Action is the event's, such as "payable.mark_paid".
	Action    string
	ActorName string
	At        time.Time
}

// LastChange reads what Undo would take back, or nil when there is nothing.
func (t *Tracker) LastChange(payableID int64) (*LastChange, error) {
	last, err := storage.LatestPayableEvent(t.db, payableID)
	if err != nil || last == nil || last.BeforeJSON == nil {
		return nil, err
	}
	return &LastChange{ID: last.ID, Action: last.Action, ActorName: last.ActorName, At: last.OccurredAt}, nil
}

// EarlierAmount is what a Bill came to in an earlier Cycle.
type EarlierAmount struct {
	Month domain.Month
	Cents int64
}

// EarlierAmount reads what a Payable's Bill came to in the most recent earlier Cycle that has
// an amount for it, or nil when none does.
func (t *Tracker) EarlierAmount(payableID int64) (*EarlierAmount, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var earlier *EarlierAmount
	err := t.db.Transaction(func(tx *gorm.DB) error {
		p, snap, err := readPayable(tx, payableID)
		if err != nil {
			return err
		}
		// Newest month first; a limit of -1 is none.
		lines, err := storage.ListBillHistory(tx, p.BillID, -1)
		if err != nil {
			return err
		}
		for _, line := range lines {
			if line.Month >= snap.Cycle.Month.String() || line.AmountCents == nil {
				continue
			}
			month, err := domain.ParseMonth(line.Month)
			if err != nil {
				return fmt.Errorf("payable %d is in month %q: %w", line.ID, line.Month, err)
			}
			earlier = &EarlierAmount{Month: month, Cents: *line.AmountCents}
			return nil
		}
		return nil
	})
	return earlier, err
}

// changePayable is the shape every Payable use case shares: read the Payable, apply a
// rule, write the result and its event, then close or reopen the Cycle to match. A closed
// Cycle is refused unless allowClosed.
func (t *Tracker) changePayable(actor Actor, payableID int64, action string, allowClosed bool,
	apply func(tx *gorm.DB, before domain.Payable) (domain.Payable, error)) (Change, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var change Change
	err := t.db.Transaction(func(tx *gorm.DB) error {
		before, snap, err := readPayable(tx, payableID)
		if err != nil {
			return err
		}
		if snap.Cycle.Closed() && !allowClosed {
			return fmt.Errorf("%w: %s", ErrCycleClosed, snap.Cycle.Month.Title())
		}

		after, err := apply(tx, before)
		if err != nil {
			return err
		}
		if err := writeState(tx, after); err != nil {
			return err
		}
		if err := appendEvent(tx, actor, action, event{
			before:    stateOf(before),
			after:     stateOf(after),
			cycleID:   &after.CycleID,
			billID:    &after.BillID,
			payableID: &after.ID,
		}); err != nil {
			return err
		}
		if before.Paid() && !after.Paid() {
			// While it was Paid it kept its Payment Channel, and the Bill may have moved since.
			bill, err := storage.FindBill(tx, after.BillID)
			if err != nil {
				return err
			}
			if after, err = followBill(tx, actor, after, bill); err != nil {
				return err
			}
		}

		change = Change{Before: before, After: after}
		change.Snap, change.Closed, change.Reopened, err = settleCycle(tx, actor, after.CycleID)
		return err
	})
	return change, err
}

// settleCycle closes a Cycle once everything in it is paid, and reopens a closed one that
// has something unpaid again. It returns the Cycle as it then stands.
func settleCycle(tx *gorm.DB, actor Actor, cycleID int64) (snap domain.Snapshot, closed, reopened bool, err error) {
	snap, err = readSnapshotByID(tx, cycleID)
	if err != nil {
		return snap, false, false, err
	}
	wasClosedAt := snap.Cycle.ClosedAt

	var closedAt *time.Time
	switch allPaid := snap.AllPaid(); {
	case allPaid && !snap.Cycle.Closed():
		now := time.Now().UTC()
		closedAt, closed = &now, true
	case !allPaid && snap.Cycle.Closed():
		reopened = true
	default:
		return snap, false, false, nil
	}

	if err := storage.SetCycleClosed(tx, cycleID, closedAt); err != nil {
		return snap, false, false, err
	}
	action := "cycle.close"
	if reopened {
		action = "cycle.reopen"
	}
	if err := appendEvent(tx, actor, action, event{
		cycleID: &cycleID,
		before:  map[string]any{"month": snap.Cycle.Month.String(), "closed_at": wasClosedAt},
		after:   map[string]any{"month": snap.Cycle.Month.String(), "closed_at": closedAt},
	}); err != nil {
		return snap, false, false, err
	}
	snap.Cycle.ClosedAt = closedAt
	return snap, closed, reopened, nil
}

// transferSent reports whether a Transfer has gone into p's channel in p's Cycle.
func transferSent(tx *gorm.DB, p domain.Payable) (bool, error) {
	if !p.Channel.IsSheena() {
		return false, nil
	}
	transfer, err := storage.FindTransfer(tx, p.CycleID, string(p.Channel))
	if err != nil {
		return false, err
	}
	return transfer != nil, nil
}

// readPayable finds a Payable and reads its whole Cycle alongside it.
func readPayable(tx *gorm.DB, payableID int64) (domain.Payable, domain.Snapshot, error) {
	line, err := storage.FindPayableLine(tx, payableID)
	if err != nil {
		return domain.Payable{}, domain.Snapshot{}, err
	}
	if line == nil {
		return domain.Payable{}, domain.Snapshot{}, ErrPayableUnknown
	}
	cycle, err := storage.FindCycle(tx, line.CycleID)
	if err != nil {
		return domain.Payable{}, domain.Snapshot{}, err
	}
	if cycle == nil {
		return domain.Payable{}, domain.Snapshot{}, ErrPayableUnknown
	}
	snap, err := readSnapshot(tx, *cycle)
	if err != nil {
		return domain.Payable{}, domain.Snapshot{}, err
	}
	return toDomainPayable(*line), snap, nil
}
