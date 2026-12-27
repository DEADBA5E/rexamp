package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

const usage = `usage: winamp open [PATH]    open the player in a new Rex tab, with a file, folder or .m3u playlist
       winamp skin FILE.wsz [-pixel] [-cols N]
                             print the player in a skin, and exit
       winamp serve          (run by the Rex blocks)
       winamp ask skins|skin|theme [JSON]
                             (run by the Rex blocks, to answer their methods)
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
	case len(args) >= 1 && args[0] == "skin":
		err = previewSkin(ctx, args[1:], os.Stdout)
	case (len(args) == 2 || len(args) == 3) && args[0] == "ask":
		err = askSaved(args[1], append(args[2:], "")[0], os.Stdout)
	case len(args) == 1 && args[0] == "serve":
		err = serve(ctx, os.Stdin, os.Stdout)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "winamp:", err)
		os.Exit(1)
	}
}
