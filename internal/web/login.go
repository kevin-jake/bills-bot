package web

import (
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/kevin-jake/bills-bot/internal/tracker"
)

const sessionCookie = "session"

// loginForm is what the sign-in page is given.
type loginForm struct {
	Name  string
	Error string
}

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "login", "Sign in", loginForm{})
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	page := loginForm{Name: r.PostFormValue("name")}

	now := s.now()
	if !s.logins.allow(now) {
		page.Error = "Too many wrong passwords. Wait 15 minutes, then try again."
		s.render(w, r, http.StatusTooManyRequests, "login", "Sign in", page)
		return
	}
	token, err := s.tracker.SignIn(page.Name, r.PostFormValue("password"), now)
	if errors.Is(err, tracker.ErrSignIn) {
		page.Error = "That name and password do not match."
		s.render(w, r, http.StatusUnauthorized, "login", "Sign in", page)
		return
	}
	s.logins.forgive(now)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSessionCookie(w, token, int(tracker.SessionLength.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.tracker.SignOut(cookie.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.setSessionCookie(w, "", -1)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// setSessionCookie keeps the session for maxAge seconds; a negative maxAge removes it.
func (s *server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

const (
	maxLoginFailures = 10
	loginWindow      = 15 * time.Minute
)

// limiter slows down guessing at passwords.
//
// shortcut: one count in memory for everybody, so a stranger guessing can keep the household
// from signing in (signed-in phones are unaffected) and a restart forgets it. Count per
// address once the proxies in front pass the caller's on in a header that can be trusted.
type limiter struct {
	mu       sync.Mutex
	attempts []time.Time
}

// allow counts an attempt at now as a failure, and reports whether it may go ahead. Counting
// first is what stops a burst of guesses sent at once from all getting through.
func (l *limiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.attempts = slices.DeleteFunc(l.attempts, func(at time.Time) bool {
		return now.Sub(at) >= loginWindow
	})
	if len(l.attempts) >= maxLoginFailures {
		return false
	}
	l.attempts = append(l.attempts, now)
	return true
}

// forgive takes back the attempt counted at now, because it did not fail.
func (l *limiter) forgive(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if i := slices.Index(l.attempts, now); i >= 0 {
		l.attempts = slices.Delete(l.attempts, i, i+1)
	}
}
