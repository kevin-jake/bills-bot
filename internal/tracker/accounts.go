package tracker

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"gorm.io/gorm"
)

// Accounts are about who may use the app rather than about the household's bills, so nothing
// here leaves an audit event.

var (
	// ErrSignIn does not say whether the name or the password was wrong, so that a stranger
	// cannot find out which names exist.
	ErrSignIn = errors.New("that name and password do not match")
	// ErrPasswordShort refuses a password too easy to guess from the internet.
	ErrPasswordShort = fmt.Errorf("a password needs at least %d characters", minPasswordLength)
)

const (
	minPasswordLength = 10
	// SessionLength is how long a phone stays signed in.
	SessionLength = 365 * 24 * time.Hour

	passwordScheme = "pbkdf2-sha256"
)

// passwordIterations is a variable only so that tests can lower it.
var passwordIterations = 600_000

// SetPassword creates the user with name, or replaces the password of the one there is and
// signs them out everywhere. It reports whether the user is new.
func (t *Tracker) SetPassword(name, password string) (created bool, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, domain.ErrNameRequired
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return false, ErrPasswordShort
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	hash, err := hashPassword(password, salt, passwordIterations)
	if err != nil {
		return false, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	err = t.db.Transaction(func(tx *gorm.DB) error {
		user, err := storage.FindUserByName(tx, name)
		if err != nil {
			return err
		}
		if user == nil {
			created = true
			return storage.CreateUser(tx, &storage.User{Name: name, PasswordHash: hash})
		}
		if err := storage.SetPasswordHash(tx, user.ID, hash); err != nil {
			return err
		}
		return storage.DeleteUserSessions(tx, user.ID)
	})
	return created, err
}

// SignIn checks a name and password and returns the token of a new session, which the caller
// has to keep: only its hash is stored. Anything that does not match is ErrSignIn.
func (t *Tracker) SignIn(name, password string, now time.Time) (string, error) {
	user, err := storage.FindUserByName(t.db, strings.TrimSpace(name))
	if err != nil {
		return "", err
	}
	// An unknown name is checked against a hash nothing matches, so that it takes as long to
	// refuse as a wrong password does.
	hash := fmt.Sprintf("%s$%d$$", passwordScheme, passwordIterations)
	if user != nil {
		hash = user.PasswordHash
	}
	if !passwordMatches(hash, password) || user == nil {
		return "", ErrSignIn
	}

	random := make([]byte, 32)
	rand.Read(random)
	token := base64.RawURLEncoding.EncodeToString(random)

	t.mu.Lock()
	defer t.mu.Unlock()
	return token, t.db.Transaction(func(tx *gorm.DB) error {
		if err := storage.DeleteExpiredSessions(tx, now); err != nil {
			return err
		}
		return storage.CreateSession(tx, &storage.Session{
			TokenHash: hashToken(token),
			UserID:    user.ID,
			ExpiresAt: now.Add(SessionLength).UTC(),
			CreatedAt: now.UTC(),
		})
	})
}

// SessionActor returns whoever token is signed in as, and false when the session is unknown
// or has run out.
func (t *Tracker) SessionActor(token string, now time.Time) (Actor, bool, error) {
	user, err := storage.FindSessionUser(t.db, hashToken(token))
	if err != nil || user == nil || !now.Before(user.ExpiresAt) {
		return Actor{}, false, err
	}
	return Actor{ID: user.ID, Name: user.Name}, true, nil
}

// SignOut ends the session token belongs to.
func (t *Tracker) SignOut(token string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	return storage.DeleteSession(t.db, hashToken(token))
}

// hashToken needs no salt or stretching: a token is 32 random bytes, which nobody can guess.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// hashPassword writes a password as "scheme$iterations$salt$key", so that the iterations can
// be raised later without locking anyone out.
func hashPassword(password string, salt []byte, iterations int) (string, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	encode := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("%s$%d$%s$%s", passwordScheme, iterations, encode(salt), encode(key)), nil
}

func passwordMatches(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	hash, err := hashPassword(password, salt, iterations)
	return err == nil && subtle.ConstantTimeCompare([]byte(hash), []byte(stored)) == 1
}
