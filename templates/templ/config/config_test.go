package config

import (
	"bytes"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
	"time"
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

func TestLoadRequiresAppKeyOutsideLocal(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_KEY", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "APP_KEY") {
		t.Fatalf("want an APP_KEY error, got %v", err)
	}
}

func TestLoadRejectsMalformedAppKey(t *testing.T) {
	for _, env := range []string{"local", "production"} {
		for _, key := range []string{"base64:AAAA", "plain", "base64:!!!"} {
			t.Setenv("APP_ENV", env)
			t.Setenv("APP_KEY", key)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "APP_KEY") {
				t.Fatalf("APP_ENV=%s APP_KEY=%q: want an APP_KEY error, got %v", env, key, err)
			}
		}
	}
}

func TestLoadAcceptsValidAppKey(t *testing.T) {
	raw := bytes.Repeat([]byte{7}, 32)
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_KEY", "base64:"+base64.StdEncoding.EncodeToString(raw))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.Key, raw) || c.DevKey {
		t.Fatalf("Key=%x DevKey=%v", c.Key, c.DevKey)
	}
}

func TestLoadLocalFallsBackToDevKey(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_KEY", "")
	t.Setenv("APP_NAME", "Same")
	a, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Load()
	if len(a.Key) != 32 || !a.DevKey || !bytes.Equal(a.Key, b.Key) {
		t.Fatalf("len=%d dev=%v equal=%v", len(a.Key), a.DevKey, bytes.Equal(a.Key, b.Key))
	}
	t.Setenv("APP_NAME", "Other")
	c, _ := Load()
	if bytes.Equal(a.Key, c.Key) {
		t.Fatal("dev key should depend on APP_NAME")
	}
}

func TestLoadRejectsNonPositiveBroadcastDurations(t *testing.T) {
	for _, name := range []string{"BROADCAST_RETENTION", "BROADCAST_HEARTBEAT"} {
		for _, v := range []string{"0s", "-1m"} {
			t.Run(name+"="+v, func(t *testing.T) {
				t.Setenv("APP_ENV", "local")
				t.Setenv(name, v)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), name) {
					t.Fatalf("%s=%s: want an error naming %s, got %v", name, v, name, err)
				}
			})
		}
	}
}

func TestLoadBroadcastDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BroadcastRetention != time.Hour || c.BroadcastHeartbeat != 20*time.Second {
		t.Fatalf("retention %v, heartbeat %v; want 1h, 20s", c.BroadcastRetention, c.BroadcastHeartbeat)
	}
}

func TestLoadRejectsEmptyWorkflowVersion(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("WORKFLOW_VERSION", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WORKFLOW_VERSION") {
		t.Fatalf("want an error naming WORKFLOW_VERSION, got %v", err)
	}
}

// "1 " and "1" are different DBOS versions, so a stray space would strand
// in-flight workflows once someone tidies the .env.
func TestLoadRejectsPaddedWorkflowVersion(t *testing.T) {
	for _, v := range []string{"1 ", " 1", "\t2"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("APP_ENV", "local")
			t.Setenv("WORKFLOW_VERSION", v)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "WORKFLOW_VERSION") {
				t.Fatalf("WORKFLOW_VERSION=%q: want an error naming it, got %v", v, err)
			}
		})
	}
}

func TestLoadRejectsNonPositiveOnboardingReminderAfter(t *testing.T) {
	for _, v := range []string{"0s", "-1m"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("APP_ENV", "local")
			t.Setenv("ONBOARDING_REMINDER_AFTER", v)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "ONBOARDING_REMINDER_AFTER") {
				t.Fatalf("ONBOARDING_REMINDER_AFTER=%s: want an error naming it, got %v", v, err)
			}
		})
	}
}

func TestLoadWorkflowDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.WorkflowVersion != "1" || c.OnboardingReminderAfter != 72*time.Hour {
		t.Fatalf("version %q, reminder %v; want \"1\", 72h", c.WorkflowVersion, c.OnboardingReminderAfter)
	}
}

// Load runs the UI's validation. The base UI has nothing to check, so a
// normal Load still succeeds; an overlay that replaces config/ui.go adds
// its own checks. This must not assert the UI field's value: overlays
// give it defaults.
func TestLoadCallsUIValidate(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_KEY", "")
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
