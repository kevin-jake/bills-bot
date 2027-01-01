package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// apiToken is the API_TOKEN of every test app.
const apiToken = "a-made-up-token-for-the-tests-only"

// send calls a route the way a machine does, with authorization as its Authorization header.
func (a *app) send(method, path, authorization, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	if a.cookie != nil {
		r.AddCookie(a.cookie)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w
}

func statementPath(p domain.Payable) string { return fmt.Sprintf("/api/bills/%d/payable", p.BillID) }

// The bytes here are the contract with the Android shell. If this test has to change, both
// phones need a new APK.
func TestRemindersJSONIsExactlyWhatTheShellReads(t *testing.T) {
	a := signedIn(t)
	kevin := tracker.Actor{ID: 1, Name: "Kevin"}
	water := a.open(2027, time.January)["Water"]
	for _, p := range a.open(2027, time.January) {
		cents := int64(0)
		if p.ID == water.ID {
			cents = 123456
		}
		_, err := a.tracker.SetAmount(kevin, p.ID, cents)
		require.NoError(t, err)
	}
	a.now = time.Date(2027, time.January, 27, 0, 0, 0, 123, time.UTC)

	w := a.do("GET", "/api/reminders", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	assert.Equal(t, fmt.Sprintf(`{"reminders":[`+
		`{"id":"due:%d:0","at":"2027-01-28T08:00:00+08:00","title":"Water is due today","body":"₱1,234.56 · due 28 Jan"},`+
		`{"id":"payday:2027-02-15","at":"2027-02-15T08:00:00+08:00","title":"Pay day: 1 bill unpaid","body":"Water · ₱1,234.56 · due 28 Jan"}`+
		`]}`, water.ID), w.Body.String())
}

func TestRemindersCoverEveryOpenCycleForFortyFiveDays(t *testing.T) {
	a := signedIn(t)
	a.open(2026, time.November)
	require.NoError(t, a.db.Exec("UPDATE cycles SET closed_at = CURRENT_TIMESTAMP").Error)
	a.open(2026, time.December)
	a.open(2027, time.January)
	a.now = time.Date(2027, time.January, 1, 8, 0, 0, 0, domain.Manila)

	body := a.do("GET", "/api/reminders", nil).Body.String()

	assert.Contains(t, body, `"payday:2027-01-15"`)
	assert.Contains(t, body, `"title":"Pay day: 26 bills unpaid"`, "the closed Cycle is left out")
	assert.Contains(t, body, `\n`, "one line for each Bill")
	assert.NotContains(t, body, `"payday:2027-02-15"`, "that is 45 days from now")
	a.now = a.now.Add(time.Second)
	assert.Contains(t, a.do("GET", "/api/reminders", nil).Body.String(), `"payday:2027-02-15"`)
}

func TestNoRemindersIsAnEmptyList(t *testing.T) {
	a := signedIn(t)

	w := a.do("GET", "/api/reminders", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, `{"reminders":[]}`, w.Body.String())
}

func TestTheAPITokenOpensOnlyTheStatementRoute(t *testing.T) {
	a := newApp(t)
	water := a.open(2027, time.January)["Water"]
	path, body := statementPath(water), `{"amount":"1"}`

	for _, authorization := range []string{"", "Bearer", "Bearer ", "Bearer wrong", "Basic " + apiToken, apiToken,
		"Bearer " + apiToken + "x", "Bearer " + apiToken[1:]} {
		w := a.send("POST", path, authorization, body)
		assert.Equal(t, http.StatusUnauthorized, w.Code, authorization)
		assert.Equal(t, `{"error":"That token is missing or wrong."}`, w.Body.String(), authorization)
	}
	assert.Equal(t, http.StatusUnauthorized, a.send("GET", "/api/reminders", "Bearer "+apiToken, "").Code)
	assert.Equal(t, http.StatusSeeOther, a.send("GET", "/", "Bearer "+apiToken, "").Code)

	a.cookie = a.login("correct horse").Result().Cookies()[0]
	assert.Equal(t, http.StatusUnauthorized, a.send("POST", path, "", body).Code, "a session does not open it")
	assert.False(t, a.payable(water.ID).AmountKnown())

	a.handler = newHandler(a.tracker, func() time.Time { return a.now }, true, "", a.logos)
	for _, authorization := range []string{"", "Bearer ", "Bearer " + apiToken} {
		w := a.send("POST", path, authorization, body)
		assert.Equal(t, http.StatusNotFound, w.Code, "API_TOKEN is not set")
		assert.Equal(t, `{"error":"This server does not take statements."}`, w.Body.String())
	}
	assert.False(t, a.payable(water.ID).AmountKnown())
}

func TestRecordStatement(t *testing.T) {
	a := newApp(t)
	bills := a.open(2027, time.January)
	water, bahay := bills["Water"], bills["Bahay"]

	w := a.send("POST", statementPath(water), "Bearer "+apiToken, `{"amount":"1234.56","due_date":"2027-01-30"}`)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	assert.Equal(t, `{"bill":"Water","month":"2027-01","amount":"1234.56","due_date":"2027-01-30","status":"due"}`,
		w.Body.String())
	a.credited("payable.record_statement", 0, "the statement reader")

	a.cookie = a.login("correct horse").Result().Cookies()[0]
	page := text(a.do("GET", payablePath(water), nil))
	assert.Contains(t, page, "Water ₱1,234.56")
	assert.Contains(t, page, "30 Jan 2027 corrected from 28 Jan 2027")
	assert.Contains(t, page, "Undo what the statement said Done by the statement reader on ")
	a.accepted(payablePath(water)+"/undo", a.undoForm(water.ID), fmt.Sprintf("/cycle/2027-01#payable-%d", water.ID))
	assert.False(t, a.payable(water.ID).AmountKnown())
	assert.True(t, a.payable(water.ID).CorrectedDueDate.IsZero(), "one Undo takes both back")

	w = a.send("POST", statementPath(water), "bearer "+apiToken, `{"due_date":"2027-02-01"}`)
	assert.Equal(t, `{"bill":"Water","month":"2027-01","amount":null,"due_date":"2027-02-01","status":"due"}`, w.Body.String())
	require.NoError(t, a.db.Exec("UPDATE bills SET due_day = NULL WHERE id = ?", bahay.BillID).Error)
	w = a.send("POST", statementPath(bahay), "Bearer "+apiToken, `{"amount":"0"}`)
	assert.Equal(t, `{"bill":"Bahay","month":"2027-01","amount":"0.00","due_date":null,"status":"paid"}`, w.Body.String())
}

func TestRecordStatementRefusals(t *testing.T) {
	a := newApp(t)
	refused := func(path, body string, status int, why string) {
		t.Helper()
		w := a.send("POST", path, "Bearer "+apiToken, body)
		assert.Equal(t, status, w.Code, body)
		assert.Equal(t, "application/json", w.Header().Get("Content-Type"), body)
		assert.Contains(t, w.Body.String(), `{"error":"`+why, body)
	}
	refused("/api/bills/1/payable", `{"amount":"1"}`, http.StatusConflict, "No month has been opened yet.")

	water := a.open(2027, time.January)["Water"]
	path := statementPath(water)
	for _, body := range []string{``, `null`, `{}`, `[]`, `{"amount":null}`, `{"amount":1234.56}`, `{"amount":"1","paid":true}`,
		`{"amount":"1"}{}`, `{"amount":"1"}}`, `{"amount":"1","due_date":"30 Jan"}`, `{"amount":"1","due_date":""}`,
		`{"amount":"1","due_date":"2027-02-30"}`, `{"amount":"` + strings.Repeat("1", 5000) + `"}`} {
		refused(path, body, http.StatusBadRequest, "Send a JSON object")
	}
	refused(path, `{"amount":"12x","due_date":"2027-01-30"}`, http.StatusUnprocessableEntity, "That is not an amount")
	refused(path, `{"amount":"-5"}`, http.StatusUnprocessableEntity, "That is not an amount")
	refused(path, `{"amount":"1","due_date":"2028-01-30"}`, http.StatusUnprocessableEntity, "That Due date is too far")
	refused("/api/bills/water/payable", `{"amount":"1"}`, http.StatusNotFound, "There is no bill")
	refused("/api/bills/9999/payable", `{"amount":"1"}`, http.StatusNotFound, "That bill is no longer on the board.")

	assert.False(t, a.payable(water.ID).AmountKnown())
	assert.True(t, a.payable(water.ID).CorrectedDueDate.IsZero())
	var events int64
	require.NoError(t, a.db.Model(&storage.Event{}).Where("action LIKE 'payable.%'").Count(&events).Error)
	assert.Zero(t, events, "a refusal leaves no trace")

	kevin := tracker.Actor{ID: 1, Name: "Kevin"}
	_, err := a.tracker.SetAmount(kevin, water.ID, 500)
	require.NoError(t, err)
	_, err = a.tracker.MarkPaid(kevin, water.ID)
	require.NoError(t, err)
	refused(path, `{"amount":"1"}`, http.StatusConflict, "That is already paid.")
	assert.Equal(t, int64(500), *a.payable(water.ID).AmountCents)
}
