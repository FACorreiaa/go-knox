package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"app/config"
	"app/services"
)

// NewWorker builds a DBOS context that runs the registered workflows. It is
// not launched: call dbos.Launch, and dbos.Shutdown when done. Migrations are
// skipped because migrate creates the schema.
func NewWorker(ctx context.Context, s *services.Services) (dbos.Context, error) {
	w, err := dbos.NewContext(ctx, dbos.Config{
		DatabaseURL:        s.Config.DatabaseURL,
		AppName:            AppName,
		DatabaseSchema:     Schema,
		ExecutorID:         ExecutorID,
		ApplicationVersion: s.Config.WorkflowVersion,
		SkipMigrations:     true,
		Logger:             s.Log,
	})
	if err != nil {
		return nil, fmt.Errorf("workflows worker: %w", err)
	}
	if err := Register(w, s); err != nil {
		_ = dbos.Shutdown(w, 5*time.Second)
		return nil, fmt.Errorf("workflows register: %w", err)
	}
	return w, nil
}

// NewClient connects a client that enqueues and inspects workflows but runs
// none. It needs the schema migrate creates.
func NewClient(ctx context.Context, cfg config.Config, log *slog.Logger) (dbos.Client, error) {
	c, err := dbos.NewClient(ctx, dbos.ClientConfig{
		DatabaseURL:    cfg.DatabaseURL,
		AppName:        AppName,
		DatabaseSchema: Schema,
		Logger:         log,
	})
	if err != nil {
		return nil, fmt.Errorf("workflows client: %w (has migrate run?)", err)
	}
	return c, nil
}
