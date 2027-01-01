package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserCommandNeedsOnlyTheDatabasePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bills.db")
	t.Setenv("SQLITE_PATH", path)
	t.Setenv("TELEGRAM_BOT_TOKEN", "a token without the settings that go with it")
	t.Setenv("TELEGRAM_GROUP_CHAT_ID", "")

	var out strings.Builder
	require.NoError(t, runCommand([]string{"user", "Kevin"}, strings.NewReader("correct horse\r\n"), &out))
	assert.Contains(t, out.String(), "Created Kevin.")
	out.Reset()
	require.NoError(t, runCommand([]string{"user", "Kevin"}, strings.NewReader("another horse"), &out))
	assert.Contains(t, out.String(), "Replaced the password of Kevin")

	db, err := openDatabase(path)
	require.NoError(t, err)
	_, err = tracker.New(db).SignIn("Kevin", "another horse", time.Now())
	assert.NoError(t, err)

	err = runCommand([]string{"user", "Kevin"}, strings.NewReader("short\n"), io.Discard)
	assert.ErrorIs(t, err, tracker.ErrPasswordShort)
}

func TestUnknownCommandsAreRefused(t *testing.T) {
	for _, args := range [][]string{{"user"}, {"user", "Kevin", "Jake"}, {"serve", "now"}} {
		assert.ErrorContains(t, runCommand(args, strings.NewReader(""), io.Discard), "usage")
	}
}
