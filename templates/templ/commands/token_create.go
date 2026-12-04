package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"app/database"
	"app/internal/auth"
	"app/models"
)

// TokenCreate issues an API token for a user and prints it on one line.
type TokenCreate struct {
	DatabaseURL string
	Out         io.Writer // defaults to os.Stdout
}

func (*TokenCreate) Name() string { return "token:create" }
func (*TokenCreate) Description() string {
	return "Create an API token (token:create <email> <name> [--expires 720h])"
}

func (c *TokenCreate) Run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("token:create", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	expires := fs.Duration("expires", 0, "token lifetime, e.g. 720h")
	// The standard flag package stops at the first positional argument, so
	// pull the positionals out first and let flags appear anywhere.
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return fmt.Errorf("token:create: %w", err)
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(pos) != 2 {
		return errors.New("usage: token:create <email> <name> [--expires 720h]")
	}
	if *expires < 0 {
		return errors.New("--expires must be positive")
	}
	var expiresAt *time.Time
	if *expires > 0 {
		t := time.Now().Add(*expires)
		expiresAt = &t
	}

	pool, err := database.Connect(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	u, err := models.FindUserByEmail(ctx, pool, pos[0])
	if errors.Is(err, models.ErrNotFound) {
		return fmt.Errorf("no user with email %q", pos[0])
	}
	if err != nil {
		return err
	}
	plain, err := auth.IssueToken(ctx, pool, u.ID, pos[1], expiresAt)
	if err != nil {
		return err
	}
	out := c.Out
	if out == nil {
		out = os.Stdout
	}
	_, err = fmt.Fprintln(out, plain)
	return err
}
