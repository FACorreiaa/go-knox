package commands

import (
	"log/slog"
	"runtime"
)

// logBoot records what the Go runtime took from the container's CPU limit.
// Since Go 1.25 the runtime sizes GOMAXPROCS from that limit itself and keeps
// it current, so there is nothing to set: never call runtime.GOMAXPROCS(n) or
// add automaxprocs, both of which turn those updates off. This line is how you
// check a slow pod against its limit. runtime_test.go beside main fails the
// build settings that would switch the behaviour off.
func logBoot(log *slog.Logger, command string) {
	if log == nil {
		return
	}
	log.Info("boot", "command", command,
		"gomaxprocs", runtime.GOMAXPROCS(0), //nolint:forbidigo // 0 reads the value, it sets nothing
		"cpus", runtime.NumCPU(), "go", runtime.Version())
}
