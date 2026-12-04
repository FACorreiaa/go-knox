package commands_test

import (
	"context"
	"os"
	"regexp"
	"testing"

	"app/commands"
)

func TestMakeMigrationName(t *testing.T) {
	dir := t.TempDir()
	cmd := &commands.MakeMigration{Dir: dir}

	if err := cmd.Run(context.Background(), []string{"Bad Name"}); err == nil {
		t.Fatal("expected error for invalid name")
	}
	if err := cmd.Run(context.Background(), nil); err == nil {
		t.Fatal("expected error for missing name")
	}

	if err := cmd.Run(context.Background(), []string{"add_posts"}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d files, want 1", len(entries))
	}
	if !regexp.MustCompile(`^\d{14}_add_posts\.sql$`).MatchString(entries[0].Name()) {
		t.Fatalf("unexpected file name %q", entries[0].Name())
	}
}
