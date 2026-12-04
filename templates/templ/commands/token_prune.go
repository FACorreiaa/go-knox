package commands

import (
	"context"
	"fmt"

	"app/database"
	"app/models"
)

// TokenPrune deletes expired API tokens.
type TokenPrune struct{ DatabaseURL string }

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
	fmt.Println("Pruned tokens:", n)
	return nil
}
