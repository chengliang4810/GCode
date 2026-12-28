package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"gcode/internal/browser/pinchinstall"
	"gcode/internal/browser/pinchtab"
	"gcode/internal/storage"
)

func installBrowser(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("install-browser", flag.ContinueOnError)
	directory := flags.String("data-dir", "", "Configuration directory (default "+storage.DefaultDirectory+")")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("usage: gcode-server install-browser [--data-dir directory]")
	}
	root, err := storage.ConfigDirectoryFor(storage.Options{Directory: *directory})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	path, err := pinchinstall.Ensure(ctx, root)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "PinchTab %s  %s\n", pinchinstall.Version, path)
	chrome, err := pinchtab.FindChrome(os.Getenv("GCODE_CHROME"))
	if err != nil {
		return fmt.Errorf("install Chrome or Chromium on the host or set GCODE_CHROME to the browser executable, then restart gcode-server")
	}
	fmt.Fprintf(out, "Browser  %s\nStart or restart gcode-server to enable isolated browser tools.\n", chrome)
	return nil
}
