// Package config loads and validates every setting the app needs, once, at startup.
// A missing or malformed required value is a fatal error: the app should crash loudly
// rather than run half-configured.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Config is the fully validated runtime configuration.
type Config struct {
	// DBPath is the SQLite file. In Docker this is on the mounted volume.
	DBPath string
	// SchedulerEnabled lets the app open each Cycle by itself. Off during local dev.
	SchedulerEnabled bool
	// ListenAddr is where the web server listens.
	ListenAddr string
	// CookieSecure keeps the session cookie off plain http. False is only for a server reached
	// without TLS on the home network.
	CookieSecure bool
	// APIToken is what a machine sends to record a statement. Empty turns that route off.
	APIToken string
}

// minAPITokenLength keeps the token beyond guessing, since nothing slows the guesses down.
const minAPITokenLength = 32

// Load reads configuration from the environment.
func Load() (*Config, error) {
	dbPath, err := DBPath()
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		DBPath:           dbPath,
		SchedulerEnabled: optionalBool("SCHEDULER_ENABLED", true),
		ListenAddr:       strings.TrimSpace(os.Getenv("LISTEN_ADDR")),
		CookieSecure:     optionalBool("COOKIE_SECURE", true),
		APIToken:         strings.TrimSpace(os.Getenv("API_TOKEN")),
	}
	if cfg.APIToken != "" && utf8.RuneCountInString(cfg.APIToken) < minAPITokenLength {
		return nil, fmt.Errorf("API_TOKEN needs at least %d characters", minAPITokenLength)
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}
	return cfg, nil
}

// DBPath reads the one setting the user command needs.
func DBPath() (string, error) { return requireEnv("SQLITE_PATH") }

func requireEnv(key string) (string, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return "", fmt.Errorf("environment variable %s is required", key)
	}
	return value, nil
}

// optionalBool falls back to def when unset or unparseable.
func optionalBool(key string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return def
	}
	return parsed
}
