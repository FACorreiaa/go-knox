package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"app/bootstrap"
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

	all := bootstrap.Commands(cfg)

	if err := commands.Dispatch(ctx, all, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		stop()
		os.Exit(1)
	}
}
