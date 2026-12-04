package commands_test

import (
	"testing"

	"app/commands"
)

func TestScheduleHasInspireAndPrune(t *testing.T) {
	if n := len(commands.Schedule()); n != 3 {
		t.Fatalf("len(Schedule()) = %d, want 3 (inspire, prune_reset_tokens, prune_tokens)", n)
	}
}
