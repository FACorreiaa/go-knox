package bootstrap

import (
	"context"
	"log/slog"
	"testing"

	"app/commands"
	"app/config"
)

func TestCommandsLogAtConfiguredLevel(t *testing.T) {
	for _, lvl := range []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelError} {
		var serve *commands.Serve
		for _, c := range Commands(config.Config{LogLevel: lvl}) {
			if s, ok := c.(*commands.Serve); ok {
				serve = s
			}
		}
		if serve == nil {
			t.Fatal("no serve command")
		}
		ctx := context.Background()
		if !serve.Log.Enabled(ctx, lvl) || serve.Log.Enabled(ctx, lvl-1) {
			t.Errorf("level %v: logger enables the wrong levels", lvl)
		}
	}
}
