package commands_test

import (
	"testing"

	"app/commands"
)

func TestScheduleHasInspireAndPrune(t *testing.T) {
	if n := len(commands.Schedule()); n != 4 {
		t.Fatalf("len(Schedule()) = %d, want 4 (inspire, prune_reset_tokens, prune_tokens, broadcasts:prune)", n)
	}
}
