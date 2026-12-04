// Package config loads application configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	AppName         string        `env:"APP_NAME" envDefault:"App"`
	AppEnv          string        `env:"APP_ENV" envDefault:"local"`
	AppURL          string        `env:"APP_URL" envDefault:"http://localhost:8080"`
	Addr            string        `env:"APP_ADDR" envDefault:":8080"`
	DatabaseURL     string        `env:"DATABASE_URL" envDefault:"postgres://postgres:postgres@localhost:54329/app?sslmode=disable"`
	SessionLifetime time.Duration `env:"SESSION_LIFETIME" envDefault:"120m"`
	TrustedProxies  []string      `env:"TRUSTED_PROXIES" envSeparator:","`
	// LogLevel is debug, info, warn or error (any case). The zero value is info.
	LogLevel slog.Level `env:"LOG_LEVEL" envDefault:"info"`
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
	return c, nil
}

// IsLocal reports whether the app runs in the local environment.
func (c Config) IsLocal() bool { return c.AppEnv == "local" }
