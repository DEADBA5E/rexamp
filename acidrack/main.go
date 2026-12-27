package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"acidrack/internal/demo"
)

const usage = `usage: acidrack demo FILE.json          write a short example song
       acidrack render FILE OUT.wav     FILE is a .json song or a ReBirth .rbs song
`

func main() {
	flag.Usage = func() { fmt.Fprint(flag.CommandLine.Output(), usage) }
	flag.Parse()
	var err error
	switch args := flag.Args(); {
	case len(args) == 2 && args[0] == "demo":
		err = writeDemo(args[1])
	case len(args) == 3 && args[0] == "render":
		err = render(args[1], args[2])
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "acidrack:", err)
		os.Exit(1)
	}
}

func writeDemo(path string) error {
	data, err := demo.Song().Encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating folder: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", path)
	}
	if err != nil {
		return fmt.Errorf("writing demo: %w", err)
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}
