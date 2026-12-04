package commands_test

import (
	"testing"

	"app/commands"
)

func TestScheduleHasInspire(t *testing.T) {
	if n := len(commands.Schedule()); n != 1 {
		t.Fatalf("len(Schedule()) = %d, want 1", n)
	}
}
