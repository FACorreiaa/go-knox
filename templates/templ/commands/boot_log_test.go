package commands_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"testing"

	"app/commands"
	"app/config"
	"app/services"
)

// serve and queue:work log the GOMAXPROCS the runtime took from the
// container's CPU limit before they do anything else, so a slow pod can be
// checked against its limit from the first log line.
func TestLongRunningCommandsLogGOMAXPROCSAtBoot(t *testing.T) {
	cfg := config.Config{DatabaseURL: "not a database url"}
	want := fmt.Sprintf("gomaxprocs=%d", runtime.GOMAXPROCS(0)) //nolint:forbidigo // 0 reads the value

	for _, tc := range []struct {
		name string
		cmd  func(*slog.Logger) commands.Command
	}{
		{"serve", func(log *slog.Logger) commands.Command {
			return &commands.Serve{Config: cfg, Log: log}
		}},
		{"queue:work", func(log *slog.Logger) commands.Command {
			return &commands.Work{Config: cfg, Log: log, Boot: func(*services.Services) {}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			// The database URL is invalid, so the command stops right after booting.
			if err := tc.cmd(log).Run(context.Background(), nil); err == nil {
				t.Fatal("Run with an invalid database URL returned nil")
			}
			out := buf.String()
			if !strings.Contains(out, want) || !strings.Contains(out, "command="+tc.name) {
				t.Errorf("boot log = %q, want a line with command=%s and %s", out, tc.name, want)
			}
		})
	}
}
