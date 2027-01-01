package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// amount enters what a Payable came to.
func (a *app) amount(p domain.Payable, cents int64) {
	a.t.Helper()
	_, err := a.tracker.SetAmount(tracker.Actor{ID: 1, Name: "Kevin"}, p.ID, cents)
	require.NoError(a.t, err)
}

func historyPath(b domain.Bill) string { return fmt.Sprintf("/history/bill/%d", b.ID) }

func TestHistoryNeedsASession(t *testing.T) {
	a := newApp(t)
	for _, path := range []string{"/history", historyPath(a.bill("Water")), "/history/payables.csv", "/history/transfers.csv"} {
		w := a.do("GET", path, nil)
		assert.Equal(t, http.StatusSeeOther, w.Code, path)
		assert.Equal(t, "/login", w.Header().Get("Location"), path)
	}
}

func TestHistoryWithNothingInIt(t *testing.T) {
	a := signedIn(t)

	w := a.do("GET", "/history", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, text(w), "No month has been opened yet.")
	assert.NotContains(t, w.Body.String(), `class="chart"`)

	w = a.do("GET", historyPath(a.bill("Water")), nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, text(w), "This Bill has not been in any month yet.")

	a.open(2027, time.January)
	w = a.do("GET", "/history", nil)
	assert.Contains(t, text(w), "No amounts have been entered yet.")
	assert.Contains(t, text(w), "Jan 2027 unknown unknown")
	assert.Contains(t, text(w), "January 2027 by Section")
	assert.NotContains(t, w.Body.String(), `class="chart"`)
	assert.NotContains(t, text(w), "₱0.00", "an unknown amount is not zero")
	w = a.do("GET", historyPath(a.bill("Water")), nil)
	assert.Contains(t, text(w), "No amounts have been entered yet.")
	assert.NotContains(t, text(w), "Average")

	require.NoError(t, a.db.Exec("DELETE FROM payables").Error)
	require.NoError(t, a.db.Exec("DELETE FROM bills").Error)
	w = a.do("GET", "/history", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, text(w), "No Bills were on the list this month.")
}

func TestHistory(t *testing.T) {
	a := signedIn(t)
	december, january := a.open(2026, time.December), a.open(2027, time.January)
	a.open(2027, time.February)
	for _, p := range december {
		a.amount(p, 10000)
	}
	a.amount(january["Water"], 22200)
	a.amount(january["Internet PLDT"], 11100)
	a.amount(january["Bahay"], 55500)

	w := a.do("GET", "/history", nil)
	page := text(w)

	assert.Contains(t, page, "Month Bills Cash out "+
		"Feb 2027 unknown unknown "+
		"Jan 2027 not final ₱777.00 + 10 unknown ₱222.00 + 2 unknown "+
		"Dec 2026 ₱1,200.00 ₱300.00")
	assert.Contains(t, page, "Jan 2027: ₱777.00 &#43; 10 unknown")
	assert.Contains(t, page, "Feb 2027: no amount yet")
	assert.Contains(t, page, "Not final: an amount is still unknown")
	assert.Contains(t, page, "January 2027 by Section ₱777.00 + 10 unknown", "the newest month with an amount")
	assert.Contains(t, page, "Utilities ₱222.00 + 1 unknown plus ₱111.00 charged to cards")
	assert.Contains(t, page, "HSBC unknown")
	assert.Contains(t, w.Body.String(), `<option value="2027-01" selected>`)
	assert.Contains(t, w.Body.String(), `<a href="/history" aria-current="page">History</a>`)
	assert.NotContains(t, w.Body.String(), "style=")

	listed, archived, _ := strings.Cut(w.Body.String(), "Archived (3)")
	assert.Contains(t, listed, `href="`+historyPath(a.bill("Water"))+`"`)
	assert.NotContains(t, listed, "GCash funds")
	assert.Contains(t, archived, `href="`+historyPath(a.bill("GCash funds"))+`"`)

	page = text(a.do("GET", "/history?month=2026-12", nil))
	assert.Contains(t, page, "December 2026 by Section ₱1,200.00")
	assert.Contains(t, page, "Utilities ₱200.00 plus ₱100.00 charged to cards")
	for _, month := range []string{"soon", "2026-13", "2020-01"} {
		w := a.do("GET", "/history?month="+month, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, month)
		assert.Contains(t, text(w), "No such month", month)
	}
}

