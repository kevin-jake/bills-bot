package web

import (
	"fmt"
	"net/http"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// transferPage is the Transfer into one of Sheena's accounts for one Cycle.
type transferPage struct {
	domain.TransferLine
	Month   domain.Month
	Closed  bool
	Account string
	SentBy  string
	// Error is why the change just asked for was refused.
	Error string
	// Amount is what the form holds: what was just typed, or what is needed.
	Amount string
}

// pathTransfer reads the Cycle and the account named in the path. An account nothing in the
// Cycle is paid through has no Transfer.
func (s *server) pathTransfer(r *http.Request) (domain.Snapshot, domain.TransferLine, error) {
	month, err := domain.ParseMonth(r.PathValue("month"))
	if err != nil {
		return domain.Snapshot{}, domain.TransferLine{}, err
	}
	snap, err := s.tracker.MonthSnapshot(month)
	if err != nil {
		return domain.Snapshot{}, domain.TransferLine{}, err
	}
	for _, line := range snap.TransferLines() {
		if string(line.Channel) == r.PathValue("channel") {
			return snap, line, nil
		}
	}
	return domain.Snapshot{}, domain.TransferLine{}, tracker.ErrChannelUnused
}

func (s *server) transfer(w http.ResponseWriter, r *http.Request) {
	s.showTransfer(w, r, nil)
}

// showTransfer renders the page of the Transfer in the path. refused is why the change just
// asked for was not made, or nil; what was typed then stays in the form.
func (s *server) showTransfer(w http.ResponseWriter, r *http.Request, refused error) {
	status := http.StatusOK
	if refused != nil {
		if status = mistake(refused); status == 0 {
			s.fail(w, r, refused)
			return
		}
	}
	snap, line, err := s.pathTransfer(r)
	if err != nil {
		if mistake(err) == 0 {
			s.fail(w, r, err)
			return
		}
		s.message(w, r, http.StatusNotFound, "No such Transfer", sentence(err))
		return
	}
	names, err := s.tracker.ActorNames()
	if err != nil {
		s.fail(w, r, err)
		return
	}

	page := transferPage{
		TransferLine: line,
		Month:        snap.Cycle.Month,
		Closed:       snap.Cycle.Closed(),
		Account:      accountName(line.Channel),
	}
	if refused != nil {
		page.Error = sentence(refused)
	}
	if line.Sent != nil {
		page.SentBy = names.Of(&line.Sent.SentBy)
	}
	if line.Need.Cents > 0 {
		page.Amount = typedAmount(line.Need.Cents)
	}
	if typed, ok := posted(r, "amount"); ok {
		page.Amount = typed
	}
	s.render(w, r, status, "transfer", fmt.Sprintf("Transfer to %s, %s", page.Account, page.Month.Title()), page)
}

// changeTransfer answers a form about the Transfer in the path: it makes the change and goes
// back to the account's group on the Board, or shows the form again with why not.
func (s *server) changeTransfer(change func(r *http.Request, snap domain.Snapshot, line domain.TransferLine) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snap, line, err := s.pathTransfer(r)
		if err == nil {
			err = change(r, snap, line)
		}
		if err != nil {
			s.showTransfer(w, r, err)
			return
		}
		backToBoard(w, r, snap.Cycle.Month, "group-"+string(line.Channel))
	}
}

func (s *server) recordTransfer(r *http.Request, snap domain.Snapshot, line domain.TransferLine) error {
	cents, err := domain.ParseAmount(r.PostFormValue("amount"))
	if err != nil {
		return err
	}
	_, err = s.tracker.RecordTransfer(actorOf(r), snap.Cycle.ID, line.Channel, cents)
	return err
}

func (s *server) undoTransfer(r *http.Request, _ domain.Snapshot, line domain.TransferLine) error {
	if line.Sent == nil {
		return tracker.ErrTransferUnknown
	}
	_, err := s.tracker.UndoTransfer(actorOf(r), line.Sent.ID)
	return err
}
