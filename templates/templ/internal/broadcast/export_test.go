package broadcast

import "time"

// SetPollInterval sets how long h waits for a notification before it polls
// anyway. Call it before Run.
func SetPollInterval(h *Hub, d time.Duration) { h.pollInterval = d }

// SetBeforeReplay runs fn inside ReplayAfter, between the cursor check and
// the replay, until the test ends.
func SetBeforeReplay(t interface{ Cleanup(func()) }, fn func()) {
	beforeReplay = fn
	t.Cleanup(func() { beforeReplay = nil })
}
