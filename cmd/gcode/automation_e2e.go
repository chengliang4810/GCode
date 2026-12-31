//go:build e2e

package main

import (
	"flag"
	"fmt"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"gcode/internal/assets"
	"gcode/internal/desktop"
	"gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/storage"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
	"github.com/egoist/mygo/ui"
)

func main() {
	headless := flag.Bool("headless", false, "Render a local view without a native window")
	capture := flag.String("capture", "", "Write a PNG capture")
	scale := flag.Float64("scale", 1, "Scale for headless captures")
	exit := flag.Bool("exit-after-capture", false, "Exit after native capture")
	delay := flag.Duration("capture-delay", 2*time.Second, "Wait before a native capture")
	options, err := parseDesktopLaunch()
	if err != nil {
		log.Fatal(err)
	}
	if options.stateDir == "" {
		log.Fatal("E2E requires an isolated --data-dir")
	}
	if *headless {
		if *capture == "" || *scale <= 0 || math.IsNaN(*scale) || math.IsInf(*scale, 0) || options.connect != "" || options.hostRelay.url != "" {
			log.Fatal("--headless requires a local profile, --capture and positive scale")
		}
		if err := captureLocalView(options, *capture, float32(*scale)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *capture != "" {
		mygo.App.OnWindowCreated(func(window *mygo.Window) {
			go func() {
				time.Sleep(*delay)
				data, err := window.CapturePage()
				if err == nil {
					err = os.MkdirAll(filepath.Dir(*capture), 0700)
				}
				if err == nil {
					err = os.WriteFile(*capture, data, 0600)
				}
				if err != nil {
					log.Print(err)
				}
				if *exit {
					mygo.App.Quit()
				}
			}()
		})
	}
	if err := runDesktop(options); err != nil {
		log.Fatal(err)
	}
}

func captureLocalView(options desktopLaunch, path string, scale float32) error {
	if err := assets.RegisterFonts(); err != nil {
		return err
	}
	store, err := storage.Open(storage.Options{Directory: options.stateDir})
	if err != nil {
		return err
	}
	defer store.Close()
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		return err
	}
	defer core.Close()
	if err := options.configureAppearance(core); err != nil {
		return err
	}
	app, err := desktop.New(core)
	if err != nil {
		return err
	}
	defer app.Close()
	app.OpenRoute(options.route)
	tester := ui.NewTester(app.View, float32(options.width), float32(options.height))
	tester.SetLocale(i18n.Native(app.Snapshot().Settings.General.Language))
	tester.SetScale(scale)
	tester.Advance(time.Second)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if err := png.Encode(f, tester.Image()); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
