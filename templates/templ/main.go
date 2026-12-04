package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"app/commands"
	"app/config"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// TODO(task 7): replace with bootstrap.Commands(cfg).
	all := []commands.Command{
		&commands.Inspire{},
		&commands.Migrate{DatabaseURL: cfg.DatabaseURL},
		&commands.MigrateFresh{DatabaseURL: cfg.DatabaseURL},
		&commands.MakeMigration{},
		&commands.Seed{DatabaseURL: cfg.DatabaseURL},
	}

	if err := commands.Dispatch(ctx, all, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		stop()
		os.Exit(1)
	}
}
