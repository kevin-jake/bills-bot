package storage

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// User is a row of the users table.
type User struct {
	ID           int64 `gorm:"primaryKey"`
	Name         string
	PasswordHash string
	CreatedAt    time.Time
}

// TableName pins the table.
func (User) TableName() string { return "users" }

// Session is a row of the sessions table: one signed-in phone or browser.
type Session struct {
	TokenHash string `gorm:"primaryKey"`
	UserID    int64
	ExpiresAt time.Time
	CreatedAt time.Time
}

// TableName pins the table.
func (Session) TableName() string { return "sessions" }

// SessionUser is a User together with when the session that named them runs out.
type SessionUser struct {
	User
	ExpiresAt time.Time
}

// FindUserByName looks a User up case-insensitively, or returns nil when there is none.
func FindUserByName(db *gorm.DB, name string) (*User, error) {
	var found []User
	err := db.Where("name = ? COLLATE NOCASE", name).Limit(1).Find(&found).Error
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// CreateUser inserts u and fills in its id.
func CreateUser(db *gorm.DB, u *User) error {
	if err := db.Create(u).Error; err != nil {
		return fmt.Errorf("create user %q: %w", u.Name, err)
	}
	return nil
}

// SetPasswordHash replaces a User's password hash.
func SetPasswordHash(db *gorm.DB, userID int64, hash string) error {
	err := db.Model(&User{}).Where("id = ?", userID).Update("password_hash", hash).Error
	if err != nil {
		return fmt.Errorf("set password of user %d: %w", userID, err)
	}
	return nil
}

// CreateSession inserts s.
func CreateSession(db *gorm.DB, s *Session) error {
	if err := db.Create(s).Error; err != nil {
		return fmt.Errorf("create session for user %d: %w", s.UserID, err)
	}
	return nil
}

// FindSessionUser returns whoever a session belongs to, expired or not, or nil when there is
// no such session.
func FindSessionUser(db *gorm.DB, tokenHash string) (*SessionUser, error) {
	var found []SessionUser
	err := db.Raw(`
		SELECT users.*, sessions.expires_at AS expires_at
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ?`, tokenHash).Scan(&found).Error
	if err != nil {
		return nil, fmt.Errorf("find session: %w", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// DeleteSession removes one session.
func DeleteSession(db *gorm.DB, tokenHash string) error {
	if err := db.Where("token_hash = ?", tokenHash).Delete(&Session{}).Error; err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteUserSessions removes every session of a User.
func DeleteUserSessions(db *gorm.DB, userID int64) error {
	if err := db.Where("user_id = ?", userID).Delete(&Session{}).Error; err != nil {
		return fmt.Errorf("delete sessions of user %d: %w", userID, err)
	}
	return nil
}

// DeleteExpiredSessions removes the sessions that ran out before now.
func DeleteExpiredSessions(db *gorm.DB, now time.Time) error {
	if err := db.Where("expires_at < ?", now.UTC()).Delete(&Session{}).Error; err != nil {
		return fmt.Errorf("delete expired sessions: %w", err)
	}
	return nil
}
