package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var migrationName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

const migrationStub = `-- +goose Up

-- +goose Down
`

// MakeMigration writes a new timestamped goose migration file.
type MakeMigration struct {
	// Dir is where the file is written; "database/migrations" when empty.
	Dir string
}

func (*MakeMigration) Name() string        { return "make:migration" }
func (*MakeMigration) Description() string { return "Create a new migration file" }

func (c *MakeMigration) Run(_ context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: make:migration <snake_case_name>")
	}
	name := args[0]
	if !migrationName.MatchString(name) {
		return fmt.Errorf("invalid migration name %q: use lowercase letters, digits and underscores, starting with a letter", name)
	}
	dir := c.Dir
	if dir == "" {
		dir = "database/migrations"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, time.Now().UTC().Format("20060102150405")+"_"+name+".sql")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(migrationStub); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Println("Created", path)
	return nil
}
