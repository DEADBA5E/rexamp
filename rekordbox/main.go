package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"rexrekordbox/internal/audiod"
	"rexrekordbox/internal/media"
)

func main() {
	volume := flag.Float64("volume", 1, "playback volume from 0 to 1")
	dbPath := flag.String("db", "", "CDB library (default: the nearest *.cdb above the file)")
	paused := flag.Bool("paused", false, "start with playback paused")
	withPlayer := flag.Bool("player", false, "with open: add a player beside a library")
	inprocess := flag.Bool("inprocess", false, "with serve, play in this process instead of the shared audio process")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: rekordbox [-volume 0.5] [-db library.cdb] [-paused] FILE\n       rekordbox browse [FOLDER]\n       rekordbox [-player] open FILE|LIBRARY.cdb  (open a new Rex tab)\n       rekordbox serve  (run by the Rex block)\n       rekordbox audio  (plays for rekordbox serve, which starts it)\n       rekordbox cover [BLOCK]  (shows the playing track's cover art; c in the player opens it)")
		flag.PrintDefaults()
	}
	flag.Parse()
	mode := flag.Arg(0)
	if flag.NArg() < 1 || mode == "browse" && flag.NArg() > 2 || mode == "open" && flag.NArg() != 2 || mode == "cover" && flag.NArg() > 2 || mode != "browse" && mode != "open" && mode != "cover" && flag.NArg() > 1 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	var err error
	switch mode {
	case "browse":
		err = browse(ctx, flag.Arg(1))
	case "open":
		err = openTab(ctx, flag.Arg(1), *withPlayer)
	case "serve":
		stop()
		watchLatency(context.Background())
		var audio backend = newInProcess(*volume)
		if !*inprocess {
			audio, err = newShared(*volume)
		}
		if err == nil {
			err = serve(context.Background(), os.Stdin, os.Stdout, *dbPath, audio)
		}
	case "cover":
		err = cover(ctx, flag.Arg(1))
	case "audio":
		// ! The media keys reach the audio process through the main thread's run loop.
		err = media.Main(func() error { return audiod.Run(ctx) })
	default:
		watchLatency(ctx)
		err = play(ctx, mode, *dbPath, *volume, *paused)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rekordbox:", err)
		os.Exit(1)
	}
}
