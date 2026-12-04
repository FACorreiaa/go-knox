package commands

import (
	"context"
	"fmt"
	"math/rand/v2"

	"app/internal/quotes"
)

// Inspire prints an inspiring quote.
type Inspire struct{}

func (*Inspire) Name() string        { return "inspire" }
func (*Inspire) Description() string { return "Display an inspiring quote" }

func (*Inspire) Run(_ context.Context, _ []string) error {
	fmt.Println(quotes.Quote(rand.IntN(quotes.Count())))
	return nil
}
