package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setValidEnv(t *testing.T) {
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
	assert.Equal(t, "./data/bills.db", cfg.DBPath)
	assert.True(t, cfg.SchedulerEnabled, "scheduler defaults on")
	assert.Equal(t, ":8080", cfg.ListenAddr)
	assert.Empty(t, cfg.APIToken)
	assert.True(t, cfg.CookieSecure, "the session cookie is secure unless told otherwise")

	t.Setenv("LISTEN_ADDR", "127.0.0.1:9000")
	t.Setenv("COOKIE_SECURE", "false")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:9000", cfg.ListenAddr)
	assert.False(t, cfg.CookieSecure)
}

func TestLoadNeedsTheDatabasePath(t *testing.T) {
	setValidEnv(t)
	t.Setenv("SQLITE_PATH", " ")

	_, err := Load()
	assert.ErrorContains(t, err, "SQLITE_PATH")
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
