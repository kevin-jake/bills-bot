package web

import (
	"bytes"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The start of each kind of image is all that decides what it is.
const (
	png = "\x89PNG\r\n\x1a\n and the rest"
	gif = "GIF89a and the rest"
)

func (a *app) bill(name string) domain.Bill {
	a.t.Helper()
	all, err := a.tracker.AllBills()
	require.NoError(a.t, err)
	for _, bill := range all {
		if bill.Name == name {
			return bill
		}
	}
	a.t.Fatalf("no Bill called %q", name)
	return domain.Bill{}
}

func billPath(b domain.Bill) string { return fmt.Sprintf("/bills/%d", b.ID) }

// with is form with some fields set otherwise.
func with(form url.Values, fields ...string) url.Values {
	form = maps.Clone(form)
	for i := 0; i < len(fields); i += 2 {
		form[fields[i]] = []string{fields[i+1]}
	}
	return form
}

// upload posts a file to path as a browser does, claiming that it is a PNG.
func (a *app) upload(path, filename, content string) *httptest.ResponseRecorder {
	a.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(map[string][]string{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="logo"; filename=%q`, filename)},
		"Content-Type":        {"image/png"},
	})
	require.NoError(a.t, err)
	_, err = part.Write([]byte(content))
	require.NoError(a.t, err)
	require.NoError(a.t, form.Close())
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	if a.cookie != nil {
		r.AddCookie(a.cookie)
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w
}

// logoURL is where the page at path says its Bill's logo is, or empty.
func (a *app) logoURL(path string) string {
	a.t.Helper()
	_, after, _ := strings.Cut(a.do("GET", path, nil).Body.String(), `<img class="badge logo" src="`)
	src, _, _ := strings.Cut(after, `"`)
	return src
}

func TestBillsNeedASession(t *testing.T) {
	a := newApp(t)
	water := a.bill("Water")
	for _, path := range []string{"/bills", "/bills/new", billPath(water), billPath(water) + "/logo"} {
		w := a.do("GET", path, nil)
		assert.Equal(t, "/login", w.Header().Get("Location"), path)
	}
	for _, path := range []string{"/bills", billPath(water), billPath(water) + "/move", billPath(water) + "/archive",
		billPath(water) + "/restore", billPath(water) + "/logo/remove", "/sections", "/sections/move"} {
		a.accepted(path, url.Values{"name": {"Other"}, "to": {"up"}}, "/login")
	}
	assert.Equal(t, "/login", a.upload(billPath(water)+"/logo", "a.png", png).Header().Get("Location"))
	assert.Equal(t, water, a.bill("Water"))
	assert.NoDirExists(t, string(a.logos))
}

func TestBillsPage(t *testing.T) {
	a := signedIn(t)

	w := a.do("GET", "/bills", nil)
	page := text(w)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, page, "BDO JCB CC ••5994 Sheena · BDO · due 5 next month")
	assert.Contains(t, page, "BDO Home Loan Sheena · BDO · due 25 Auto-debited")
	assert.Contains(t, page, "Internet PLDT Charged to RCBC Visa Airmiles · due 5")
	assert.Contains(t, page, "Water Kevin · due 28")
	assert.Contains(t, page, "Archived (3) ")
	assert.Contains(t, page, "GCash funds Kevin · no Due day Restore")
	assert.Contains(t, w.Body.String(), `<a href="/bills" aria-current="page">Bills</a>`)
	assert.Contains(t, w.Body.String(), `<a class="row" href="`+billPath(a.bill("Water"))+`">`)
	assert.NotContains(t, a.do("GET", "/bills/new", nil).Body.String(), "aria-current")
}

func TestSections(t *testing.T) {
	a := signedIn(t)
	a.refused("/sections", url.Values{"name": {" "}}, http.StatusUnprocessableEntity, "A name is required.")
	w := a.refused("/sections", url.Values{"name": {"bdo"}}, http.StatusConflict, "There is already a section with that name: BDO.")
	assert.Contains(t, w.Body.String(), `value="bdo"`)
	assert.Contains(t, w.Body.String(), `<details class="group more" open>`)

	a.accepted("/sections", url.Values{"name": {"Streaming"}}, "/bills#section-10")
	a.credited("section.add", 1, "Kevin")
	assert.Contains(t, a.do("GET", "/bills", nil).Body.String(), `aria-label="Move Streaming up"`, "listed though it is empty")

	a.accepted("/sections/move", url.Values{"name": {"Streaming"}, "to": {"up"}}, "/bills#section-10")
	a.credited("section.reorder", 1, "Kevin")
	sections, err := a.tracker.Sections()
	require.NoError(t, err)
	assert.Equal(t, "Streaming", sections[len(sections)-2].Name)
	a.refused("/sections/move", url.Values{"name": {"Streaming"}, "to": {"away"}}, http.StatusUnprocessableEntity, "Say up, down,")
	a.refused("/sections/move", url.Values{"name": {"Sundries"}, "to": {"up"}}, http.StatusUnprocessableEntity,
		"There is no section with that name: Sundries.")
}

func TestAddABill(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)
	form := url.Values{"name": {"Netflix"}, "section": {"Utilities"}, "channel": {"charged_to_card"}, "card": {"BPI Visa CC"},
		"due-day": {"9"}, "next-month": {"1"}, "last4": {"1234"}, "auto-debited": {"1"}}
	page := a.do("GET", "/bills/new", nil).Body.String()
	assert.Contains(t, page, "<option>BPI Visa CC</option>")
	assert.NotContains(t, page, "<option>Water</option>", "only a Bill with card digits is a card")

	a.accepted("/bills", form, "/bills#bill-17")
	a.credited("bill.add", 1, "Kevin")
	added := a.bill("Netflix")
	assert.Equal(t, domain.Bill{ID: 17, Name: "Netflix", SectionID: 9, Channel: domain.ChargedToCard, CardName: "BPI Visa CC",
		CardLast4: "1234", DueDay: 9, DueNextMonth: true, AutoDebited: true, DisplayOrder: 5}, added)
	assert.Contains(t, text(a.do("GET", "/", nil)), "Netflix ••1234 debits 9 Feb")

	form.Set("name", "Spotify")
	for _, tt := range []struct {
		field, typed string
		status       int
		why          string
	}{
		{"name", "water", http.StatusConflict, "There is already a bill with that name: Water."},
		{"name", " ", http.StatusUnprocessableEntity, "A name is required."},
		{"section", "Sundries", http.StatusUnprocessableEntity, "There is no section with that name: Sundries."},
		{"channel", "venmo", http.StatusUnprocessableEntity, "That is not a payment channel"},
		{"card", "", http.StatusUnprocessableEntity, "A bill charged to a card needs the card"},
		{"card", "Water", http.StatusUnprocessableEntity, "That card is not on the list"},
		{"due-day", "32", http.StatusUnprocessableEntity, "A due day is a day of the month, 1 to 31."},
		{"due-day", "0", http.StatusUnprocessableEntity, "A due day is"},
		{"due-day", "x9", http.StatusUnprocessableEntity, "A due day is"},
		{"last4", "12a4", http.StatusUnprocessableEntity, "A card&#39;s last four digits are four numbers"},
	} {
		typed := with(form, tt.field, tt.typed)
		body := a.refused("/bills", typed, tt.status, tt.why).Body.String()
		for _, field := range []string{"name", "due-day", "last4"} {
			assert.Contains(t, body, fmt.Sprintf(`name="%s" value="%s"`, field, typed.Get(field)), tt.field)
		}
		assert.Contains(t, body, `name="next-month" value="1" checked`)
		assert.Contains(t, body, `name="auto-debited" value="1" checked`)
		if tt.field != "section" {
			assert.Contains(t, body, "<option selected>Utilities</option>")
		}
		if tt.field != "card" {
			assert.Contains(t, body, "<option selected>BPI Visa CC</option>")
		}
	}

	a.accepted("/bills", url.Values{"name": {"Spotify"}, "section": {"Utilities"}, "channel": {"kevin_direct"},
		"card": {"BPI Visa CC"}}, "/bills#bill-18")
	assert.Empty(t, a.bill("Spotify").CardName, "a card left chosen counts only when charged to one")
}

func TestEditABill(t *testing.T) {
	a := signedIn(t)
	bills := a.open(2027, time.January)
	card, charge := a.bill("RCBC Visa Airmiles"), a.bill("Internet PLDT")
	page := a.do("GET", billPath(charge), nil).Body.String()
	assert.Contains(t, page, `name="name" value="Internet PLDT"`)
	assert.Contains(t, page, `<option value="charged_to_card" selected>Charged to card</option>`)
	assert.Contains(t, page, "<option selected>RCBC Visa Airmiles</option>")
	assert.Contains(t, page, "Unpaid Payables move with the Bill.")

	form := url.Values{"name": {"Airmiles"}, "section": {"RCBC"}, "channel": {"kevin_direct"}, "due-day": {"28"}, "last4": {"1234"}}
	a.refused(billPath(card), with(form, "name", "Water"), http.StatusConflict, "There is already a bill with that name")
	w := a.refused(billPath(card), with(form, "due-day", "45"), http.StatusUnprocessableEntity, "A due day is")
	assert.Contains(t, w.Body.String(), `name="name" value="Airmiles"`, "what was typed is still there")
	assert.Equal(t, card, a.bill("RCBC Visa Airmiles"))

	a.accepted(billPath(card), form, fmt.Sprintf("/bills#bill-%d", card.ID))
	a.credited("bill.rename", 1, "Kevin")
	assert.Equal(t, "Airmiles", a.bill("Internet PLDT").CardName)
	assert.Equal(t, domain.KevinDirect, a.payable(bills["RCBC Visa Airmiles"].ID).Channel)

	// A card that has left the list stays chosen on what is still charged to it.
	a.accepted(billPath(card)+"/archive", url.Values{}, fmt.Sprintf("/bills#bill-%d", card.ID))
	assert.Contains(t, a.do("GET", billPath(charge), nil).Body.String(), "<option selected>Airmiles</option>")
	a.accepted(billPath(charge), url.Values{"name": {"Internet"}, "section": {"Utilities"}, "channel": {"charged_to_card"},
		"card": {"Airmiles"}, "due-day": {"5"}}, fmt.Sprintf("/bills#bill-%d", charge.ID))
}

func TestMoveABill(t *testing.T) {
	a := signedIn(t)
	loan := a.bill("BDO Home Loan")
	page := text(a.do("GET", billPath(loan), nil))
	assert.Contains(t, page, "3 of 3 under BDO Move up")
	assert.NotContains(t, page, "Move down")

	a.accepted(billPath(loan)+"/move", url.Values{"to": {"up"}}, billPath(loan)+"#order")
	assert.Contains(t, text(a.do("GET", billPath(loan), nil)), "2 of 3 under BDO Move up Move down")
	a.refused(billPath(loan)+"/move", url.Values{"to": {"away"}}, http.StatusUnprocessableEntity, "Say up, down,")
}

func TestArchiveAndRestoreABill(t *testing.T) {
	a := signedIn(t)
	a.open(2027, time.January)
	water := a.bill("Water")
	path, row := billPath(water), fmt.Sprintf("/bills#bill-%d", water.ID)
	a.refused(path+"/restore", url.Values{}, http.StatusConflict, "That bill is already on the list: Water.")

	a.accepted(path+"/archive", url.Values{}, row)
	a.credited("bill.archive", 1, "Kevin")
	assert.NotContains(t, text(a.do("GET", "/", nil)), "Water")
	page := a.do("GET", path, nil).Body.String()
	assert.Contains(t, page, `action="`+path+`/restore"`)
	assert.NotContains(t, page, `action="`+path+`"`)
	a.refused(path+"/archive", url.Values{}, http.StatusConflict, "That bill has been archived: Water.")
	a.refused(path, url.Values{"name": {"Maynilad"}, "section": {"Utilities"}, "channel": {"kevin_direct"}},
		http.StatusConflict, "That bill has been archived: Water.")
	a.refused(path+"/logo/remove", url.Values{}, http.StatusConflict, "That bill has been archived.")

	a.accepted(path+"/restore", url.Values{}, row)
	assert.Contains(t, text(a.do("GET", "/", nil)), "Water due 28 Jan")
}

func TestAnUnknownBillIsNotFound(t *testing.T) {
	a := signedIn(t)
	for _, path := range []string{"/bills/9999", "/bills/water", "/bills/..%2fbills.db"} {
		assert.Equal(t, http.StatusNotFound, a.do("GET", path, nil).Code, path)
		assert.Equal(t, http.StatusNotFound, a.do("GET", path+"/logo", nil).Code, path)
		assert.Equal(t, http.StatusNotFound, a.upload(path+"/logo", "a.png", png).Code, path)
		for _, action := range []string{"", "/move", "/archive", "/restore", "/logo/remove"} {
			a.refused(path+action, url.Values{"name": {"X"}, "to": {"up"}}, http.StatusNotFound, "No such Bill")
		}
	}
	assert.NoDirExists(t, string(a.logos))
}

func TestLogo(t *testing.T) {
	a := signedIn(t)
	water := a.open(2027, time.January)["Water"]
	path := fmt.Sprintf("/bills/%d", water.BillID)
	assert.Empty(t, a.logoURL(path))
	assert.Equal(t, http.StatusNotFound, a.do("GET", path+"/logo", nil).Code)

	w := a.upload(path+"/logo", "../../water.svg", png)
	assert.Equal(t, http.StatusSeeOther, w.Code, "neither the name nor the claimed type decides")
	assert.Equal(t, path, w.Header().Get("Location"))
	entries, err := os.ReadDir(string(a.logos))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, fmt.Sprint(water.BillID), entries[0].Name())

	first := a.logoURL(path)
	for _, page := range []string{"/", payablePath(water), "/bills"} {
		assert.Equal(t, first, a.logoURL(page), page)
	}
	w = a.do("GET", first, nil)
	assert.Equal(t, png, w.Body.String())
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Cache-Control"), "private, max-age=")

	a.accepted(path+"/archive", url.Values{}, fmt.Sprintf("/bills#bill-%d", water.BillID))
	assert.Equal(t, first, a.logoURL("/bills"), "an archived Bill keeps its logo")
	assert.Equal(t, http.StatusConflict, a.upload(path+"/logo", "a.gif", gif).Code)
	a.accepted(path+"/restore", url.Values{}, fmt.Sprintf("/bills#bill-%d", water.BillID))

	assert.Equal(t, http.StatusSeeOther, a.upload(path+"/logo", "a.png", gif).Code)
	second := a.logoURL(path)
	assert.NotEqual(t, first, second, "a new upload is a new address")
	assert.Equal(t, "image/gif", a.do("GET", second, nil).Header().Get("Content-Type"))

	a.accepted(path+"/logo/remove", url.Values{}, path)
	assert.Empty(t, a.logoURL(path))
	a.accepted(path+"/logo/remove", url.Values{}, path)
}

