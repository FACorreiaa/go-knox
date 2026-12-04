package commands

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/config"
	"app/database"
	"app/services"
)

// Serve runs the HTTP server until ctx is cancelled. NewServer is
// bootstrap.NewServer, injected because bootstrap imports this package.
type Serve struct {
	Config    config.Config
	Log       *slog.Logger
	NewServer func(*services.Services) *echo.Echo
}

func (*Serve) Name() string        { return "serve" }
func (*Serve) Description() string { return "Start the HTTP server" }

func (c *Serve) Run(ctx context.Context, _ []string) error {
	if c.Config.DevKey && c.Log != nil {
		c.Log.Warn("APP_KEY is empty; using an insecure local development key")
	}
	pool, err := database.Connect(ctx, c.Config.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Insert-only: no Queues and no Workers. Jobs run in queue:work.
	queue, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return fmt.Errorf("river client: %w", err)
	}

	s := services.New(c.Config, pool, queue, c.Log)
	defer s.Close()
	// ctx is the signal context: on shutdown the hub ends every open stream,
	// so Echo's graceful shutdown does not wait on them.
	if err := s.StartHub(ctx); err != nil {
		return err
	}

	e := c.NewServer(s)
	sc := echo.StartConfig{Address: c.Config.Addr, GracefulTimeout: 10 * time.Second, HideBanner: true}
	if err := sc.Start(ctx, e); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
