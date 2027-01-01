package domain

import "time"

// Status is where a Payable stands within its Cycle. A Payable on one of Sheena's channels
// goes due → funded → paid; every other goes due → paid.
type Status string

const (
	StatusDue    Status = "due"
	StatusFunded Status = "funded"
	StatusPaid   Status = "paid"
)

// Cycle is one calendar month's copy of the Bill list.
type Cycle struct {
	ID       int64
	Month    Month
	OpenedAt time.Time
	ClosedAt *time.Time
}

// Closed reports whether every Payable in the Cycle has been paid and the Cycle put away.
func (c Cycle) Closed() bool { return c.ClosedAt != nil }

// Payable is one Bill's obligation within one Cycle. The channel and card are a snapshot
// taken when the Payable was created, so that a later change to the Bill does not rewrite
// how a past month was paid.
type Payable struct {
	ID        int64
	CycleID   int64
	BillID    int64
	BillName  string
	SectionID int64
	Channel   Channel
	CardName  string
	// CardLast4, DueDay, DueNextMonth and AutoDebited are read live from the Bill, like the
	// name: they describe the card or loan itself rather than what happened in this month.
	CardLast4    string
	DueDay       int
	DueNextMonth bool
	AutoDebited  bool
	// CorrectedDueDate is the Due date this month's statement gave, as midnight in Manila, or
	// the zero time while the Bill's Due day stands.
	CorrectedDueDate time.Time
	// AmountCents is nil while the amount is unknown. Zero is a real amount: nothing due.
	AmountCents *int64
	Status      Status
	PaidAt      *time.Time
	PaidBy      *int64
}

// AmountKnown reports whether an amount has been entered, zero included.
func (p Payable) AmountKnown() bool { return p.AmountCents != nil }

// Paid reports whether the Payable has been settled.
func (p Payable) Paid() bool { return p.Status == StatusPaid }

// DisplayName writes the Bill's name with its card's last four digits.
func (p Payable) DisplayName() string { return DisplayName(p.BillName, p.CardLast4) }

// DueDate is when the Payable of a Cycle for month falls due: the corrected date when there
// is one, otherwise the Bill's Due day in that month or the next. It is the zero time when
// there is neither.
func (p Payable) DueDate(month Month) time.Time {
	if !p.CorrectedDueDate.IsZero() {
		return p.CorrectedDueDate
	}
	if p.DueNextMonth {
		month = month.Next()
	}
	return DueDate(month, p.DueDay)
}

// Transfer is the money Kevin sent into one of Sheena's accounts for a Cycle.
type Transfer struct {
	ID        int64
	CycleID   int64
	Channel   Channel
	SentCents int64
	SentAt    time.Time
	SentBy    int64
}
