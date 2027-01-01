package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// PayDay is the day of the month the household aims to pay everything still unpaid.
const PayDay = 15

// reminderHour is when every Reminder fires, in Manila.
const reminderHour = 8

// Reminder is one thing the household is told about Payables that are still unpaid. ID is
// the same every time the schedule is worked out, so a phone can replace what it already
// has. Title and Body are plain text.
type Reminder struct {
	ID    string
	At    time.Time
	Title string
	Body  string
}

// Reminders works out every Reminder due from from up to but not including until, soonest
// first: one on each Pay day listing everything unpaid, and one for each unpaid Payable
// three days before its Due date, the day before, and on the day. Closed Cycles and Paid
// Payables cause none.
func Reminders(snaps []Snapshot, from, until time.Time) []Reminder {
	type line struct {
		payable Payable
		month   Month
		due     time.Time
	}
	var unpaid []line
	for _, snap := range snaps {
		if snap.Cycle.Closed() {
			continue
		}
		for _, p := range snap.Payables {
			if !p.Paid() {
				unpaid = append(unpaid, line{p, snap.Cycle.Month, p.DueDate(snap.Cycle.Month)})
			}
		}
	}
	if len(unpaid) == 0 {
		return nil
	}
	slices.SortStableFunc(unpaid, func(a, b line) int { return CompareDueDates(a.due, b.due) })

	var reminders []Reminder
	add := func(id string, day time.Time, title, body string) {
		at := day.Add(reminderHour * time.Hour)
		if !at.Before(from) && at.Before(until) {
			reminders = append(reminders, Reminder{ID: id, At: at, Title: title, Body: body})
		}
	}

	title := fmt.Sprintf("Pay day: %d bills unpaid", len(unpaid))
	if len(unpaid) == 1 {
		title = "Pay day: 1 bill unpaid"
	}
	lines := make([]string, len(unpaid))
	for i, l := range unpaid {
		lines[i] = payDayLine(l.payable, l.month, l.due)
	}
	for month := MonthOf(from); month.Start().Before(until); month = month.Next() {
		day := DueDate(month, PayDay)
		add("payday:"+day.Format(time.DateOnly), day, title, strings.Join(lines, "\n"))
	}

	for _, l := range unpaid {
		if l.due.IsZero() {
			continue
		}
		for _, before := range []int{3, 1, 0} {
			title, body := dueReminder(l.payable, l.due, before)
			add(fmt.Sprintf("due:%d:%d", l.payable.ID, before), l.due.AddDate(0, 0, -before), title, body)
		}
	}

	slices.SortStableFunc(reminders, func(a, b Reminder) int { return a.At.Compare(b.At) })
	return reminders
}

// CompareDueDates orders Due dates soonest first. The zero time, which is no Due date at
// all, comes last: it cannot be late on any particular morning.
func CompareDueDates(a, b time.Time) int {
	switch {
	case a.IsZero() && !b.IsZero():
		return 1
	case b.IsZero() && !a.IsZero():
		return -1
	}
	return a.Compare(b)
}

func payDayLine(p Payable, month Month, due time.Time) string {
	when := "no due date, " + month.Short()
	switch {
	case due.IsZero():
	case p.AutoDebited:
		when = "Relay before the bank collects on " + due.Format("2 Jan")
	default:
		when = "due " + due.Format("2 Jan")
	}
	return p.DisplayName() + " · " + reminderAmount(p) + " · " + when
}

// dueReminder words the Reminder sent a number of days before one Payable's Due date. The
// household never pays an Auto-debited Bill, so that one asks for the Relay instead.
func dueReminder(p Payable, due time.Time, before int) (title, body string) {
	when := "today"
	switch before {
	case 0:
	case 1:
		when = "tomorrow"
	default:
		when = fmt.Sprintf("in %d days", before)
	}

	date := due.Format("2 Jan")
	if p.AutoDebited {
		return "Relay for " + p.DisplayName() + ": bank collects " + when,
			reminderAmount(p) + " · the Relay must land before the bank collects on " + date
	}
	return p.DisplayName() + " is due " + when, reminderAmount(p) + " · due " + date
}

func reminderAmount(p Payable) string {
	if !p.AmountKnown() {
		return "amount not entered yet"
	}
	return FormatPesos(*p.AmountCents)
}
