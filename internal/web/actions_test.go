package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// payablePath is the page of a Payable.
func payablePath(p domain.Payable) string { return fmt.Sprintf("/payable/%d", p.ID) }

func (a *app) payable(id int64) domain.Payable {
	a.t.Helper()
	p, _, err := a.tracker.Payable(id)
	require.NoError(a.t, err)
	return p
}

// accepted posts a form and checks that it goes back to the Board at anchor.
func (a *app) accepted(path string, form url.Values, board string) {
	a.t.Helper()
	w := a.do("POST", path, form)
	assert.Equal(a.t, http.StatusSeeOther, w.Code, path)
	assert.Equal(a.t, board, w.Header().Get("Location"), path)
}

// refused posts a form and checks that its page comes back with status and why.
func (a *app) refused(path string, form url.Values, status int, why string) *httptest.ResponseRecorder {
	a.t.Helper()
	w := a.do("POST", path, form)
	assert.Equal(a.t, status, w.Code, path)
	assert.Contains(a.t, text(w), why, path)
	return w
}

// undoForm is what the page of a Payable sends for Undo: the change it showed.
func (a *app) undoForm(id int64) url.Values {
	a.t.Helper()
	last, err := a.tracker.LastChange(id)
	require.NoError(a.t, err)
	require.NotNil(a.t, last)
	return url.Values{"change": {fmt.Sprint(last.ID)}}
}

// credited checks who the audit trail says did the last thing.
func (a *app) credited(action string, id int64, name string) {
	a.t.Helper()
	var event storage.Event
	require.NoError(a.t, a.db.Where("action = ?", action).Order("id DESC").Limit(1).Find(&event).Error)
	assert.Equal(a.t, id, event.ActorID, action)
	assert.Equal(a.t, name, event.ActorName, action)
}

// signInSheena adds Sheena's account and signs in as her.
func (a *app) signInSheena() {
	a.t.Helper()
	require.NoError(a.t, storage.CreateUser(a.db, &storage.User{Name: "Sheena", PasswordHash: cheapHash}))
	a.cookie = nil
	w := a.do("POST", "/login", url.Values{"name": {"Sheena"}, "password": {"correct horse"}})
	require.Equal(a.t, http.StatusSeeOther, w.Code)
	a.cookie = w.Result().Cookies()[0]
}

func TestEveryActionNeedsASession(t *testing.T) {
	a := newApp(t)
	water := a.open(2027, time.January)["Water"]
	for _, path := range []string{"/cycle", "/cycle/2027-01/transfer/sheena_bdo",
		"/cycle/2027-01/transfer/sheena_bdo/undo", payablePath(water) + "/amount", payablePath(water) + "/paid",
		payablePath(water) + "/due-date", payablePath(water) + "/due-date/reset", payablePath(water) + "/undo"} {
		a.accepted(path, url.Values{"amount": {"0"}, "month": {"2027-02"}}, "/login")
	}
	assert.False(t, a.payable(water.ID).AmountKnown())
}

func TestBoardLinksToItsPages(t *testing.T) {
	a := signedIn(t)
	water := a.open(2027, time.January)["Water"]

	page := a.do("GET", "/", nil).Body.String()

	assert.Contains(t, page, fmt.Sprintf(`<li id="payable-%d"><a class="row" href="%s">`, water.ID, payablePath(water)))
	assert.Contains(t, page, `href="/cycle/2027-01/transfer/sheena_bdo"`)
	assert.NotContains(t, page, "transfer/kevin_direct")
}

