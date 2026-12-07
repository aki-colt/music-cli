package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/aki-colt/music-cli/internal/cli"
	"github.com/aki-colt/music-cli/internal/memory"
	"github.com/aki-colt/music-cli/internal/provider/bilibili"
	"github.com/aki-colt/music-cli/internal/provider/netease"
	"github.com/aki-colt/music-cli/internal/provider/qq"
	"github.com/aki-colt/music-cli/internal/provider/spotify"
	"github.com/aki-colt/music-cli/internal/provider/subsonic"
	"github.com/aki-colt/music-cli/internal/provider/ytmusic"
	"github.com/aki-colt/music-cli/provider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	reg, _ := provider.NewRegistry(
		bilibili.NewFromEnv(),
		netease.NewFromEnv(),
		qq.NewFromEnv(),
		spotify.NewFromEnv(),
		subsonic.NewFromEnv(),
		ytmusic.NewFromEnv(),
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
