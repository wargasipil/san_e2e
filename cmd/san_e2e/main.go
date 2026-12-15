// Command san_e2e installs and finds the browser that san_e2e tests use.
//
//	go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest install
//	go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest which
//
// install downloads the Stable chrome-headless-shell of Chrome for Testing
// into the user cache (about 100 MB unpacked). which prints the browser a
// test would use, where it came from, and its version.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/wargasipil/san_e2e"
)

const usage = `usage: san_e2e <command>

commands:
  install   download chrome-headless-shell (Chrome for Testing, Stable) into the user cache
  which     print the browser that san_e2e uses, where it came from, and its version
`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch os.Args[1] {
	case "install":
		if _, err := san_e2e.InstallChrome(ctx, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "which":
		if err := which(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "-h", "-help", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func which() error {
	b, err := san_e2e.NewBrowser(san_e2e.Options{})
	if err != nil {
		return err
	}
	defer b.Close()
	path, source := b.ExecPath()
	if path == "" {
		path = "(an installed Chrome, Chromium or Edge found by chromedp)"
	}
	version, err := b.Version()
	if err != nil {
		return err
	}
	fmt.Printf("browser: %s\nsource:  %s\nversion: %s\n", path, source, version)
	return nil
}