func TestBillHistory(t *testing.T) {
	a := signedIn(t)
	november, december, january := a.open(2026, time.November), a.open(2026, time.December), a.open(2027, time.January)
	a.amount(november["Water"], 30000)
	_, err := a.tracker.MarkPaid(tracker.Actor{ID: 1, Name: "Kevin"}, november["Water"].ID)
	require.NoError(t, err)
	a.amount(december["Water"], 0)
	paidOn := time.Now().In(domain.Manila).Format("2 Jan 2006")

	w := a.do("GET", historyPath(a.bill("Water")), nil)
	page := text(w)

	assert.Contains(t, page, "Average ₱150.00 over 2 months with an amount")
	assert.Contains(t, page, "January 2027 unknown Due December 2026 Nothing was due ₱0.00 Paid "+
		"November 2026 By Kevin on "+paidOn+" ₱300.00 Paid")
	assert.Contains(t, w.Body.String(), `aria-label="What Water came to by month, Nov 2026 to Jan 2027"`)
	assert.Contains(t, w.Body.String(), fmt.Sprintf(`href="/payable/%d"`, january["Water"].ID))

	link := `href="` + historyPath(a.bill("Water")) + `"`
	assert.Contains(t, a.do("GET", billPath(a.bill("Water")), nil).Body.String(), link)
	assert.Contains(t, a.do("GET", fmt.Sprintf("/payable/%d", january["Water"].ID), nil).Body.String(), link)
	archived := a.bill("GCash funds")
	assert.Contains(t, a.do("GET", billPath(archived), nil).Body.String(), historyPath(archived))
	assert.Contains(t, text(a.do("GET", historyPath(archived), nil)), "GCash funds Archived")

	for _, id := range []string{"9999", "water", "0"} {
		w := a.do("GET", "/history/bill/"+id, nil)
		assert.Equal(t, http.StatusNotFound, w.Code, id)
		assert.Contains(t, text(w), "No such Bill", id)
	}
}

func TestBillHistoryGoesBackFurtherThanItsChart(t *testing.T) {
	a := signedIn(t)
	month := domain.Month{Year: 2025, Month: time.October}
	for range 14 {
		a.amount(a.open(month.Year, month.Month)["Water"], 10000)
		month = month.Next()
	}

	w := a.do("GET", historyPath(a.bill("Water")), nil)

	assert.Equal(t, 12, strings.Count(w.Body.String(), "<title>")-1)
	assert.Contains(t, text(w), "October 2025")
	assert.Contains(t, text(w), "over 14 months")
}

func TestChartEscapesABillsName(t *testing.T) {
	a := signedIn(t)
	a.amount(a.open(2027, time.January)["Water"], 10000)
	water := a.bill("Water")
	require.NoError(t, a.db.Exec(`UPDATE bills SET name = '"><script>alert(1)</script>' WHERE id = ?`, water.ID).Error)

	page := a.do("GET", historyPath(water), nil).Body.String()

	assert.Contains(t, page, `aria-label="What &#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt; came to in Jan 2027"`)
	assert.NotContains(t, page, "<script>alert")
}

func TestDownloads(t *testing.T) {
	a := signedIn(t)
	headers := map[string]string{
		"payables":  "month,section,bill,channel,card,due_date,amount,status,paid_at,paid_by\n",
		"transfers": "month,channel,required,sent,sent_at,sent_by\n",
	}
	for name, header := range headers {
		w := a.do("GET", "/history/"+name+".csv", nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, header, w.Body.String(), "no month yet")
	}

	water := a.open(2027, time.January)["Water"]
	a.amount(water, 10000)
	require.NoError(t, a.db.Exec(`UPDATE bills SET name = '=1+1' WHERE name = 'Water'`).Error)
	_, err := a.tracker.RecordTransfer(tracker.Actor{ID: 1, Name: "Kevin"}, water.CycleID, domain.SheenaPSBank, 500)
	require.NoError(t, err)

	w := a.do("GET", "/history/payables.csv", nil)
	assert.Equal(t, "text/csv; charset=utf-8", w.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="bills_export.csv"`, w.Header().Get("Content-Disposition"))
	assert.Contains(t, w.Body.String(), "2027-01,Utilities,'=1+1,Kevin,,2027-01-28,100.00,due,,\n")

	w = a.do("GET", "/history/transfers.csv", nil)
	assert.Equal(t, "text/csv; charset=utf-8", w.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename="transfers_export.csv"`, w.Header().Get("Content-Disposition"))
	assert.Contains(t, w.Body.String(), "2027-01,Sheena PSBank,0.00,5.00,")
}