func TestSetAmount(t *testing.T) {
	a := signedIn(t)
	water := a.open(2027, time.January)["Water"]
	path, row := payablePath(water), fmt.Sprintf("/cycle/2027-01#payable-%d", water.ID)

	page := text(a.do("GET", path, nil))
	assert.Contains(t, page, "Water unknown History Status Due Due date 28 Jan 2027 Who pays Kevin")
	assert.Contains(t, page, "Set the amount first.")
	assert.NotContains(t, page, "Mark Paid")
	assert.NotContains(t, page, "Same as")
	assert.NotContains(t, page, "Undo")

	w := a.refused(path+"/amount", url.Values{"amount": {"12x"}}, http.StatusUnprocessableEntity, "That is not an amount;")
	assert.Contains(t, w.Body.String(), `value="12x"`, "what was typed is still there")
	assert.False(t, a.payable(water.ID).AmountKnown())

	a.accepted(path+"/amount", url.Values{"amount": {"₱2,499.5"}}, row)
	assert.Equal(t, int64(249950), *a.payable(water.ID).AmountCents)
	a.credited("payable.set_amount", 1, "Kevin")
	w = a.do("GET", path, nil)
	assert.Contains(t, w.Body.String(), `value="2,499.50"`)
	assert.Contains(t, text(w), "Mark Paid")
	assert.Contains(t, text(w), "Undo the amount Done by Kevin on ")

	a.accepted(path+"/amount", url.Values{"amount": {"0"}}, row)
	assert.Contains(t, text(a.do("GET", path, nil)), "Status Paid nothing was due")
}

func TestSameAsLastMonth(t *testing.T) {
	a := signedIn(t)
	november, december, january := a.open(2026, time.November), a.open(2026, time.December), a.open(2027, time.January)
	a.accepted(payablePath(november["Water"])+"/amount", url.Values{"amount": {"111"}},
		fmt.Sprintf("/cycle/2026-11#payable-%d", november["Water"].ID))
	a.accepted(payablePath(december["Batelec"])+"/amount", url.Values{"amount": {"1222"}},
		fmt.Sprintf("/cycle/2026-12#payable-%d", december["Batelec"].ID))

	assert.Contains(t, text(a.do("GET", payablePath(january["Water"]), nil)), "Same as November 2026: ₱111.00")
	batelec := a.do("GET", payablePath(january["Batelec"]), nil)
	assert.Contains(t, text(batelec), "Same as last month: ₱1,222.00")
	assert.Contains(t, batelec.Body.String(), `name="amount" value="₱1,222.00"`)

	a.accepted(payablePath(january["Batelec"])+"/amount", url.Values{"amount": {"₱1,222.00"}},
		fmt.Sprintf("/cycle/2027-01#payable-%d", january["Batelec"].ID))
	assert.Equal(t, int64(122200), *a.payable(january["Batelec"].ID).AmountCents)
	assert.NotContains(t, text(a.do("GET", payablePath(january["Batelec"]), nil)), "Same as")
}

func TestDueDateCorrection(t *testing.T) {
	a := signedIn(t)
	water := a.open(2027, time.January)["Water"]
	path, row := payablePath(water)+"/due-date", fmt.Sprintf("/cycle/2027-01#payable-%d", water.ID)

	w := a.refused(path, url.Values{"date": {"2027-04-01"}}, http.StatusUnprocessableEntity,
		"pick a day from 1 Jan 2027 to 31 Mar 2027.")
	assert.Contains(t, w.Body.String(), `value="2027-04-01"`)
	a.refused(path, url.Values{"date": {""}}, http.StatusUnprocessableEntity, "That is not a date")

	a.accepted(path, url.Values{"date": {"2027-02-02"}}, row)
	a.credited("payable.set_due_date", 1, "Kevin")
	assert.Contains(t, text(a.do("GET", "/", nil)), "Water due 2 Feb unknown")
	page := text(a.do("GET", payablePath(water), nil))
	assert.Contains(t, page, "2 Feb 2027 corrected from 28 Jan 2027")
	assert.Contains(t, page, "Back to the usual day, 28 Jan")
	assert.Contains(t, page, "Undo the Due date")

	a.accepted(path+"/reset", url.Values{}, row)
	assert.True(t, a.payable(water.ID).CorrectedDueDate.IsZero())
	assert.NotContains(t, text(a.do("GET", payablePath(water), nil)), "Back to the usual day")
}

