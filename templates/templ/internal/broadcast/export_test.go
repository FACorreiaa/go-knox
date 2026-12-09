package broadcast

import "time"

// SetPollInterval sets how long h waits for a notification before it polls
// anyway. Call it before Run.
func SetPollInterval(h *Hub, d time.Duration) { h.pollInterval = d }
