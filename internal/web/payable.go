package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// errNotADate answers an empty date, or one the browser did not write itself.
var errNotADate = errors.New("that is not a date; pick one from the calendar")

// mistake returns the status that answers an error a person can cause, or 0 when the error is
// the server's own.
func mistake(err error) int {
	for status, causes := range map[int][]error{
		http.StatusBadRequest: {errStatement},
		http.StatusNotFound: {
			domain.ErrMonthInvalid, tracker.ErrCycleUnknown, tracker.ErrPayableUnknown,
			tracker.ErrNotSheenaChannel, tracker.ErrChannelUnused, tracker.ErrBillUnknown,
		},
		http.StatusConflict: {
			domain.ErrAmountUnknown, domain.ErrAlreadyPaid, tracker.ErrCycleClosed, tracker.ErrNoCycle,
			tracker.ErrNothingToUndo, tracker.ErrChangedSince, tracker.ErrTransferUnknown,
			tracker.ErrBillExists, tracker.ErrSectionExists, tracker.ErrBillArchived, tracker.ErrBillActive,
		},
		http.StatusUnprocessableEntity: {
			domain.ErrAmountInvalid, domain.ErrAmountNegative, domain.ErrTransferEmpty,
			domain.ErrDueDateImplausible, errNotADate,
			domain.ErrNameRequired, domain.ErrChannelInvalid, domain.ErrCardNameRequired, domain.ErrLast4Invalid,
			domain.ErrDueDayInvalid, domain.ErrPlacementInvalid, tracker.ErrSectionUnknown,
			errCardUnknown, errNoLogo, errLogoType, errLogoSize,
		},
	} {
		for _, cause := range causes {
			if errors.Is(err, cause) {
				return status
			}
		}
	}
	return 0
}

// sentence writes an error the way a page says it.
func sentence(err error) string {
	text := err.Error()
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:] + "."
}

// payablePage is one Payable with everything that can be done to it.
type payablePage struct {
	boardRow
	Month  domain.Month
	Closed bool
	// Error is why the change just asked for was refused.
	Error string
	// Account is who pays the Bill, and from where.
	Account string
	// PaidByName is empty when nobody in particular did, or when it was never recorded.
	PaidByName string
	// Due and UsualDue are the zero time when the Bill has no Due day.
	Due, UsualDue     time.Time
	FirstDue, LastDue time.Time
	// Amount and Date are what the forms hold: what was just typed, or what stands.
	Amount, Date string
	// Earlier suggests an amount while there is none.
	Earlier *tracker.EarlierAmount
	// EarlierIsLastMonth says that Earlier is from the month right before.
	EarlierIsLastMonth bool
	// Last is what Undo would take back, nil when there is nothing.
	Last *tracker.LastChange
}

// UndoLabel names what Undo would take back.
func (p payablePage) UndoLabel() string {
	switch p.Last.Action {
	case "payable.set_amount":
		return "Undo the amount"
	case "payable.set_due_date":
		return "Undo the Due date"
	case "payable.mark_paid":
		if p.AutoDebited {
			return "Undo Relay sent"
		}
		return "Undo Paid"
	case "payable.record_statement":
		return "Undo what the statement said"
	case "payable.undo":
		return "Reverse the last Undo"
	}
	return "Undo the last change"
}

// pathPayable reads the Payable's id out of the path.
func pathPayable(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, tracker.ErrPayableUnknown
	}
	return id, nil
}

func (s *server) payable(w http.ResponseWriter, r *http.Request) {
	s.showPayable(w, r, nil)
}

