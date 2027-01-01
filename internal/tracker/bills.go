package tracker

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"gorm.io/gorm"
)

var (
	// ErrBillArchived means a change was asked for on a Bill that has left the standing
	// list. Archived Bills are kept for their history, not edited.
	ErrBillArchived = errors.New("that bill has been archived")
	// ErrBillActive means a restore was asked for on a Bill that never left the list.
	ErrBillActive = errors.New("that bill is already on the list")
)

// billStep is one kind of change to a Bill: what it does, and the event it leaves. Every
// change to the standing list is one, and EditBill is several.
type billStep struct {
	action string
	apply  func(tx *gorm.DB, actor Actor, row *storage.Bill) error
}

// EditBill makes a Bill what spec says, in one go: a refusal of any part leaves all of it as it
// was. Each part that differs leaves its own event, and the rest leave none.
func (t *Tracker) EditBill(actor Actor, billID int64, spec BillSpec) error {
	return t.changeBill(actor, billID,
		rename(spec.Name),
		moveToSection(spec.Section),
		changeChannel(spec.Channel, spec.CardName),
		setCardLast4(spec.CardLast4),
		setDueDay(spec.DueDay, spec.DueNextMonth),
		setAutoDebited(spec.AutoDebited),
	)
}

// rename gives a Bill a new name. The name is read live wherever a Payable is shown,
// so every month renames with it — including the months already settled, which is what
// the household wants: the thing being paid did not change, only what it is called.
func rename(name string) billStep {
	name = strings.TrimSpace(name)
	return billStep{"bill.rename",
		func(tx *gorm.DB, _ Actor, row *storage.Bill) error {
			if name == "" {
				return domain.ErrNameRequired
			}
			taken, err := storage.FindActiveBillByName(tx, name)
			if err != nil {
				return err
			}
			if taken != nil && taken.ID != row.ID {
				return fmt.Errorf("%w: %s", ErrBillExists, taken.Name)
			}

			was := row.Name
			row.Name = name
			if was == name {
				return nil
			}
			// A Bill charged to a card names that card by name, in the standing list and
			// in every Payable snapshot, so a rename has to reach both or the charge
			// points at a card that is gone.
			return storage.RenameCardName(tx, was, name)
		}}
}

// moveToSection lists a Bill under a different Section, at the end of it. The Section is read
// live like the name, so every month is subtotalled with the Bill there at once.
func moveToSection(sectionName string) billStep {
	return billStep{"bill.move_section",
		func(tx *gorm.DB, _ Actor, row *storage.Bill) error {
			section, err := storage.FindSectionByName(tx, sectionName)
			if err != nil {
				return err
			}
			if section == nil {
				return fmt.Errorf("%w: %s", ErrSectionUnknown, strings.TrimSpace(sectionName))
			}
			if section.ID == row.SectionID {
				return nil
			}
			order, err := storage.NextBillOrder(tx, section.ID)
			if err != nil {
				return err
			}
			row.SectionID, row.DisplayOrder = section.ID, order
			return nil
		}}
}

// changeChannel changes who pays a Bill and out of which account. Unlike the name, the
// channel is a snapshot on each Payable, because which account settled a bill last March
// is a fact about March; so only the unpaid Payables follow the change, each refitted to
// the Transfers of the account it has just moved to. Paid ones keep theirs.
func changeChannel(channel domain.Channel, cardName string) billStep {
	cardName = strings.TrimSpace(cardName)
	return billStep{"bill.change_channel",
		func(tx *gorm.DB, actor Actor, row *storage.Bill) error {
			if err := domain.ValidateBill(row.Name, channel, cardName); err != nil {
				return err
			}
			row.Channel, row.CardName = string(channel), orNull(cardName)

			unpaid, err := unpaidOpenPayables(tx, row.ID)
			if err != nil {
				return err
			}
			for _, p := range unpaid {
				line := toDomainPayable(storage.PayableLine{Payable: p, BillName: row.Name})
				if _, err := followBill(tx, actor, line, row); err != nil {
					return err
				}
			}
			return nil
		}}
}

// followBill moves an unpaid Payable onto its Bill's Payment Channel, if it is not there. The
// event it leaves is not a payable.* event, so a bill's Undo passes over it: Undo takes
// back what someone did to that bill, not where the household decided to pay it from.
func followBill(tx *gorm.DB, actor Actor, p domain.Payable, bill *storage.Bill) (domain.Payable, error) {
	moved := p
	moved.Channel, moved.CardName = domain.Channel(bill.Channel), toDomainBill(*bill).CardName
	if moved.Channel == p.Channel && moved.CardName == p.CardName {
		return p, nil
	}
	sent, err := transferSent(tx, moved)
	if err != nil {
		return p, err
	}
	moved = domain.FitToTransfers(moved, sent)
	if err := storage.SetPayableChannel(tx, p.ID, bill.Channel, bill.CardName, string(moved.Status)); err != nil {
		return p, err
	}
	return moved, appendEvent(tx, actor, "bill.repoint", event{
		before:    channelState(p),
		after:     channelState(moved),
		cycleID:   &p.CycleID,
		billID:    &p.BillID,
		payableID: &p.ID,
	})
}

