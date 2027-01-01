package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// reminderDays is how far ahead a phone is told its Reminders, which is also how long it keeps
// reminding without reaching the server.
const reminderDays = 45

// wireReminders is the one contract with the Android shell; see docs/adr/0002. Changing its
// shape means a new APK on both phones.
type wireReminders struct {
	Reminders []wireReminder `json:"reminders"`
}

type wireReminder struct {
	ID string `json:"id"`
	// At is RFC 3339 in Manila, in whole seconds.
	At    string `json:"at"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (s *server) reminders(w http.ResponseWriter, r *http.Request) {
	snaps, err := s.tracker.OpenSnapshots()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now := s.now()
	answer := wireReminders{Reminders: []wireReminder{}}
	for _, reminder := range domain.Reminders(snaps, now, now.AddDate(0, 0, reminderDays)) {
		answer.Reminders = append(answer.Reminders, wireReminder{
			ID:    reminder.ID,
			At:    reminder.At.In(domain.Manila).Format(time.RFC3339),
			Title: reminder.Title,
			Body:  reminder.Body,
		})
	}
	writeJSON(w, http.StatusOK, answer)
}

// errStatement answers a body the statement route cannot read.
var errStatement = errors.New(
	`send a JSON object with "amount" as a string, "due_date" as "YYYY-MM-DD", or both, and nothing else`)

// wirePayable is a Payable as it stands after a statement was recorded on it.
type wirePayable struct {
	Bill  string `json:"bill"`
	Month string `json:"month"`
	// Amount and DueDate are null while there is none.
	Amount  *string `json:"amount"`
	DueDate *string `json:"due_date"`
	Status  string  `json:"status"`
}

// recordStatement lets a machine that reads statements fill in a Bill's Payable in the current
// Cycle. The bearer token is all that opens it, and it opens nothing else.
func (s *server) recordStatement(w http.ResponseWriter, r *http.Request) {
	switch {
	case s.apiToken == "":
		writeJSON(w, http.StatusNotFound, wireError{"This server does not take statements."})
		return
	case !bearerMatches(r, s.apiToken):
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, wireError{"That token is missing or wrong."})
		return
	}

	billID, err := pathBill(r)
	var cents *int64
	var dueDate time.Time
	if err == nil {
		cents, dueDate, err = readStatement(http.MaxBytesReader(w, r.Body, 4<<10))
	}
	var done tracker.Change
	if err == nil {
		done, err = s.tracker.RecordStatement(tracker.StatementReader, billID, cents, dueDate)
	}
	if err != nil {
		status := mistake(err)
		if status == 0 {
			log.Printf("web: %s %s: %v", r.Method, r.URL.Path, err)
			writeJSON(w, http.StatusInternalServerError, wireError{"The server could not do that. Its log says why."})
			return
		}
		writeJSON(w, status, wireError{sentence(err)})
		return
	}

	month := done.Snap.Cycle.Month
	answer := wirePayable{Bill: done.After.BillName, Month: month.String(), Status: string(done.After.Status)}
	if cents := done.After.AmountCents; cents != nil {
		amount := fmt.Sprintf("%d.%02d", *cents/100, *cents%100)
		answer.Amount = &amount
	}
	if due := done.After.DueDate(month); !due.IsZero() {
		date := due.Format(time.DateOnly)
		answer.DueDate = &date
	}
	writeJSON(w, http.StatusOK, answer)
}

// bearerMatches compares hashes, so that not even the token's length shows in the timing.
func bearerMatches(r *http.Request, token string) bool {
	scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(given))
	return strings.EqualFold(scheme, "Bearer") && subtle.ConstantTimeCompare(want[:], got[:]) == 1
}

// readStatement reads what a statement says. cents is nil and dueDate the zero time where it
// says nothing.
func readStatement(body io.Reader) (cents *int64, dueDate time.Time, err error) {
	var sent struct {
		Amount  *string `json:"amount"`
		DueDate *string `json:"due_date"`
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&sent); err != nil {
		return nil, time.Time{}, errStatement
	}
	if _, err := decoder.Token(); err != io.EOF || (sent.Amount == nil && sent.DueDate == nil) {
		return nil, time.Time{}, errStatement
	}
	if sent.Amount != nil {
		amount, err := domain.ParseAmount(*sent.Amount)
		if err != nil {
			return nil, time.Time{}, err
		}
		cents = &amount
	}
	if sent.DueDate != nil {
		dueDate, err = time.ParseInLocation(time.DateOnly, *sent.DueDate, domain.Manila)
		if err != nil {
			return nil, time.Time{}, errStatement
		}
	}
	return cents, dueDate, nil
}

type wireError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, answer any) {
	body, err := json.Marshal(answer)
	if err != nil {
		log.Printf("web: write JSON: %v", err)
		http.Error(w, "Something went wrong on the server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		log.Printf("web: send JSON: %v", err)
	}
}
