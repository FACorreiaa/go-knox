package commands

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
)

// KeyGenerate prints a new APP_KEY line.
type KeyGenerate struct{ Out io.Writer }

func (*KeyGenerate) Name() string        { return "key:generate" }
func (*KeyGenerate) Description() string { return "Print a new APP_KEY" }

func (c *KeyGenerate) Run(_ context.Context, _ []string) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	_, err := fmt.Fprintf(c.Out, "APP_KEY=base64:%s\n", base64.StdEncoding.EncodeToString(b))
	return err
}
