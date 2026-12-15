// Package config loads application configuration from the environment.
package config

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	AppName     string `env:"APP_NAME" envDefault:"App"`
	AppEnv      string `env:"APP_ENV" envDefault:"local"`
	AppURL      string `env:"APP_URL" envDefault:"http://localhost:8080"`
	Addr        string `env:"APP_ADDR" envDefault:":8080"`
	DatabaseURL string `env:"DATABASE_URL" envDefault:"postgres://postgres:postgres@localhost:54329/app?sslmode=disable"`
	// SessionLifetime is a login's idle timeout: requests slide it (auth.LoadUser).
	SessionLifetime time.Duration `env:"SESSION_LIFETIME" envDefault:"120m"`
	// SessionRememberLifetime is how long a "remember me" login lasts, absolute.
	SessionRememberLifetime time.Duration `env:"SESSION_REMEMBER_LIFETIME" envDefault:"720h"`
	TrustedProxies          []string      `env:"TRUSTED_PROXIES" envSeparator:","`
	// LogLevel is debug, info, warn or error (any case). The zero value is info.
	LogLevel slog.Level `env:"LOG_LEVEL" envDefault:"info"`

	// AppKey is APP_KEY as written: "base64:" plus 32 random bytes. Generate
	// one with `go run . key:generate`.
	AppKey string `env:"APP_KEY"`
	// Key is the decoded AppKey, used to sign URLs. Filled by Load.
	Key []byte `env:"-"`
	// DevKey is true when Key is the deterministic local fallback because
	// APP_KEY was empty.
	DevKey bool `env:"-"`

	// MailMailer picks the driver: smtp or log (writes mail to the log).
	MailMailer string `env:"MAIL_MAILER" envDefault:"smtp"`
	MailHost   string `env:"MAIL_HOST" envDefault:"localhost"`
	MailPort   int    `env:"MAIL_PORT" envDefault:"1025"`
	// MailUsername and MailPassword enable SMTP auth when MailUsername is set.
	MailUsername string `env:"MAIL_USERNAME"`
	MailPassword string `env:"MAIL_PASSWORD"`
	// MailEncryption is none, starttls or tls.
	MailEncryption  string `env:"MAIL_ENCRYPTION" envDefault:"none"`
	MailFromAddress string `env:"MAIL_FROM_ADDRESS" envDefault:"hello@example.com"`
	// MailFromName defaults to AppName when empty.
	MailFromName string `env:"MAIL_FROM_NAME"`

	// BroadcastRetention is how long broadcast rows are kept before
	// broadcasts:prune deletes them. Load rejects a non-positive value.
	BroadcastRetention time.Duration `env:"BROADCAST_RETENTION" envDefault:"1h"`
	// BroadcastHeartbeat is how often an idle event stream sends a comment.
	// Load rejects a non-positive value.
	BroadcastHeartbeat time.Duration `env:"BROADCAST_HEARTBEAT" envDefault:"20s"`

	// WorkflowVersion is the DBOS application version. Bump it when you change
	// the steps of a workflow that has runs in flight. Load rejects an empty value.
	WorkflowVersion string `env:"WORKFLOW_VERSION" envDefault:"1"`
	// OnboardingReminderAfter is how long onboarding waits before the
	// verification reminder. Load rejects a non-positive value.
	OnboardingReminderAfter time.Duration `env:"ONBOARDING_REMINDER_AFTER" envDefault:"72h"`

	// UI holds the settings a UI overlay adds (config/ui.go).
	UI UI
}

const keyPrefix = "base64:"

// ParseKey decodes an APP_KEY: "base64:" followed by standard base64 of
// exactly 32 bytes.
func ParseKey(s string) ([]byte, error) {
	enc, ok := strings.CutPrefix(s, keyPrefix)
	if !ok {
		return nil, errors.New(`APP_KEY must start with "base64:"; run "go run . key:generate"`)
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, fmt.Errorf("APP_KEY is not valid base64: %w", err)
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("APP_KEY must decode to 32 bytes, got %d", len(b))
	}
	return b, nil
}

// Load reads .env (if present) and then parses the environment.
// Variables already set in the environment win over .env.
func Load() (Config, error) {
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if c.BroadcastRetention <= 0 {
		return Config{}, fmt.Errorf("BROADCAST_RETENTION must be positive, got %s", c.BroadcastRetention)
	}
	if c.BroadcastHeartbeat <= 0 {
		return Config{}, fmt.Errorf("BROADCAST_HEARTBEAT must be positive, got %s", c.BroadcastHeartbeat)
	}
	// env substitutes the default for an empty value, so look at the raw variable.
	if v, ok := os.LookupEnv("WORKFLOW_VERSION"); ok && strings.TrimSpace(v) == "" {
		return Config{}, errors.New("WORKFLOW_VERSION must not be empty; unset it for the default")
	}
	// "1 " and "1" are different DBOS versions: runs started under one are
	// not resumed under the other.
	if c.WorkflowVersion != strings.TrimSpace(c.WorkflowVersion) {
		return Config{}, fmt.Errorf("WORKFLOW_VERSION %q has leading or trailing spaces", c.WorkflowVersion)
	}
	if c.OnboardingReminderAfter <= 0 {
		return Config{}, fmt.Errorf("ONBOARDING_REMINDER_AFTER must be positive, got %s", c.OnboardingReminderAfter)
	}
	switch {
	case c.AppKey != "":
		key, err := ParseKey(c.AppKey)
		if err != nil {
			return Config{}, err
		}
		c.Key = key
	case c.IsLocal():
		// Deterministic, so serve and queue:work agree without setup.
		sum := sha256.Sum256([]byte("goknox-local-dev:" + c.AppName))
		c.Key, c.DevKey = sum[:], true
	default:
		return Config{}, errors.New(`APP_KEY is required when APP_ENV is not local; run "go run . key:generate"`)
	}
	if err := c.UI.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// IsLocal reports whether the app runs in the local environment.
func (c Config) IsLocal() bool { return c.AppEnv == "local" }
