package web

import (
	"errors"
	"net/http"
	"slices"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/report"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// historyPage is what every Cycle came to.
type historyPage struct {
	// Chart is nil while no amount has been entered.
	Chart *report.Chart
	// Cycles are newest first.
	Cycles []domain.Snapshot
	// Shown is the Cycle that Sections subtotals, nil when there is no Cycle at all.
	Shown    *domain.Snapshot
	Sections []report.SectionTotal

	Bills, Archived []billRow
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	page, err := s.newHistoryPage(r.FormValue("month"))
	if errors.Is(err, domain.ErrMonthInvalid) || errors.Is(err, tracker.ErrCycleUnknown) {
		s.message(w, r, http.StatusNotFound, "No such month", "That month has not been opened.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "history", "History", page)
}

// newHistoryPage reads the history. chosen is the month to subtotal by Section, or empty for
// the newest with an amount.
func (s *server) newHistoryPage(chosen string) (historyPage, error) {
	var page historyPage
	snaps, err := s.tracker.AllSnapshots()
	if err != nil {
		return page, err
	}
	list, err := s.tracker.BillList()
	if err != nil {
		return page, err
	}
	all, err := s.tracker.AllBills()
	if err != nil {
		return page, err
	}
	logos, err := s.logos.all()
	if err != nil {
		return page, err
	}

	points := make([]report.Point, len(snaps))
	for i, snap := range snaps {
		points[i] = report.Point{Month: snap.Cycle.Month, Tally: snap.Billed()}
	}
	page.Chart = report.NewChart("What the Bills came to", points)
	slices.Reverse(snaps)
	page.Cycles = snaps
	if page.Shown, err = cycleToShow(snaps, chosen); err != nil {
		return page, err
	}
	if page.Shown != nil {
		page.Sections = report.SectionTotals(*page.Shown)
	}

	for _, listed := range list {
		for _, bill := range listed.Bills {
			page.Bills = append(page.Bills, newBillRow(bill, logos))
		}
	}
	for _, bill := range all {
		if bill.Archived {
			page.Archived = append(page.Archived, newBillRow(bill, logos))
		}
	}
	return page, nil
}

// cycleToShow finds the chosen month among snaps, which are newest first. With none chosen it
// is the newest with an amount, or else the newest, or nil when there are none.
func cycleToShow(snaps []domain.Snapshot, chosen string) (*domain.Snapshot, error) {
	if chosen != "" {
		month, err := domain.ParseMonth(chosen)
		if err != nil {
			return nil, err
		}
		for i := range snaps {
			if snaps[i].Cycle.Month == month {
				return &snaps[i], nil
			}
		}
		return nil, tracker.ErrCycleUnknown
	}
	for i := range snaps {
		if snaps[i].Billed().Entered() {
			return &snaps[i], nil
		}
	}
	if len(snaps) == 0 {
		return nil, nil
	}
	return &snaps[0], nil
}

// billHistoryPage is one Bill by month.
type billHistoryPage struct {
	Bill  domain.Bill
	Badge badge
	// Chart is nil while no amount has been entered.
	Chart *report.Chart
	// Average is over the Counted months that have an amount.
	Average int64
	Counted int
	Entries []domain.HistoryEntry
}

func (s *server) billHistory(w http.ResponseWriter, r *http.Request) {
	page, err := s.newBillHistoryPage(r)
	if errors.Is(err, tracker.ErrBillUnknown) {
		s.message(w, r, http.StatusNotFound, "No such Bill", "That Bill is not on the list.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "bill-history", page.Bill.DisplayName()+", history", page)
}

func (s *server) newBillHistoryPage(r *http.Request) (billHistoryPage, error) {
	bill, _, err := s.readBill(r)
	if err != nil {
		return billHistoryPage{}, err
	}
	history, err := s.tracker.History(bill.ID, -1) // SQLite reads a negative limit as none
	if err != nil {
		return billHistoryPage{}, err
	}
	logos, err := s.logos.all()
	if err != nil {
		return billHistoryPage{}, err
	}

	page := billHistoryPage{Bill: bill, Badge: newBadge(bill.ID, bill.Name, logos), Entries: history.Entries}
	page.Average, page.Counted = history.Average()
	points := make([]report.Point, len(history.Entries))
	for i, entry := range history.Entries {
		point := &points[len(points)-1-i]
		point.Month = entry.Month
		point.Tally.Add(entry.Payable)
	}
	page.Chart = report.NewChart("What "+bill.DisplayName()+" came to", points)
	return page, nil
}

// download answers with a CSV of every Cycle, to be saved as filename.
func (s *server) download(filename string, write func([]domain.Snapshot, domain.Names) []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snaps, err := s.tracker.AllSnapshots()
		if err != nil {
			s.fail(w, r, err)
			return
		}
		names, err := s.tracker.ActorNames()
		if err != nil {
			s.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.Write(write(snaps, names))
	}
}
