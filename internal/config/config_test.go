package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setValidEnv(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "token")
	t.Setenv("TELEGRAM_GROUP_CHAT_ID", "-1001234567890")
	t.Setenv("ALLOWED_USER_IDS", "111,222")
	t.Setenv("SQLITE_PATH", "./data/bills.db")
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("COOKIE_SECURE", "")
	t.Setenv("SCHEDULER_ENABLED", "")
	t.Setenv("API_TOKEN", "")
}

func TestLoad(t *testing.T) {
	setValidEnv(t)

	cfg, err := Load()
	require.NoError(t, err)

	assert.Equal(t, "token", cfg.TelegramToken)
	assert.Equal(t, int64(-1001234567890), cfg.GroupChatID)
	assert.Equal(t, "./data/bills.db", cfg.DBPath)
	assert.True(t, cfg.SchedulerEnabled, "scheduler defaults on")
	assert.True(t, cfg.IsAllowed(111))
	assert.True(t, cfg.IsAllowed(222))
	assert.False(t, cfg.IsAllowed(333))
	assert.Equal(t, ":8080", cfg.ListenAddr)
	assert.Empty(t, cfg.APIToken)
	assert.True(t, cfg.CookieSecure, "the session cookie is secure unless told otherwise")
}

func TestLoadWithoutTelegram(t *testing.T) {
	setValidEnv(t)
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("TELEGRAM_GROUP_CHAT_ID", "")
	t.Setenv("ALLOWED_USER_IDS", "")
	t.Setenv("LISTEN_ADDR", "127.0.0.1:9000")
	t.Setenv("COOKIE_SECURE", "false")

	cfg, err := Load()
	require.NoError(t, err)

	assert.Empty(t, cfg.TelegramToken)
	assert.Equal(t, "127.0.0.1:9000", cfg.ListenAddr)
	assert.False(t, cfg.CookieSecure)
}

func TestLoadMissingRequired(t *testing.T) {
	for _, key := range []string{
		"TELEGRAM_GROUP_CHAT_ID",
		"ALLOWED_USER_IDS",
		"SQLITE_PATH",
	} {
		t.Run(key, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(key, "")

			_, err := Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), key)
		})
	}
}

func TestLoadRejectsMalformed(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		want  string
	}{
		{"chat id not a number", "TELEGRAM_GROUP_CHAT_ID", "not-a-number", "TELEGRAM_GROUP_CHAT_ID"},
		{"user id not a number", "ALLOWED_USER_IDS", "111,abc", "ALLOWED_USER_IDS"},
		{"only separators", "ALLOWED_USER_IDS", " , , ", "at least one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(tt.key, tt.value)

			_, err := Load()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestAPITokenHasToBeLong(t *testing.T) {
	setValidEnv(t)
	long := strings.Repeat("x", 32)
	t.Setenv("API_TOKEN", " "+long+" ")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, long, cfg.APIToken)

	t.Setenv("API_TOKEN", long[1:])
	_, err = Load()
	require.ErrorContains(t, err, "API_TOKEN needs at least 32 characters")
	assert.NotContains(t, err.Error(), long[1:], "the log is no place for it")
}

func TestSchedulerEnabledOptional(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{"false", false},
		{"0", false},
		{"true", true},
		{"nonsense", true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv("SCHEDULER_ENABLED", tt.raw)

			cfg, err := Load()
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.SchedulerEnabled)
		})
	}
}
