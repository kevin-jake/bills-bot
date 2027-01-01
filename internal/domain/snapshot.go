package domain

import "slices"

// Snapshot is a consistent view of one Cycle: everything the Board, the Reminders and the
// history need, read in one transaction. The sums are derived here rather than stored, so
// that no figure the household sees can drift from the Payables it is made of.
type Snapshot struct {
	Cycle Cycle
	// Sections are every Section in display order, whether or not the Cycle uses them.
	Sections []Section
	// Payables come in list order: by Section display order, then Bill display order.
	Payables  []Payable
	Transfers []Transfer
}

// Tally sums a set of Payables. Unknown amounts cannot be summed, so they are counted
// instead, which is what lets the Board say "₱19,570.14 (1 unknown)" rather than a
// figure that looks final but is not.
type Tally struct {
	Cents   int64
	Unknown int
	Count   int
}

// Add counts p into the tally.
func (t *Tally) Add(p Payable) {
	t.Count++
	if p.AmountCents == nil {
		t.Unknown++
		return
	}
	t.Cents += *p.AmountCents
}

// Entered reports whether any amount has been entered. Without one, Cents is zero only for
// want of anything to sum.
func (t Tally) Entered() bool { return t.Count > t.Unknown }

// SectionPayables is one Section and the Payables under it.
type SectionPayables struct {
	Section  Section
	Payables []Payable
}

// SectionGroups groups the Payables under their Sections in display order. A Section with no
// Payables in this Cycle is left out: an empty heading is noise.
func (s Snapshot) SectionGroups() []SectionPayables {
	bySection := make(map[int64][]Payable)
	for _, p := range s.Payables {
		bySection[p.SectionID] = append(bySection[p.SectionID], p)
	}

	groups := make([]SectionPayables, 0, len(s.Sections))
	for _, section := range s.Sections {
		if payables := bySection[section.ID]; len(payables) > 0 {
			groups = append(groups, SectionPayables{Section: section, Payables: payables})
		}
	}
	return groups
}

// PaidCount is how many Payables have been paid.
func (s Snapshot) PaidCount() int {
	paid := 0
	for _, p := range s.Payables {
		if p.Paid() {
			paid++
		}
	}
	return paid
}

// AllPaid reports whether nothing is left to pay, which is when a Cycle closes. A Cycle
// with no Payables at all has nothing left to pay either.
func (s Snapshot) AllPaid() bool {
	return s.PaidCount() == len(s.Payables)
}

// ToSettle sums what is left to pay: every unpaid Payable except those charged to a card. A
// charge already sits inside the balance of the card it lands on, and that card is itself a
// Bill here, so counting both would count the same money twice.
func (s Snapshot) ToSettle() Tally {
	var tally Tally
	for _, p := range s.Payables {
		if p.Channel != ChargedToCard && !p.Paid() {
			tally.Add(p)
		}
	}
	return tally
}

// Billed sums what the Bills came to, Paid or not. Like ToSettle it leaves out charges to a
// card, which are already inside that card's balance.
func (s Snapshot) Billed() Tally {
	var tally Tally
	for _, p := range s.Payables {
		if p.Channel != ChargedToCard {
			tally.Add(p)
		}
	}
	return tally
}

// TransferLine compares what one of Sheena's accounts needs for the Cycle with what was
// sent into it.
type TransferLine struct {
	Channel Channel
	// Need sums every Payable on the channel, paid or not: it is what the account needed
	// for the month as a whole.
	Need Tally
	// Sent is nil until Kevin records a Transfer.
	Sent *Transfer
}

// Tentative reports whether Need is not final yet, because an amount is still unknown.
func (l TransferLine) Tentative() bool { return l.Need.Unknown > 0 }

// Surplus is how much more than needed was sent, or zero.
func (l TransferLine) Surplus() int64 {
	if l.Sent == nil {
		return 0
	}
	return max(l.Sent.SentCents-l.Need.Cents, 0)
}

// Shortfall is how much less than needed was sent, or zero. A Transfer not sent at all is not
// a shortfall.
func (l TransferLine) Shortfall() int64 {
	if l.Sent == nil {
		return 0
	}
	return max(l.Need.Cents-l.Sent.SentCents, 0)
}

// TransferLines returns one line per Sheena channel that has a Payable in the Cycle, in
// channel order.
func (s Snapshot) TransferLines() []TransferLine {
	var lines []TransferLine
	for _, channel := range Channels() {
		if !channel.IsSheena() {
			continue
		}

		line := TransferLine{Channel: channel}
		for _, p := range s.Payables {
			if p.Channel == channel {
				line.Need.Add(p)
			}
		}
		if line.Need.Count == 0 {
			continue
		}

		for i := range s.Transfers {
			if s.Transfers[i].Channel == channel {
				line.Sent = &s.Transfers[i]
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// CashOut sums the Payables Kevin pays himself. It is the money that genuinely leaves the
// household this month: what Kevin sends into Sheena's accounts comes back as a charge on
// the UnionBank card, which is itself a Bill here, so adding those Transfers to the bills
// they pay for would count the same pesos twice.
func (s Snapshot) CashOut() Tally {
	var tally Tally
	for _, p := range s.Payables {
		if p.Channel == KevinDirect {
			tally.Add(p)
		}
	}
	return tally
}

// BoardGroup is one heading on the Board: one person's work from one account.
type BoardGroup struct {
	Channel Channel
	// Payables are the unpaid ones, soonest Due date first, then the Paid ones.
	Payables []Payable
	// Total sums the group whether Paid or not. It leaves out charges to a card, which are
	// already inside that card's balance; OnCards sums those.
	Total   Tally
	OnCards Tally
	// Transfer is nil for Kevin's group, which no Transfer funds.
	Transfer *TransferLine
}

// BoardGroups groups the Payables as the Board shows them: by Payment Channel, in channel
// order, with Bills charged to a card in Kevin's group. An empty group is left out.
func (s Snapshot) BoardGroups() []BoardGroup {
	byChannel := make(map[Channel][]Payable)
	for _, p := range s.Payables {
		channel := p.Channel
		if channel == ChargedToCard {
			channel = KevinDirect
		}
		byChannel[channel] = append(byChannel[channel], p)
	}
	transfers := make(map[Channel]*TransferLine)
	for _, line := range s.TransferLines() {
		transfers[line.Channel] = &line
	}

	var groups []BoardGroup
	for _, channel := range Channels() {
		payables := byChannel[channel]
		if len(payables) == 0 {
			continue
		}
		slices.SortStableFunc(payables, func(a, b Payable) int {
			switch {
			case a.Paid() && !b.Paid():
				return 1
			case b.Paid() && !a.Paid():
				return -1
			}
			return CompareDueDates(a.DueDate(s.Cycle.Month), b.DueDate(s.Cycle.Month))
		})

		group := BoardGroup{Channel: channel, Payables: payables, Transfer: transfers[channel]}
		for _, p := range payables {
			if p.Channel == ChargedToCard {
				group.OnCards.Add(p)
			} else {
				group.Total.Add(p)
			}
		}
		groups = append(groups, group)
	}
	return groups
}

// SectionName names the Section a Payable is listed under, or empty when the Cycle was
// read without its Sections.
func (s Snapshot) SectionName(sectionID int64) string {
	for _, section := range s.Sections {
		if section.ID == sectionID {
			return section.Name
		}
	}
	return ""
}
