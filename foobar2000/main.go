package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

const usage = `usage: foobar2000 open [PATH]    open the player in a new Rex tab, with a file, folder or .m3u playlist
       foobar2000 serve          (run by the Rex blocks)
`

func main() {
	flag.Usage = func() { fmt.Fprint(flag.CommandLine.Output(), usage) }
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	var err error
	switch args := flag.Args(); {
	case len(args) == 1 && args[0] == "open":
		err = openTab(ctx, "")
	case len(args) == 2 && args[0] == "open":
		err = openTab(ctx, args[1])
	case len(args) == 1 && args[0] == "serve":
		err = serve(ctx, os.Stdin, os.Stdout)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "foobar2000:", err)
		os.Exit(1)
	}
}
