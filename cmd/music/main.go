package main

import (
	"context"
	"os"
	"os/signal"

	"musiccli/internal/cli"
	"musiccli/internal/provider/netease"
	"musiccli/provider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	reg, _ := provider.NewRegistry(
		netease.NewFromEnv(),
	)
	app := &cli.App{
		Registry: reg,
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	}
	os.Exit(app.Run(ctx, os.Args[1:]))
}
