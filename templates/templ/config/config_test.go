package config

import (
	"log/slog"
	"testing"
)

func TestLogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{
		"":      slog.LevelInfo,
		"debug": slog.LevelDebug,
		"INFO":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	} {
		t.Run(in, func(t *testing.T) {
			t.Setenv("LOG_LEVEL", in)
			c, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if c.LogLevel != want {
				t.Fatalf("LOG_LEVEL=%q: got %v, want %v", in, c.LogLevel, want)
			}
		})
	}
}

func TestLogLevelInvalid(t *testing.T) {
	t.Setenv("LOG_LEVEL", "loud")
	if _, err := Load(); err == nil {
		t.Fatal("want an error for LOG_LEVEL=loud")
	}
}

// The zero Config (as tests build it) logs at info.
func TestLogLevelZeroIsInfo(t *testing.T) {
	if (Config{}).LogLevel != slog.LevelInfo {
		t.Fatal("zero LogLevel is not info")
	}
}