func TestMarkPaidAndUndo(t *testing.T) {
	a := signedIn(t)
	loan := a.open(2027, time.January)["BDO Home Loan"]
	path, row := payablePath(loan), fmt.Sprintf("/cycle/2027-01#payable-%d", loan.ID)
	a.refused(path+"/undo", url.Values{"change": {"1"}}, http.StatusConflict, "There is nothing to undo")
	a.refused(path+"/paid", url.Values{}, http.StatusConflict, "Set an amount first.")
	a.accepted(path+"/amount", url.Values{"amount": {"100"}}, row)
	page := text(a.do("GET", path, nil))
	assert.Contains(t, page, "Who pays Sheena · BDO by Relay")
	assert.Contains(t, page, "Relay sent")
	assert.NotContains(t, page, "Mark Paid")

	stale := a.undoForm(loan.ID)
	a.signInSheena()
	a.accepted(path+"/paid", url.Values{}, row)
	a.refused(path+"/undo", stale, http.StatusConflict, "That bill has changed since")
	a.refused(path+"/undo", url.Values{}, http.StatusConflict, "That bill has changed since")
	assert.True(t, a.payable(loan.ID).Paid(), "a page from before Sheena paid cannot take it back")

	a.credited("payable.mark_paid", 2, "Sheena")
	page = text(a.do("GET", path, nil))
	assert.Contains(t, page, "Status Paid by Sheena on ")
	assert.Contains(t, page, "Undo Relay sent")
	a.refused(path+"/paid", url.Values{}, http.StatusConflict, "That is already paid.")

	seen := a.undoForm(loan.ID)
	assert.Contains(t, a.do("GET", path, nil).Body.String(), `name="change" value="`+seen.Get("change")+`"`)
	a.accepted(path+"/undo", seen, row)
	a.refused(path+"/undo", seen, http.StatusConflict, "That bill has changed since")
	a.credited("payable.undo", 2, "Sheena")
	assert.False(t, a.payable(loan.ID).Paid())
	assert.Contains(t, text(a.do("GET", path, nil)), "Reverse the last Undo")
}

func TestAnUnknownPayableIsNotFound(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)
	for _, path := range []string{"/payable/9999", "/payable/water"} {
		w := a.do("GET", path, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, path)
		for _, action := range []string{"/amount", "/due-date", "/due-date/reset", "/paid", "/undo"} {
			a.refused(path+action, url.Values{"amount": {"1"}, "date": {"2027-01-02"}}, http.StatusNotFound, "no longer on the board")
		}
	}
}

func TestTransfer(t *testing.T) {
	a := signedIn(t)
	loan := a.open(2027, time.January)["PSBank Car Loan"]
	path, group := "/cycle/2027-01/transfer/sheena_psbank", "/cycle/2027-01#group-sheena_psbank"
	assert.Contains(t, text(a.do("GET", path, nil)),
		"Transfer to Sheena · PSBank Needed ₱0.00 so far; 1 of 1 amounts still unknown Sent not sent")
	a.accepted(payablePath(loan)+"/amount", url.Values{"amount": {"1,500"}}, fmt.Sprintf("/cycle/2027-01#payable-%d", loan.ID))

	w := a.do("GET", path, nil)
	assert.Contains(t, w.Body.String(), `name="amount" value="1,500.00"`, "what is needed")
	assert.NotContains(t, text(w), "Undo")
	a.refused(path+"/undo", url.Values{}, http.StatusConflict, "That transfer is no longer recorded.")
	a.refused(path, url.Values{"amount": {"0"}}, http.StatusUnprocessableEntity, "more than ₱0.00")
	w = a.refused(path, url.Values{"amount": {"lots"}}, http.StatusUnprocessableEntity, "That is not an amount")
	assert.Contains(t, w.Body.String(), `value="lots"`)

	a.accepted(path, url.Values{"amount": {"1200"}}, group)
	a.credited("transfer.record", 1, "Kevin")
	assert.Equal(t, domain.StatusFunded, a.payable(loan.ID).Status)
	page := text(a.do("GET", path, nil))
	assert.Contains(t, page, "Sent ₱1,200.00 by Kevin on ")
	assert.Contains(t, page, "Shortfall ₱300.00")
	a.accepted(path, url.Values{"amount": {"1600"}}, group)
	assert.Contains(t, text(a.do("GET", path, nil)), "Surplus ₱100.00")

	a.signInSheena()
	a.accepted(path+"/undo", url.Values{}, group)
	a.credited("transfer.undo", 2, "Sheena")
	assert.Equal(t, domain.StatusDue, a.payable(loan.ID).Status)
}