// channelState is what a bill.repoint event records: where a Payable is paid from and
// where that leaves it.
func channelState(p domain.Payable) map[string]any {
	return map[string]any{"channel": p.Channel, "card_name": orNull(p.CardName), "status": p.Status}
}

// setCardLast4 records the four digits printed on a card, or clears them with "". They are
// read live wherever the Bill is shown, so a card reissued with new digits shows them on
// past months too.
func setCardLast4(last4 string) billStep {
	last4 = strings.TrimSpace(last4)
	return billStep{"bill.card_last4",
		func(_ *gorm.DB, _ Actor, row *storage.Bill) error {
			row.CardLast4 = orNull(last4)
			return domain.ValidateCardLast4(last4)
		}}
}

// setDueDay records the day of the month a Bill falls due, or clears it with 0.
func setDueDay(day int, nextMonth bool) billStep {
	return billStep{"bill.due_day",
		func(_ *gorm.DB, _ Actor, row *storage.Bill) error {
			row.DueDay, row.DueNextMonth = orNull(day), nextMonth
			return domain.ValidateDueDay(day)
		}}
}

func setAutoDebited(autoDebited bool) billStep {
	return billStep{"bill.auto_debited",
		func(_ *gorm.DB, _ Actor, row *storage.Bill) error {
			row.AutoDebited = autoDebited
			return nil
		}}
}

// ReorderBill moves a Bill up or down within its Section, renumbering the Section so that
// the order has no gaps left to trip over. The order is read live, so every month shifts at
// once.
func (t *Tracker) ReorderBill(actor Actor, billID int64, to domain.Placement) error {
	return t.changeBill(actor, billID, billStep{"bill.reorder",
		func(tx *gorm.DB, _ Actor, row *storage.Bill) error {
			listed, err := storage.ListSectionBills(tx, row.SectionID)
			if err != nil {
				return err
			}
			at := indexOfBill(listed, row.ID)
			if at < 0 {
				return nil
			}

			for i, bill := range domain.Reorder(listed, at, to.Index(at, len(listed))) {
				order := i + 1
				if bill.ID == row.ID {
					row.DisplayOrder = order
					continue
				}
				if bill.DisplayOrder == order {
					continue
				}
				if err := storage.SetBillOrder(tx, bill.ID, order); err != nil {
					return err
				}
			}
			return nil
		}})
}

func indexOfBill(bills []storage.Bill, id int64) int {
	for i, bill := range bills {
		if bill.ID == id {
			return i
		}
	}
	return -1
}

// ArchiveBill takes a Bill off the standing list. Its unpaid lines are withdrawn from the
// open months, because a bill nobody owes should not sit on a Board waiting for a figure;
// the months it was paid in keep it exactly as they recorded it, and so does its history.
// Withdrawing the last unpaid line settles that month, which is why the Cycles are
// re-settled afterwards.
//
// A withdrawn line is hidden rather than deleted. The row is what the audit trail hangs
// off, and keeping it is what lets a restore hand back the figure that was already
// entered rather than ask for it again.
func (t *Tracker) ArchiveBill(actor Actor, billID int64) error {
	return t.changeBill(actor, billID, billStep{"bill.archive",
		func(tx *gorm.DB, actor Actor, row *storage.Bill) error {
			withdrawn, err := unpaidOpenPayables(tx, row.ID)
			if err != nil {
				return err
			}
			for _, p := range withdrawn {
				if err := appendEvent(tx, actor, "bill.unlist", event{
					before:    stateOf(toDomainPayable(storage.PayableLine{Payable: p, BillName: row.Name})),
					cycleID:   &p.CycleID,
					billID:    &p.BillID,
					payableID: &p.ID,
					note:      row.Name,
				}); err != nil {
					return err
				}
			}

			archivedAt := time.Now().UTC()
			row.ArchivedAt = &archivedAt
			return nil
		}})
}

// RestoreBill puts an archived Bill back on the standing list. The lines archiving
// withdrew come back as they were, figures and all, and any open month that has none —
// one opened while the Bill was away — gets a blank one, exactly as adding it afresh
// would. A month that closed only because its line was withdrawn owes something again,
// so it is reopened.
func (t *Tracker) RestoreBill(actor Actor, billID int64) error {
	return t.changeBill(actor, billID, billStep{"bill.restore",
		func(tx *gorm.DB, actor Actor, row *storage.Bill) error {
			taken, err := storage.FindActiveBillByName(tx, row.Name)
			if err != nil {
				return err
			}
			if taken != nil {
				return fmt.Errorf("%w: %s", ErrBillExists, taken.Name)
			}
			row.ArchivedAt = nil

			back, err := unpaidOpenPayables(tx, row.ID)
			if err != nil {
				return err
			}
			for _, p := range back {
				if err := appendEvent(tx, actor, "bill.relist", event{
					after:     stateOf(toDomainPayable(storage.PayableLine{Payable: p, BillName: row.Name})),
					cycleID:   &p.CycleID,
					billID:    &p.BillID,
					payableID: &p.ID,
					note:      row.Name,
				}); err != nil {
					return err
				}
			}

			cycles, err := storage.ListOpenCycles(tx)
			if err != nil {
				return err
			}
			for _, cycle := range cycles {
				existing, err := storage.FindPayableForBill(tx, cycle.ID, row.ID)
				if err != nil {
					return err
				}
				if existing != nil {
					continue
				}
				if err := createDuePayable(tx, cycle.ID, *row); err != nil {
					return err
				}
			}
			return nil
		}})
}

