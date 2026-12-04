package commands_test

import (
	"testing"

	"app/commands"
)

func TestScheduleHasInspireAndPrune(t *testing.T) {
	if n := len(commands.Schedule()); n != 2 {
		t.Fatalf("len(Schedule()) = %d, want 2 (inspire, prune_reset_tokens)", n)
	}
}
