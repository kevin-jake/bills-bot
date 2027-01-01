package tracker_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const password = "correct horse"

func TestSignInAndOut(t *testing.T) {
	tr, db := newTracker(t)
	now := time.Now()
	created, err := tr.SetPassword(" Kevin ", password)
	require.NoError(t, err)
	assert.True(t, created)

	token, err := tr.SignIn("kevin", password, now)
	require.NoError(t, err, "a name is matched whatever its case")
	actor, ok, err := tr.SessionActor(token, now)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, tracker.Actor{ID: 1, Name: "Kevin"}, actor)

	_, ok, err = tr.SessionActor(token, now.Add(tracker.SessionLength))
	require.NoError(t, err)
	assert.False(t, ok, "a session runs out after a year")

	var user storage.User
	require.NoError(t, db.First(&user).Error)
	assert.Equal(t, 600_000, tracker.RealPasswordIterations)
	assert.True(t, strings.HasPrefix(user.PasswordHash, "pbkdf2-sha256$2$"), user.PasswordHash)
	var session storage.Session
	require.NoError(t, db.First(&session).Error)
	assert.NotContains(t, session.TokenHash, token, "only the hash of the token is kept")

	require.NoError(t, tr.SignOut(token))
	_, ok, err = tr.SessionActor(token, now)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestSignInRefusals(t *testing.T) {
	tr, db := newTracker(t)
	_, err := tr.SetPassword("Kevin", password)
	require.NoError(t, err)

	for _, try := range [][2]string{{"Kevin", "wrong horse"}, {"Kevin", ""}, {"Nobody", password}, {"Nobody", ""}} {
		_, err := tr.SignIn(try[0], try[1], time.Now())
		assert.ErrorIs(t, err, tracker.ErrSignIn, "%v", try)
	}

	require.NoError(t, db.Exec("UPDATE users SET password_hash = 'garbage'").Error)
	_, err = tr.SignIn("Kevin", password, time.Now())
	assert.ErrorIs(t, err, tracker.ErrSignIn)
}

func TestSetPasswordAgainSignsThePersonOut(t *testing.T) {
	tr, _ := newTracker(t)
	_, err := tr.SetPassword("Kevin", password)
	require.NoError(t, err)
	_, err = tr.SetPassword("Sheena", password)
	require.NoError(t, err)
	kevins, err := tr.SignIn("Kevin", password, time.Now())
	require.NoError(t, err)
	sheenas, err := tr.SignIn("Sheena", password, time.Now())
	require.NoError(t, err)

	created, err := tr.SetPassword("KEVIN", "another horse")
	require.NoError(t, err)
	assert.False(t, created)

	_, ok, _ := tr.SessionActor(kevins, time.Now())
	assert.False(t, ok)
	_, ok, _ = tr.SessionActor(sheenas, time.Now())
	assert.True(t, ok, "nobody else is signed out")
	_, err = tr.SignIn("Kevin", password, time.Now())
	assert.ErrorIs(t, err, tracker.ErrSignIn)
	_, err = tr.SignIn("Kevin", "another horse", time.Now())
	assert.NoError(t, err)
}

func TestSetPasswordRefusals(t *testing.T) {
	tr, _ := newTracker(t)
	_, err := tr.SetPassword("  ", password)
	assert.ErrorIs(t, err, domain.ErrNameRequired)
	_, err = tr.SetPassword("Kevin", "nine char")
	assert.ErrorIs(t, err, tracker.ErrPasswordShort)
}

func TestExpiredSessionsAreClearedOnTheNextSignIn(t *testing.T) {
	tr, db := newTracker(t)
	_, err := tr.SetPassword("Kevin", password)
	require.NoError(t, err)
	old := time.Now().Add(-tracker.SessionLength - time.Hour)
	for _, at := range []time.Time{old, time.Now(), time.Now()} {
		_, err = tr.SignIn("Kevin", password, at)
		require.NoError(t, err)
	}

	var left int64
	require.NoError(t, db.Model(&storage.Session{}).Count(&left).Error)
	assert.Equal(t, int64(2), left)
}

func TestUsersMigrationKeepsTheActorsOfOldEvents(t *testing.T) {
	tr, db := newTracker(t)
	_, _, err := tr.OpenCycle(kevin, september)
	require.NoError(t, err)
	_, _, err = tr.OpenCycle(tracker.Actor{ID: 1, Name: "Kevin"}, august)
	require.NoError(t, err)

	dir, err := storage.FindMigrationsDir()
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, goose.DownTo(sqlDB, dir, 4))
	var ids []int64
	require.NoError(t, db.Raw("SELECT actor_telegram_id FROM events ORDER BY id").Scan(&ids).Error)
	assert.Equal(t, []int64{kevin.ID, 1}, ids)
	require.NoError(t, storage.Migrate(db, dir))

	names, err := tr.ActorNames()
	require.NoError(t, err)
	assert.Equal(t, domain.Names{kevin.ID: "Kevin", 1: "Kevin"}, names, "old id and new both resolve")
}