// unpaidOpenPayables are a Bill's lines in months still open that nobody has settled:
// the ones archiving withdraws and restoring hands back.
func unpaidOpenPayables(tx *gorm.DB, billID int64) ([]storage.Payable, error) {
	payables, err := storage.OpenPayablesForBill(tx, billID)
	if err != nil {
		return nil, err
	}
	unpaid := make([]storage.Payable, 0, len(payables))
	for _, p := range payables {
		if domain.Status(p.Status) != domain.StatusPaid {
			unpaid = append(unpaid, p)
		}
	}
	return unpaid, nil
}

// changeBill is the shape every change to the standing list shares: read the Bill, apply
// each step and whatever it reaches into, write it, leave an event for each step that
// changed something, then settle the open Cycles, since a change to the list can be the
// thing that finishes a month.
//
// An archived Bill is refused, apart from the restore that brings it back: it is kept for
// what it says about the months it was paid in, and editing it would rewrite those.
func (t *Tracker) changeBill(actor Actor, billID int64, steps ...billStep) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	restoring := steps[0].action == "bill.restore"
	return t.db.Transaction(func(tx *gorm.DB) error {
		row, err := storage.FindBill(tx, billID)
		if err != nil {
			return err
		}
		if row == nil {
			return fmt.Errorf("%w: %d", ErrBillUnknown, billID)
		}
		switch {
		case row.Archived() && !restoring:
			return fmt.Errorf("%w: %s", ErrBillArchived, row.Name)
		case !row.Archived() && restoring:
			return fmt.Errorf("%w: %s", ErrBillActive, row.Name)
		}

		for _, step := range steps {
			before := toDomainBill(*row)
			if err := step.apply(tx, actor, row); err != nil {
				return err
			}
			after := toDomainBill(*row)
			if before == after {
				continue
			}
			if err := storage.UpdateBill(tx, row); err != nil {
				return err
			}
			if err := appendEvent(tx, actor, step.action, event{
				before: before, after: after, billID: &row.ID,
			}); err != nil {
				return err
			}
		}

		open, err := storage.ListOpenCycles(tx)
		if err != nil {
			return err
		}
		cycleIDs := make([]int64, len(open))
		for i, cycle := range open {
			cycleIDs[i] = cycle.ID
		}
		// Only a restore can change what an already closed month owes, by handing back a
		// line that was withdrawn from it. Every other change reaches the open months
		// alone, so there is nothing to re-settle beyond them.
		if restoring {
			held, err := storage.CyclesWithBill(tx, row.ID)
			if err != nil {
				return err
			}
			cycleIDs = append(cycleIDs, held...)
		}
		// Settling a Cycle twice is harmless: the second time finds nothing to do.
		for _, id := range cycleIDs {
			if _, err := settleCycle(tx, actor, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReorderSection moves a Section within the display order, renumbering the lot so the order
// has no gaps. The order is read live, so every month is subtotalled in it at once.
func (t *Tracker) ReorderSection(actor Actor, name string, to domain.Placement) (domain.Section, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var moved domain.Section
	err := t.db.Transaction(func(tx *gorm.DB) error {
		section, err := storage.FindSectionByName(tx, name)
		if err != nil {
			return err
		}
		if section == nil {
			return fmt.Errorf("%w: %s", ErrSectionUnknown, strings.TrimSpace(name))
		}
		listed, err := storage.ListSections(tx)
		if err != nil {
			return err
		}
		at := indexOfSection(listed, section.ID)
		if at < 0 {
			return nil
		}

		before := toDomainSection(*section)
		for i, row := range domain.Reorder(listed, at, to.Index(at, len(listed))) {
			order := i + 1
			if row.DisplayOrder != order {
				if err := storage.SetSectionOrder(tx, row.ID, order); err != nil {
					return err
				}
			}
			if row.ID == section.ID {
				row.DisplayOrder = order
				moved = toDomainSection(row)
			}
		}
		return appendEvent(tx, actor, "section.reorder", event{
			before: before, after: moved, note: section.Name,
		})
	})
	if err != nil {
		return domain.Section{}, err
	}
	return moved, nil
}

func indexOfSection(sections []storage.Section, id int64) int {
	for i, section := range sections {
		if section.ID == id {
			return i
		}
	}
	return -1
}