func TestAnUnknownTransferIsNotFound(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)
	for _, path := range []string{"/cycle/2027-01/transfer/kevin_direct", "/cycle/2027-01/transfer/gcash",
		"/cycle/2026-01/transfer/sheena_bdo", "/cycle/soon/transfer/sheena_bdo"} {
		assert.Equal(t, http.StatusNotFound, a.do("GET", path, nil).Code, path)
		a.refused(path, url.Values{"amount": {"1"}}, http.StatusNotFound, "No such Transfer")
		a.refused(path+"/undo", url.Values{}, http.StatusNotFound, "No such Transfer")
	}
}

func TestAClosedCycleTakesOnlyUndo(t *testing.T) {
	a := signedIn(t)
	bills := a.open(2027, time.January)
	for _, p := range bills {
		a.accepted(payablePath(p)+"/amount", url.Values{"amount": {"0"}}, fmt.Sprintf("/cycle/2027-01#payable-%d", p.ID))
	}
	path, transfer := payablePath(bills["Water"]), "/cycle/2027-01/transfer/sheena_bdo"

	page := a.do("GET", path, nil).Body.String()
	assert.Contains(t, page, `action="`+path+`/undo"`)
	assert.NotContains(t, page, `/amount"`)
	assert.NotContains(t, page, `/due-date"`)
	page = a.do("GET", transfer, nil).Body.String()
	assert.Contains(t, page, "January 2027 is closed.")
	assert.NotContains(t, page, `action="/cycle`)

	form := url.Values{"amount": {"5"}, "date": {"2027-01-02"}}
	for _, refused := range []string{path + "/amount", path + "/due-date", path + "/due-date/reset", path + "/paid", transfer} {
		a.refused(refused, form, http.StatusConflict, "That month is closed: January 2027.")
	}

	a.accepted(path+"/undo", a.undoForm(bills["Water"].ID), fmt.Sprintf("/cycle/2027-01#payable-%d", bills["Water"].ID))
	assert.Contains(t, a.do("GET", path, nil).Body.String(), `/amount"`, "the month is open again")
}

func TestOpenAMonth(t *testing.T) {
	a := signedIn(t)
	assert.Contains(t, text(a.do("GET", "/", nil)), "Open January 2027")
	for _, month := range []string{"2026-12", "2027-03", "soon", ""} {
		a.refused("/cycle", url.Values{"month": {month}}, http.StatusUnprocessableEntity,
			"Only January 2027 and February 2027 can be.")
	}

	a.accepted("/cycle", url.Values{"month": {"2027-01"}}, "/cycle/2027-01#month")
	a.credited("cycle.open", 1, "Kevin")
	a.accepted("/cycle", url.Values{"month": {"2027-01"}}, "/cycle/2027-01#month")
	assert.Contains(t, text(a.do("GET", "/cycle/2027-01", nil)), "Open February 2027")

	a.accepted("/cycle", url.Values{"month": {"2027-02"}}, "/cycle/2027-02#month")
	for _, path := range []string{"/cycle/2027-01", "/cycle/2027-02"} {
		assert.NotContains(t, a.do("GET", path, nil).Body.String(), `action="/cycle"`, path)
	}
	months, err := a.tracker.Months()
	require.NoError(t, err)
	assert.Len(t, months, 2)
}

func TestTheDoubleTapGuardIsOnEveryPage(t *testing.T) {
	a := newApp(t)
	assert.Contains(t, a.do("GET", "/login", nil).Body.String(), `src="/static/forms.js"`)
	assert.Equal(t, http.StatusOK, a.do("GET", "/static/forms.js", nil).Code)
}
