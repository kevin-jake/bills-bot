package domain_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func at8(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 8, 0, 0, 0, domain.Manila)
}

// outstanding is two open Cycles and a closed one, with one Payable of each kind.
func outstanding() []domain.Snapshot {
	amount, closedAt := int64(123450), at8(2026, time.December, 1)
	return []domain.Snapshot{
		{
			Cycle:    domain.Cycle{ID: 1, Month: domain.Month{Year: 2026, Month: time.November}, ClosedAt: &closedAt},
			Payables: []domain.Payable{{ID: 1, BillName: "Withdrawn", DueDay: 20, Status: domain.StatusDue}},
		},
		{
			Cycle: domain.Cycle{ID: 2, Month: domain.Month{Year: 2026, Month: time.December}},
			Payables: []domain.Payable{
				{ID: 2, BillName: "Bahay", Status: domain.StatusDue, AmountCents: &amount},
				{ID: 3, BillName: "JCB", CardLast4: "1234", DueDay: 5, DueNextMonth: true, Status: domain.StatusDue},
			},
		},
		{
			Cycle: domain.Cycle{ID: 3, Month: domain.Month{Year: 2027, Month: time.January}},
			Payables: []domain.Payable{
				{ID: 4, BillName: "Home Loan", DueDay: 18, AutoDebited: true, Status: domain.StatusFunded, AmountCents: &amount},
				{ID: 5, BillName: "Water", DueDay: 10, Status: domain.StatusPaid, AmountCents: &amount},
			},
		},
	}
}

func TestRemindersCoverPayDayAndEachDueDate(t *testing.T) {
	got := domain.Reminders(outstanding(), at8(2027, time.January, 1), at8(2027, time.February, 1))

	assert.Equal(t, []domain.Reminder{
		{ID: "due:3:3", At: at8(2027, time.January, 2), Title: "JCB ••1234 is due in 3 days",
			Body: "amount not entered yet · due 5 Jan"},
		{ID: "due:3:1", At: at8(2027, time.January, 4), Title: "JCB ••1234 is due tomorrow",
			Body: "amount not entered yet · due 5 Jan"},
		{ID: "due:3:0", At: at8(2027, time.January, 5), Title: "JCB ••1234 is due today",
			Body: "amount not entered yet · due 5 Jan"},
		{ID: "payday:2027-01-15", At: at8(2027, time.January, 15), Title: "Pay day: 3 bills unpaid",
			Body: "JCB ••1234 · amount not entered yet · due 5 Jan\n" +
				"Home Loan · ₱1,234.50 · Relay before the bank collects on 18 Jan\n" +
				"Bahay · ₱1,234.50 · no due date, Dec 2026"},
		{ID: "due:4:3", At: at8(2027, time.January, 15), Title: "Relay for Home Loan: bank collects in 3 days",
			Body: "₱1,234.50 · the Relay must land before the bank collects on 18 Jan"},
		{ID: "due:4:1", At: at8(2027, time.January, 17), Title: "Relay for Home Loan: bank collects tomorrow",
			Body: "₱1,234.50 · the Relay must land before the bank collects on 18 Jan"},
		{ID: "due:4:0", At: at8(2027, time.January, 18), Title: "Relay for Home Loan: bank collects today",
			Body: "₱1,234.50 · the Relay must land before the bank collects on 18 Jan"},
	}, got)
}

func TestRemindersKeepToTheWindow(t *testing.T) {
	ids := func(from, until time.Time) []string {
		var ids []string
		for _, r := range domain.Reminders(outstanding(), from, until) {
			ids = append(ids, r.ID)
		}
		return ids
	}

	assert.Equal(t, []string{"due:3:0", "payday:2027-01-15", "due:4:3"},
		ids(at8(2027, time.January, 5), at8(2027, time.January, 17)),
		"from is inside the window and until is not")
	assert.Equal(t, []string{"payday:2027-02-15", "payday:2027-03-15"},
		ids(at8(2027, time.January, 20), at8(2027, time.April, 1)),
		"what stays unpaid is listed on every pay day")
	assert.Equal(t, []string{"payday:2027-01-15", "due:4:3"},
		ids(at8(2027, time.January, 15).UTC(), at8(2027, time.January, 15).Add(time.Second)),
		"the window may be given in any zone")
}

func TestRemindersSayNothingWhenNothingIsOutstanding(t *testing.T) {
	snaps := outstanding()
	paid := []domain.Snapshot{snaps[0], {Cycle: snaps[2].Cycle, Payables: snaps[2].Payables[1:]}}

	assert.Empty(t, domain.Reminders(paid, at8(2027, time.January, 1), at8(2027, time.April, 1)))
	assert.Empty(t, domain.Reminders(nil, at8(2027, time.January, 1), at8(2027, time.April, 1)))
}

func TestPayDayReminderCountsASingleBill(t *testing.T) {
	got := domain.Reminders(outstanding()[2:], at8(2027, time.February, 1), at8(2027, time.March, 1))

	require.Len(t, got, 1)
	assert.Equal(t, "Pay day: 1 bill unpaid", got[0].Title)
}
