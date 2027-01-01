package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/storage/storagetest"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// cheapHash is "correct horse" stretched once rather than 600,000 times, to keep tests quick.
const cheapHash = "pbkdf2-sha256$1$c2FsdA$xOEfG6ymEDJ8fNSD2M6IJ0r8bE5FeVaxgYMnZIVZPek"

// app is a handler over a throwaway database, with a clock the test holds.
type app struct {
	t       *testing.T
	handler http.Handler
	tracker *tracker.Tracker
	db      *gorm.DB
	now     time.Time
	logos   logoDir
	cookie  *http.Cookie
}

func newApp(t *testing.T) *app {
	t.Helper()
	db := storagetest.Open(t)
	require.NoError(t, storage.CreateUser(db, &storage.User{Name: "Kevin", PasswordHash: cheapHash}))
	a := &app{t: t, tracker: tracker.New(db), db: db,
		now:   time.Date(2027, time.January, 1, 9, 0, 0, 0, domain.Manila),
		logos: logoDir(filepath.Join(t.TempDir(), "logos"))}
	a.handler = newHandler(a.tracker, func() time.Time { return a.now }, true, apiToken, a.logos)
	return a
}

func (a *app) do(method, path string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if a.cookie != nil {
		r.AddCookie(a.cookie)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w
}

func (a *app) login(password string) *httptest.ResponseRecorder {
	return a.do("POST", "/login", url.Values{"name": {"kevin"}, "password": {password}})
}

// signedIn returns an app Kevin is signed in to.
func signedIn(t *testing.T) *app {
	t.Helper()
	a := newApp(t)
	w := a.login("correct horse")
	require.Equal(t, http.StatusSeeOther, w.Code)
	a.cookie = w.Result().Cookies()[0]
	return a
}

// open opens a month and returns its Payables by Bill name.
func (a *app) open(year int, month time.Month) map[string]domain.Payable {
	a.t.Helper()
	snap, _, err := a.tracker.OpenCycle(tracker.System, domain.Month{Year: year, Month: month})
	require.NoError(a.t, err)
	byName := map[string]domain.Payable{}
	for _, p := range snap.Payables {
		byName[p.BillName] = p
	}
	return byName
}

// text is a page with its tags dropped and its spaces run together.
func text(w *httptest.ResponseRecorder) string {
	var out strings.Builder
	for i, part := range strings.Split(w.Body.String(), "<") {
		if _, after, found := strings.Cut(part, ">"); found && i > 0 {
			part = after
		}
		out.WriteString(part + " ")
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

func TestLoginSetsASessionCookieAndOpensTheBoard(t *testing.T) {
	a := newApp(t)

	w := a.login("correct horse")

	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/", w.Header().Get("Location"))
	cookie := w.Result().Cookies()[0]
	assert.True(t, cookie.HttpOnly)
	assert.True(t, cookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, "/", cookie.Path)
	assert.Equal(t, 365*24*60*60, cookie.MaxAge)

	a.cookie = cookie
	assert.Equal(t, http.StatusOK, a.do("GET", "/", nil).Code)

	a.handler = newHandler(a.tracker, func() time.Time { return a.now }, false, apiToken, a.logos)
	assert.False(t, a.login("correct horse").Result().Cookies()[0].Secure, "COOKIE_SECURE=false")
}

func TestLoginRefusesAWrongPassword(t *testing.T) {
	a := newApp(t)

	w := a.login("wrong horse")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, w.Result().Cookies())
	assert.Contains(t, w.Body.String(), "do not match")
	assert.Contains(t, w.Body.String(), `value="kevin"`, "the name does not have to be typed again")
}

func TestLoginStopsListeningAfterTenFailures(t *testing.T) {
	a := newApp(t)
	for range 20 {
		require.Equal(t, http.StatusSeeOther, a.login("correct horse").Code, "signing in is no failure")
	}
	for range 10 {
		require.Equal(t, http.StatusUnauthorized, a.login("wrong horse").Code)
	}

	assert.Equal(t, http.StatusTooManyRequests, a.login("wrong horse").Code)
	assert.Equal(t, http.StatusTooManyRequests, a.login("correct horse").Code)

	a.now = a.now.Add(15 * time.Minute)
	assert.Equal(t, http.StatusSeeOther, a.login("correct horse").Code)
}

func TestWhatNeedsASession(t *testing.T) {
	a := newApp(t)
	for _, cookie := range []*http.Cookie{nil, {Name: sessionCookie, Value: "made up"}} {
		a.cookie = cookie
		for path, want := range map[string]int{
			"/":               http.StatusSeeOther,
			"/cycle/2027-01":  http.StatusSeeOther,
			"/nowhere":        http.StatusSeeOther,
			"/api/reminders":  http.StatusUnauthorized,
			"/login":          http.StatusOK,
			"/healthz":        http.StatusOK,
			"/static/app.css": http.StatusOK,
		} {
			w := a.do("GET", path, nil)
			assert.Equal(t, want, w.Code, path)
			if want == http.StatusSeeOther {
				assert.Equal(t, "/login", w.Header().Get("Location"), path)
			}
		}
	}
	assert.Equal(t, "ok", a.do("GET", "/healthz", nil).Body.String())
}

func TestHeaders(t *testing.T) {
	a := newApp(t)

	h := a.do("GET", "/login", nil).Header()
	assert.Contains(t, h.Get("Content-Security-Policy"), "default-src 'self'")
	assert.Contains(t, h.Get("Content-Security-Policy"), "frame-ancestors 'none'")
	assert.NotContains(t, h.Get("Content-Security-Policy"), "unsafe-inline")
	assert.Equal(t, "nosniff", h.Get("X-Content-Type-Options"))
	assert.Equal(t, "same-origin", h.Get("Referrer-Policy"))
	assert.Equal(t, "no-store", h.Get("Cache-Control"))
	assert.NotEmpty(t, a.do("GET", "/static/app.css", nil).Header().Get("ETag"))

	r := httptest.NewRequest("POST", "/login", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	assert.Equal(t, http.StatusForbidden, w.Code, "another site cannot post here")
}

func TestSignOutEndsTheSession(t *testing.T) {
	a := signedIn(t)

	w := a.do("POST", "/logout", nil)

	assert.Equal(t, "/login", w.Header().Get("Location"))
	assert.Negative(t, w.Result().Cookies()[0].MaxAge)
	assert.Equal(t, http.StatusSeeOther, a.do("GET", "/", nil).Code, "the old cookie is worth nothing")
}

func TestBoardWithNoCycle(t *testing.T) {
	a := signedIn(t)

	w := a.do("GET", "/", nil)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "No month is open yet")
	for _, path := range []string{"/cycle/2026-12", "/cycle/soon"} {
		assert.Equal(t, http.StatusNotFound, a.do("GET", path, nil).Code, path)
	}
}

func TestBoard(t *testing.T) {
	a := signedIn(t)
	bills := a.open(2027, time.January)
	kevin := tracker.Actor{ID: 1, Name: "Kevin"}
	amount := func(bill string, cents int64) {
		t.Helper()
		_, err := a.tracker.SetAmount(kevin, bills[bill].ID, cents)
		require.NoError(t, err)
	}
	amount("Internet PLDT", 11100)
	amount("Water", 22200)
	amount("BDO Home Loan", 33300)
	amount("BDO JCB CC", 44400)
	amount("Bahay", 55500)
	_, err := a.tracker.MarkPaid(kevin, bills["Water"].ID)
	require.NoError(t, err)
	_, err = a.tracker.RecordTransfer(kevin, bills["Bahay"].CycleID, domain.SheenaBPI, 60000)
	require.NoError(t, err)

	_, err = a.tracker.RecordTransfer(kevin, bills["Bahay"].CycleID, domain.SheenaPSBank, 100)
	require.NoError(t, err)
	amount("PSBank Car Loan", 66600)

	page := text(a.do("GET", "/", nil))

	assert.Contains(t, page, "January 2027")
	assert.Contains(t, page, "Sheena · PSBank ₱666.00 Transfer: sent ✓ ₱1.00 · shortfall ₱665.00")
	assert.Contains(t, page, "To settle ₱1,998.00 + 7 unknown Cash out ₱222.00 + 2 unknown")
	assert.Contains(t, page, "Kevin pays ₱222.00 + 2 unknown plus ₱111.00 charged to cards")
	assert.Contains(t, page, "Sheena · BDO ₱777.00 + 1 unknown Transfer: not sent")
	assert.Contains(t, page, "Sheena · BPI ₱555.00 + 4 unknown Transfer: sent ✓ ₱600.00 · surplus ₱45.00 so far")
	assert.Contains(t, page, "Internet PLDT due 5 Jan · in 4 days · charged to RCBC Visa Airmiles ₱111.00 Due")
	assert.Contains(t, page, "Batelec due 15 Jan unknown")
	assert.Contains(t, page, "BDO Home Loan debits 25 Jan · Relay ₱333.00 Due")
	assert.Contains(t, page, "BDO JCB CC ••5994 due 5 Feb ₱444.00 Due")
	assert.Contains(t, page, "Bahay due 21 Jan ₱555.00 Funded")
	assert.Contains(t, page, "Water due 28 Jan ₱222.00 Paid")

	at := -1
	for _, next := range []string{"Kevin pays", "Internet PLDT", "Batelec", "Unionbank", "Water",
		"Sheena · BDO", "BDO Home Loan", "BDO JCB CC", "Sheena · BPI", "Sheena · PSBank"} {
		found := strings.Index(page, next)
		assert.Greater(t, found, at, "%s is out of order", next)
		at = found
	}
}

func TestBoardMarksWhatIsOverdue(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)

	a.now = time.Date(2027, time.January, 5, 23, 59, 0, 0, domain.Manila)
	assert.NotContains(t, a.do("GET", "/", nil).Body.String(), "overdue", "nothing is late on the day itself")
	assert.Contains(t, text(a.do("GET", "/", nil)), "due 5 Jan · today")

	a.now = time.Date(2027, time.January, 6, 0, 0, 0, 0, domain.Manila)
	w := a.do("GET", "/", nil)
	assert.Equal(t, 1, strings.Count(w.Body.String(), `class="row overdue"`))
	assert.Contains(t, text(w), "due 5 Jan · 1 day overdue")
}

func TestBoardLinksToOtherMonths(t *testing.T) {
	a := signedIn(t)
	a.open(2026, time.October)
	a.open(2026, time.December)
	a.open(2027, time.January)

	page := a.do("GET", "/", nil).Body.String()
	assert.Contains(t, page, `href="/cycle/2026-12" rel="prev"`)
	assert.NotContains(t, page, `rel="next"`)
	assert.Contains(t, page, `<a href="/cycle/2026-10">October 2026 still has 13 unpaid</a>`)
	assert.NotContains(t, page, "January 2027 still has")

	page = a.do("GET", "/cycle/2026-12", nil).Body.String()
	assert.Contains(t, page, `<h1 id="month">December 2026</h1>`)
	assert.Contains(t, page, `href="/cycle/2026-10" rel="prev"`, "the nearest month there is")
	assert.Contains(t, page, `href="/cycle/2027-01" rel="next"`)
}

func TestBoardEscapesABillsName(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)
	require.NoError(t, a.db.Exec(`UPDATE bills SET name = '<script>alert(1)</script>' WHERE name = 'Water'`).Error)

	page := a.do("GET", "/", nil).Body.String()

	assert.NotContains(t, page, "<script>alert")
	assert.Contains(t, page, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestEveryBadgeTintHasAColour(t *testing.T) {
	css, err := files.ReadFile("static/app.css")
	require.NoError(t, err)
	for tint := range badgeTints {
		assert.Contains(t, string(css), fmt.Sprintf(".tint-%d ", tint))
	}
}
