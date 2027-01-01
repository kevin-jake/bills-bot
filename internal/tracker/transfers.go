package tracker

import (
	"errors"
	"fmt"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"gorm.io/gorm"
)

var (
	// ErrTransferUnknown means a page named a Transfer that has since been undone.
	ErrTransferUnknown = errors.New("that transfer is no longer recorded")
	// ErrNotSheenaChannel means a Transfer was aimed at a channel Kevin does not fund.
	ErrNotSheenaChannel = errors.New("only Sheena's accounts take transfers")
	// ErrChannelUnused means nothing in the Cycle is paid through the channel, so a Transfer
	// into it would fund nothing and appear nowhere on the Board.
	ErrChannelUnused = errors.New("nothing this month is paid through that account")
)

// RecordTransfer records what Kevin sent into one of Sheena's accounts for a Cycle, and
// funds every Payable on that channel that is still due. Recording again replaces the
// amount and funds anything that has become due since, such as a bill added mid-month.
// Paid Payables are never touched.
func (t *Tracker) RecordTransfer(actor Actor, cycleID int64, channel domain.Channel, cents int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !channel.IsSheena() {
		return fmt.Errorf("%w, not %s", ErrNotSheenaChannel, channel.Label())
	}
	if err := domain.ValidateTransfer(cents); err != nil {
		return err
	}

	return t.db.Transaction(func(tx *gorm.DB) error {
		snap, err := readOpenCycle(tx, cycleID)
		if err != nil {
			return err
		}
		if !usesChannel(snap, channel) {
			return fmt.Errorf("%w: %s", ErrChannelUnused, channel.Label())
		}

		row, err := storage.FindTransfer(tx, cycleID, string(channel))
		if err != nil {
			return err
		}
		var before *domain.Transfer
		if row == nil {
			row = &storage.Transfer{CycleID: cycleID, Channel: string(channel)}
		} else {
			was := toDomainTransfer(*row)
			before = &was
		}
		row.SentCents, row.SentAt, row.SentBy = cents, time.Now().UTC(), actor.ID
		if err := storage.SaveTransfer(tx, row); err != nil {
			return err
		}
		if err := appendEvent(tx, actor, "transfer.record", event{
			before:     before,
			after:      toDomainTransfer(*row),
			cycleID:    &cycleID,
			transferID: &row.ID,
			note:       string(channel),
		}); err != nil {
			return err
		}

		return moveStatus(tx, actor, snap, channel, row.ID,
			domain.StatusDue, domain.StatusFunded, "transfer.fund")
	})
}

// UndoTransfer removes a Transfer recorded by mistake, and puts the Payables it funded
// back to due. Anything Sheena has already paid stays paid.
func (t *Tracker) UndoTransfer(actor Actor, transferID int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.db.Transaction(func(tx *gorm.DB) error {
		row, err := storage.FindTransferByID(tx, transferID)
		if err != nil {
			return err
		}
		if row == nil {
			return ErrTransferUnknown
		}
		snap, err := readOpenCycle(tx, row.CycleID)
		if err != nil {
			return err
		}

		before := toDomainTransfer(*row)
		if err := storage.DeleteTransfer(tx, row.ID); err != nil {
			return err
		}
		if err := appendEvent(tx, actor, "transfer.undo", event{
			before:     before,
			cycleID:    &row.CycleID,
			transferID: &row.ID,
			note:       row.Channel,
		}); err != nil {
			return err
		}

		return moveStatus(tx, actor, snap, before.Channel, row.ID,
			domain.StatusFunded, domain.StatusDue, "transfer.unfund")
	})
}

// moveStatus moves every Payable on channel from one status to another, leaving an event
// for each. The events are not payable.* events, so Undo on a bill passes over them: a
// bill's Undo takes back what someone did to that bill, not what a Transfer did to it.
func moveStatus(tx *gorm.DB, actor Actor, snap domain.Snapshot, channel domain.Channel,
	transferID int64, from, to domain.Status, action string) error {
	for _, p := range snap.Payables {
		if p.Channel != channel || p.Status != from {
			continue
		}
		after := p
		after.Status = to
		if err := writeState(tx, after); err != nil {
			return err
		}
		if err := appendEvent(tx, actor, action, event{
			before:     stateOf(p),
			after:      stateOf(after),
			cycleID:    &after.CycleID,
			billID:     &after.BillID,
			payableID:  &after.ID,
			transferID: &transferID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// readOpenCycle reads a Cycle that is about to be changed, refusing one that is missing or
// already closed.
func readOpenCycle(tx *gorm.DB, cycleID int64) (domain.Snapshot, error) {
	snap, err := readSnapshotByID(tx, cycleID)
	if err != nil {
		return snap, err
	}
	if snap.Cycle.Closed() {
		return snap, fmt.Errorf("%w: %s", ErrCycleClosed, snap.Cycle.Month.Title())
	}
	return snap, nil
}

func readSnapshotByID(tx *gorm.DB, cycleID int64) (domain.Snapshot, error) {
	cycle, err := storage.FindCycle(tx, cycleID)
	if err != nil {
		return domain.Snapshot{}, err
	}
	if cycle == nil {
		return domain.Snapshot{}, ErrCycleUnknown
	}
	return readSnapshot(tx, *cycle)
}

func usesChannel(snap domain.Snapshot, channel domain.Channel) bool {
	for _, p := range snap.Payables {
		if p.Channel == channel {
			return true
		}
	}
	return false
}

func toDomainTransfer(row storage.Transfer) domain.Transfer {
	return domain.Transfer{
		ID: row.ID, CycleID: row.CycleID, Channel: domain.Channel(row.Channel),
		SentCents: row.SentCents, SentAt: row.SentAt, SentBy: row.SentBy,
	}
}