// showPayable renders the page of the Payable in the path. refused is why the change just
// asked for was not made, or nil; what was typed then stays in its form.
func (s *server) showPayable(w http.ResponseWriter, r *http.Request, refused error) {
	status := http.StatusOK
	if refused != nil {
		if status = mistake(refused); status == 0 {
			s.fail(w, r, refused)
			return
		}
	}
	page, err := s.newPayablePage(r)
	if errors.Is(err, tracker.ErrPayableUnknown) {
		s.message(w, r, http.StatusNotFound, "No such Bill", sentence(tracker.ErrPayableUnknown))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if refused != nil {
		page.Error = sentence(refused)
	}
	s.render(w, r, status, "payable", page.BillName+", "+page.Month.Title(), page)
}

func (s *server) newPayablePage(r *http.Request) (payablePage, error) {
	id, err := pathPayable(r)
	if err != nil {
		return payablePage{}, err
	}
	p, snap, err := s.tracker.Payable(id)
	if err != nil {
		return payablePage{}, err
	}
	names, err := s.tracker.ActorNames()
	if err != nil {
		return payablePage{}, err
	}

	logos, err := s.logos.all()
	if err != nil {
		return payablePage{}, err
	}

	month := snap.Cycle.Month
	usual := p
	usual.CorrectedDueDate = time.Time{}
	page := payablePage{
		boardRow: newBoardRow(p, month, logos, s.now()),
		Month:    month,
		Closed:   snap.Cycle.Closed(),
		Account:  accountName(p.Channel),
		Due:      p.DueDate(month),
		UsualDue: usual.DueDate(month),
	}
	page.FirstDue, page.LastDue = domain.DueDateRange(month)
	if p.Channel == domain.ChargedToCard {
		page.Account = "Charged to " + p.CardName
	}
	if !p.AutoPaid() {
		page.PaidByName = names.Of(p.PaidBy)
	}
	if page.Last, err = s.tracker.LastChange(id); err != nil {
		return payablePage{}, err
	}

	if p.AmountKnown() {
		page.Amount = typedAmount(*p.AmountCents)
	} else {
		if page.Earlier, err = s.tracker.EarlierAmount(id); err != nil {
			return payablePage{}, err
		}
		page.EarlierIsLastMonth = page.Earlier != nil && page.Earlier.Month.Next() == month
	}
	if !page.Due.IsZero() {
		page.Date = page.Due.Format(time.DateOnly)
	}
	if typed, ok := posted(r, "amount"); ok {
		page.Amount = typed
	}
	if typed, ok := posted(r, "date"); ok {
		page.Date = typed
	}
	return page, nil
}

// posted returns a field of the form just sent, and whether the form had it at all.
func posted(r *http.Request, field string) (string, bool) {
	value := r.PostFormValue(field)
	return value, r.PostForm.Has(field)
}

// typedAmount writes an amount as an input holds it, which domain.ParseAmount reads back.
func typedAmount(cents int64) string {
	return strings.TrimPrefix(domain.FormatPesos(cents), "₱")
}

// changePayable answers a form about the Payable in the path: it makes the change and goes back
// to the Payable's row on the Board, or shows the form again with why not.
func (s *server) changePayable(change func(r *http.Request, id int64) (tracker.Change, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathPayable(r)
		var done tracker.Change
		if err == nil {
			done, err = change(r, id)
		}
		if err != nil {
			s.showPayable(w, r, err)
			return
		}
		backToBoard(w, r, done.Snap.Cycle.Month, fmt.Sprintf("payable-%d", id))
	}
}

// backToBoard sends the phone to month's Board, at the element with id anchor.
func backToBoard(w http.ResponseWriter, r *http.Request, month domain.Month, anchor string) {
	http.Redirect(w, r, fmt.Sprintf("/cycle/%s#%s", month, anchor), http.StatusSeeOther)
}

func (s *server) setAmount(r *http.Request, id int64) (tracker.Change, error) {
	cents, err := domain.ParseAmount(r.PostFormValue("amount"))
	if err != nil {
		return tracker.Change{}, err
	}
	return s.tracker.SetAmount(actorOf(r), id, cents)
}

func (s *server) setDueDate(r *http.Request, id int64) (tracker.Change, error) {
	date, err := time.ParseInLocation(time.DateOnly, r.PostFormValue("date"), domain.Manila)
	if err != nil {
		return tracker.Change{}, errNotADate
	}
	return s.tracker.SetDueDate(actorOf(r), id, date)
}

func (s *server) resetDueDate(r *http.Request, id int64) (tracker.Change, error) {
	return s.tracker.SetDueDate(actorOf(r), id, time.Time{})
}

func (s *server) markPaid(r *http.Request, id int64) (tracker.Change, error) {
	return s.tracker.MarkPaid(actorOf(r), id)
}

func (s *server) undo(r *http.Request, id int64) (tracker.Change, error) {
	seen, err := strconv.ParseInt(r.PostFormValue("change"), 10, 64)
	if err != nil || seen <= 0 {
		return tracker.Change{}, tracker.ErrChangedSince
	}
	return s.tracker.Undo(actorOf(r), id, seen)
}
