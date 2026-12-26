package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	volume := flag.Float64("volume", 1, "playback volume from 0 to 1")
	dbPath := flag.String("db", "", "CDB library (default: the nearest *.cdb above the file)")
	paused := flag.Bool("paused", false, "start with playback paused")
	withPlayer := flag.Bool("player", false, "with open: add a player beside a library")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: wave [-volume 0.5] [-db library.cdb] [-paused] FILE\n       wave browse [FOLDER]\n       wave [-player] open FILE|LIBRARY.cdb  (open a new Rex tab)\n       wave serve  (run by the Rex block)")
		flag.PrintDefaults()
	}
	flag.Parse()
	mode := flag.Arg(0)
	if flag.NArg() < 1 || mode == "browse" && flag.NArg() > 2 || mode == "open" && flag.NArg() != 2 || mode != "browse" && mode != "open" && flag.NArg() > 1 {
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
		err = serve(context.Background(), os.Stdin, os.Stdout, *dbPath, *volume)
	default:
		err = play(ctx, mode, *dbPath, *volume, *paused)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "wave:", err)
		os.Exit(1)
	}
}