func TestLogoRefusals(t *testing.T) {
	a := signedIn(t)
	path := billPath(a.bill("Water"))
	require.Equal(t, http.StatusSeeOther, a.upload(path+"/logo", "a.png", png).Code)
	before := a.logoURL(path)

	for name, tt := range map[string]struct{ content, why string }{
		"svg":              {`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, "PNG, JPEG, WebP or GIF"},
		"svg with a head":  {`<?xml version="1.0"?><svg/>`, "PNG, JPEG, WebP or GIF"},
		"html":             {"<!DOCTYPE html><script>alert(1)</script>", "PNG, JPEG, WebP or GIF"},
		"pdf":              {"%PDF-1.7", "PNG, JPEG, WebP or GIF"},
		"empty":            {"", "Choose an image first."},
		"just over":        {png + strings.Repeat("x", maxLogoBytes-len(png)+1), "up to 2 MB"},
		"past all reading": {png + strings.Repeat("x", maxUploadBytes), "up to 2 MB"},
	} {
		w := a.upload(path+"/logo", "a.png", tt.content)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code, name)
		assert.Contains(t, text(w), tt.why, name)
		assert.Contains(t, w.Body.String(), `name="name" value="Water"`, name)
	}
	a.refused(path+"/logo", url.Values{}, http.StatusUnprocessableEntity, "Choose an image first.")
	assert.Equal(t, before, a.logoURL(path), "the one it had is still there")

	assert.Equal(t, http.StatusSeeOther, a.upload(path+"/logo", "a.png", png+strings.Repeat("x", maxLogoBytes-len(png))).Code)
	entries, err := os.ReadDir(string(a.logos))
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no half-written upload is left behind")
}
