package web

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// boardPage is one Cycle as the Board shows it.
type boardPage struct {
	Snap   domain.Snapshot
	Groups []boardGroup
	// Previous and Next are the nearest Cycles either side, nil where there is none.
	Previous, Next *domain.Month
	// OtherOpen are the other Cycles that still have something unpaid.
	OtherOpen []openCycle
}

type boardGroup struct {
	domain.BoardGroup
	Heading string
	Rows    []boardRow
}

// boardRow is a Payable with what the page works out from today's date.
type boardRow struct {
	domain.Payable
	Initial string
	// Tint picks one of the badge colours in app.css.
	Tint    int64
	When    string
	Overdue bool
}

type openCycle struct {
	Month  domain.Month
	Unpaid int
}

func (s *server) currentBoard(w http.ResponseWriter, r *http.Request) {
	snap, err := s.tracker.CurrentSnapshot()
	if errors.Is(err, tracker.ErrNoCycle) {
		s.message(w, r, http.StatusOK, "No month is open yet",
			"Each month opens by itself on the 1st, with every Bill on the list and its amount blank.")
		return
	}
	s.showBoard(w, r, snap, err)
}

func (s *server) monthBoard(w http.ResponseWriter, r *http.Request) {
	month, err := domain.ParseMonth(r.PathValue("month"))
	var snap domain.Snapshot
	if err == nil {
		snap, err = s.tracker.MonthSnapshot(month)
	}
	if errors.Is(err, domain.ErrMonthInvalid) || errors.Is(err, tracker.ErrCycleUnknown) {
		s.message(w, r, http.StatusNotFound, "No such month", "That month has not been opened.")
		return
	}
	s.showBoard(w, r, snap, err)
}

// showBoard renders the Board of snap, or the error that came of reading it.
func (s *server) showBoard(w http.ResponseWriter, r *http.Request, snap domain.Snapshot, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	months, err := s.tracker.Months()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	open, err := s.tracker.OpenSnapshots()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	month := snap.Cycle.Month
	s.render(w, r, http.StatusOK, "board", month.Title(), newBoardPage(snap, months, open, s.now()))
}

// newBoardPage lays out snap as it stands at now. months are every Cycle's, oldest first, and
// open is every open Cycle.
func newBoardPage(snap domain.Snapshot, months []domain.Month, open []domain.Snapshot, now time.Time) boardPage {
	page := boardPage{Snap: snap}

	at := slices.Index(months, snap.Cycle.Month)
	if at > 0 {
		page.Previous = &months[at-1]
	}
	if at >= 0 && at+1 < len(months) {
		page.Next = &months[at+1]
	}
	for _, other := range open {
		unpaid := len(other.Payables) - other.PaidCount()
		if other.Cycle.ID != snap.Cycle.ID && unpaid > 0 {
			page.OtherOpen = append(page.OtherOpen, openCycle{Month: other.Cycle.Month, Unpaid: unpaid})
		}
	}

	for _, group := range snap.BoardGroups() {
		heading := "Kevin pays"
		if group.Channel.IsSheena() {
			heading = strings.Replace(group.Channel.Label(), " ", " · ", 1)
		}
		rows := make([]boardRow, len(group.Payables))
		for i, p := range group.Payables {
			rows[i] = newBoardRow(p, snap.Cycle.Month, now)
		}
		page.Groups = append(page.Groups, boardGroup{BoardGroup: group, Heading: heading, Rows: rows})
	}
	return page
}

// badgeTints is how many .tint-N classes app.css has.
const badgeTints = 8

func newBoardRow(p domain.Payable, month domain.Month, now time.Time) boardRow {
	first, _ := utf8.DecodeRuneInString(p.BillName)
	row := boardRow{Payable: p, Initial: string(unicode.ToUpper(first)), Tint: p.BillID % badgeTints}

	due := p.DueDate(month)
	var parts []string
	switch {
	case due.IsZero():
		parts = append(parts, "no due date")
	case p.AutoDebited:
		parts = append(parts, "debits "+due.Format("2 Jan"))
	default:
		parts = append(parts, "due "+due.Format("2 Jan"))
	}
	if !due.IsZero() && !p.Paid() {
		days := daysUntil(due, now)
		row.Overdue = days < 0
		if near := nearness(days); near != "" {
			parts = append(parts, near)
		}
	}
	if p.AutoDebited {
		parts = append(parts, "Relay")
	}
	if p.Channel == domain.ChargedToCard {
		parts = append(parts, "charged to "+p.CardName)
	}
	row.When = strings.Join(parts, " · ")
	return row
}

// daysUntil counts the days from now's date in Manila to due, below zero once due has gone by.
func daysUntil(due, now time.Time) int {
	year, month, day := now.In(domain.Manila).Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, domain.Manila)
	return int(due.Sub(today) / (24 * time.Hour))
}

// nearness says how far off a Due date is, or nothing when it is over a week away: then the
// date alone is easier to read.
func nearness(days int) string {
	switch {
	case days == -1:
		return "1 day overdue"
	case days < 0:
		return fmt.Sprintf("%d days overdue", -days)
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days <= 7:
		return fmt.Sprintf("in %d days", days)
	}
	return ""
}
