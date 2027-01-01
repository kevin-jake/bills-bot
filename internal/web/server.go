// Package web serves the app's screens as pages. It decides who is signed in and turns what
// the tracker says into HTML; the household's rules live elsewhere.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/kevin-jake/bills-bot/internal/config"
	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/report"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

//go:embed templates static
var files embed.FS

// pages holds each page parsed together with the layout it sits in.
var pages = map[string]*template.Template{
	"bill":         parsePage("bill"),
	"bill-history": parsePage("bill-history"),
	"bills":        parsePage("bills"),
	"board":        parsePage("board"),
	"history":      parsePage("history"),
	"login":        parsePage("login"),
	"message":      parsePage("message"),
	"payable":      parsePage("payable"),
	"transfer":     parsePage("transfer"),
}

func parsePage(name string) *template.Template {
	return template.Must(template.New("layout.html").
		Funcs(template.FuncMap{
			"pesos":  domain.FormatPesos,
			"day":    func(t time.Time) string { return t.In(domain.Manila).Format("2 Jan 2006") },
			"moment": func(t time.Time) string { return t.In(domain.Manila).Format("2 Jan 2006, 3:04 pm") },
		}).
		ParseFS(files, "templates/layout.html", "templates/"+name+".html"))
}

// staticETag changes whenever any static file does, which lets a phone keep its copy and only
// ask whether it is still good.
var staticETag = func() string {
	sum := sha256.New()
	err := fs.WalkDir(files, "static", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := files.ReadFile(path)
		sum.Write(content)
		return err
	})
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(`"%x"`, sum.Sum(nil)[:8])
}()

type server struct {
	tracker      *tracker.Tracker
	now          func() time.Time
	cookieSecure bool
	// apiToken is what a machine sends to record a statement. Empty turns that off.
	apiToken string
	logos    logoDir
	logins   limiter
}

// New returns the web server, ready to listen on cfg.ListenAddr.
func New(cfg *config.Config, tr *tracker.Tracker) *http.Server {
	return &http.Server{
		Addr: cfg.ListenAddr,
		Handler: newHandler(tr, time.Now, cfg.CookieSecure, cfg.APIToken,
			logoDir(filepath.Join(filepath.Dir(cfg.DBPath), "logos"))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
}

func newHandler(tr *tracker.Tracker, now func() time.Time, cookieSecure bool, apiToken string, logos logoDir) http.Handler {
	s := &server{tracker: tr, now: now, cookieSecure: cookieSecure, apiToken: apiToken, logos: logos}

	signedIn := http.NewServeMux()
	signedIn.HandleFunc("GET /{$}", s.currentBoard)
	signedIn.HandleFunc("GET /cycle/{month}", s.monthBoard)
	signedIn.HandleFunc("POST /cycle", s.openCycle)
	signedIn.HandleFunc("GET /payable/{id}", s.payable)
	signedIn.HandleFunc("POST /payable/{id}/amount", s.changePayable(s.setAmount))
	signedIn.HandleFunc("POST /payable/{id}/due-date", s.changePayable(s.setDueDate))
	signedIn.HandleFunc("POST /payable/{id}/due-date/reset", s.changePayable(s.resetDueDate))
	signedIn.HandleFunc("POST /payable/{id}/paid", s.changePayable(s.markPaid))
	signedIn.HandleFunc("POST /payable/{id}/undo", s.changePayable(s.undo))
	signedIn.HandleFunc("GET /cycle/{month}/transfer/{channel}", s.transfer)
	signedIn.HandleFunc("POST /cycle/{month}/transfer/{channel}", s.changeTransfer(s.recordTransfer))
	signedIn.HandleFunc("POST /cycle/{month}/transfer/{channel}/undo", s.changeTransfer(s.undoTransfer))
	signedIn.HandleFunc("GET /bills", s.bills)
	signedIn.HandleFunc("POST /bills", s.addBill)
	signedIn.HandleFunc("GET /bills/new", s.bill)
	signedIn.HandleFunc("GET /bills/{id}", s.bill)
	signedIn.HandleFunc("POST /bills/{id}", s.changeBill(s.editBill, "/bills#bill-%d"))
	signedIn.HandleFunc("POST /bills/{id}/move", s.changeBill(s.moveBill, "/bills/%d#order"))
	signedIn.HandleFunc("POST /bills/{id}/archive", s.changeBill(s.archiveBill, "/bills#bill-%d"))
	signedIn.HandleFunc("POST /bills/{id}/restore", s.changeBill(s.restoreBill, "/bills#bill-%d"))
	signedIn.HandleFunc("GET /bills/{id}/logo", s.logo)
	signedIn.HandleFunc("POST /bills/{id}/logo", s.changeBill(s.saveLogo, "/bills/%d"))
	signedIn.HandleFunc("POST /bills/{id}/logo/remove", s.changeBill(s.removeLogo, "/bills/%d"))
	signedIn.HandleFunc("POST /sections", s.addSection)
	signedIn.HandleFunc("POST /sections/move", s.moveSection)
	signedIn.HandleFunc("GET /history", s.history)
	signedIn.HandleFunc("GET /history/bill/{id}", s.billHistory)
	signedIn.HandleFunc("GET /history/payables.csv", s.download(report.PayablesFile, report.PayablesCSV))
	signedIn.HandleFunc("GET /history/transfers.csv", s.download(report.TransfersFile, report.TransfersCSV))
	signedIn.HandleFunc("GET /api/reminders", s.reminders)
	signedIn.HandleFunc("POST /logout", s.signOut)

	public := http.NewServeMux()
	public.HandleFunc("GET /login", s.loginPage)
	public.HandleFunc("POST /login", s.signIn)
	public.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	public.HandleFunc("GET /static/{file}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", staticETag)
		http.ServeFileFS(w, r, files, "static/"+r.PathValue("file"))
	})
	public.HandleFunc("POST /api/bills/{id}/payable", s.recordStatement)
	public.Handle("/", s.requireSession(signedIn))

	return withHeaders(http.NewCrossOriginProtection().Handler(public))
}

