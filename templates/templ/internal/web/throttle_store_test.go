package web

import (
	"testing"
	"time"
)

// Keys come from requests, so a key unused for a whole window must be
// dropped, or a flood of distinct keys would grow the store without bound.
func TestThrottleStoreDropsIdleKeys(t *testing.T) {
	now := time.Unix(0, 0)
	s := newThrottleStore(func() time.Time { return now }, 5, time.Minute)
	for _, k := range []string{"a", "b", "c"} {
		if ok, _ := s.Allow(k); !ok {
			t.Fatalf("first request for %q refused", k)
		}
	}
	now = now.Add(time.Minute + time.Second)
	if ok, _ := s.Allow("d"); !ok {
		t.Fatal("first request for d refused")
	}
	if len(s.buckets) != 1 {
		t.Fatalf("buckets = %d, want 1 (only d)", len(s.buckets))
	}
}
