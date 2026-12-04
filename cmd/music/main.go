package main

import (
	"context"
	"os"
	"os/signal"

	"musiccli/internal/cli"
	"musiccli/internal/memory"
	"musiccli/internal/provider/netease"
	"musiccli/provider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	reg, _ := provider.NewRegistry(
		netease.NewFromEnv(),
	)
	mem := memory.NewLazyFromEnv()
	defer func() { _ = mem.Close() }()

	app := &cli.App{
		Registry: reg,
		Memory:   mem,
		Stdin:    os.Stdin,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
	}
	os.Exit(app.Run(ctx, os.Args[1:]))
}