// withHeaders sets what every response carries. Static files loosen Cache-Control themselves.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type actorKey struct{}

// requireSession lets only signed-in people through. A page sends everyone else to sign in;
// a path under /api/ answers 401, since what calls it cannot fill in a form.
func (s *server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var actor tracker.Actor
		var ok bool
		if cookie, err := r.Cookie(sessionCookie); err == nil {
			actor, ok, err = s.tracker.SessionActor(cookie.Value, s.now())
			if err != nil {
				s.fail(w, r, err)
				return
			}
		}
		switch {
		case ok:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, actor)))
		case strings.HasPrefix(r.URL.Path, "/api/"):
			http.Error(w, "sign in first", http.StatusUnauthorized)
		default:
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		}
	})
}

// actorOf returns who is signed in. It is the zero Actor outside requireSession.
func actorOf(r *http.Request) tracker.Actor {
	actor, _ := r.Context().Value(actorKey{}).(tracker.Actor)
	return actor
}

// view is what the layout is given. Data is the page's own.
type view struct {
	Page  string
	Title string
	// User is who is signed in, and empty on the sign-in page, which has no navigation.
	User string
	Data any
}

// render writes a page. It renders to a buffer first, so that a template that fails becomes
// an error rather than half a page.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, page, title string, data any) {
	var body bytes.Buffer
	err := pages[page].Execute(&body, view{Page: page, Title: title, User: actorOf(r).Name, Data: data})
	if err != nil {
		log.Printf("web: render %s: %v", page, err)
		http.Error(w, "Something went wrong on the server.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := body.WriteTo(w); err != nil {
		log.Printf("web: send %s: %v", page, err)
	}
}

// notice is what the message page is given.
type notice struct {
	Text string
	// CanOpen is a month to offer to open, or nil.
	CanOpen *domain.Month
}

// message shows a page that only says something, under title.
func (s *server) message(w http.ResponseWriter, r *http.Request, status int, title, text string) {
	s.render(w, r, status, "message", title, notice{Text: text})
}

// fail answers an error that is the server's own. The details go to the log only.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("web: %s %s: %v", r.Method, r.URL.Path, err)
	s.message(w, r, http.StatusInternalServerError, "Something went wrong",
		"The server could not do that. Try again; if it keeps happening, its log says why.")
}
