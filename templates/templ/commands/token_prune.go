package commands

import (
	"context"
	"fmt"
	"io"
	"os"

	"app/database"
	"app/models"
)

// TokenPrune deletes expired API tokens.
type TokenPrune struct {
	DatabaseURL string
	Out         io.Writer // defaults to os.Stdout
}

func (*TokenPrune) Name() string        { return "token:prune" }
func (*TokenPrune) Description() string { return "Delete expired API tokens" }

func (c *TokenPrune) Run(ctx context.Context, _ []string) error {
	pool, err := database.Connect(ctx, c.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	n, err := models.DeleteExpiredTokens(ctx, pool)
	if err != nil {
		return err
	}
	out := c.Out
	if out == nil {
		out = os.Stdout
	}
	_, err = fmt.Fprintln(out, "Pruned tokens:", n)
	return err
}
