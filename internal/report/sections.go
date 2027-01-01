package report

import "github.com/kevin-jake/bills-bot/internal/domain"

// SectionTotal is what one Section came to in one Cycle.
type SectionTotal struct {
	Name string
	// Total leaves out charges to a card, as Snapshot.Billed does, so that the Sections add up
	// to the month. OnCards sums those.
	Total   domain.Tally
	OnCards domain.Tally
	// Percent is how long the Section's bar is, against the largest Section's.
	Percent float64
}

// SectionTotals subtotals a Cycle by Section, in display order.
func SectionTotals(snap domain.Snapshot) []SectionTotal {
	var totals []SectionTotal
	var most int64
	for _, group := range snap.SectionGroups() {
		total := SectionTotal{Name: group.Section.Name}
		for _, p := range group.Payables {
			if p.Channel == domain.ChargedToCard {
				total.OnCards.Add(p)
			} else {
				total.Total.Add(p)
			}
		}
		most = max(most, total.Total.Cents)
		totals = append(totals, total)
	}
	for i := range totals {
		if most > 0 {
			totals[i].Percent = tenths(100 * float64(totals[i].Total.Cents) / float64(most))
		}
	}
	return totals
}
