//go:build e2e && gcode_headless_e2e

package mygo

import (
	"time"

	"github.com/egoist/mygo/internal/fake"
)

func init() {
	driver := fake.New()
	backendOnce.Do(func() { theBackend = driver })

	done := make(chan struct{})
	App.OnQuit(func() { close(done) })
	App.WhenReady(func() {
		go func() {
			ticker := time.NewTicker(time.Second / 60)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					RunOnMain(func() {
						for _, window := range driver.Windows() {
							if surface := window.FakeSurface(); surface != nil && window.IsVisible() {
								surface.Frame()
							}
						}
					})
				}
			}
		}()
	})
}
