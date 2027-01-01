package domain_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBoardGroups(t *testing.T) {
	due, paid := domain.StatusDue, domain.StatusPaid
	snap := domain.Snapshot{
		Cycle: domain.Cycle{Month: domain.Month{Year: 2027, Month: time.January}},
		Payables: []domain.Payable{
			{BillName: "Car", Channel: domain.SheenaPSBank, DueDay: 19, AmountCents: cents(100), Status: due},
			{BillName: "Card", Channel: domain.SheenaBDO, DueDay: 5, DueNextMonth: true, AmountCents: cents(200), Status: due},
			{BillName: "Settled", Channel: domain.SheenaBDO, DueDay: 1, AmountCents: cents(300), Status: paid},
			{BillName: "Loan", Channel: domain.SheenaBDO, DueDay: 25, Status: due},
			{BillName: "No day", Channel: domain.KevinDirect, AmountCents: cents(400), Status: due},
			{BillName: "Power", Channel: domain.KevinDirect, DueDay: 15, Status: due},
			{BillName: "Internet", Channel: domain.ChargedToCard, DueDay: 5, AmountCents: cents(500), Status: due},
		},
		Transfers: []domain.Transfer{{Channel: domain.SheenaBDO, SentCents: 450}},
	}

	groups := snap.BoardGroups()

	names := map[domain.Channel][]string{}
	var order []domain.Channel
	for _, g := range groups {
		order = append(order, g.Channel)
		for _, p := range g.Payables {
			names[g.Channel] = append(names[g.Channel], p.BillName)
		}
	}
	assert.Equal(t, []domain.Channel{domain.KevinDirect, domain.SheenaBDO, domain.SheenaPSBank}, order,
		"nothing is on BPI, and a charge to a card has no group of its own")
	assert.Equal(t, []string{"Internet", "Power", "No day"}, names[domain.KevinDirect])
	assert.Equal(t, []string{"Loan", "Card", "Settled"}, names[domain.SheenaBDO],
		"next month's Due date comes after this month's, and Paid comes last")

	assert.Equal(t, domain.Tally{Cents: 400, Unknown: 1, Count: 2}, groups[0].Total)
	assert.Equal(t, domain.Tally{Cents: 500, Count: 1}, groups[0].OnCards)
	assert.Nil(t, groups[0].Transfer)
	assert.Equal(t, domain.Tally{Cents: 500, Unknown: 1, Count: 3}, groups[1].Total)

	require.NotNil(t, groups[1].Transfer)
	assert.Equal(t, int64(0), groups[1].Transfer.Surplus())
	assert.Equal(t, int64(50), groups[1].Transfer.Shortfall())
	require.NotNil(t, groups[2].Transfer)
	assert.Nil(t, groups[2].Transfer.Sent)
	assert.Zero(t, groups[2].Transfer.Shortfall(), "not sent is said as such, not as a shortfall")
}
