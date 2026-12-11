package desktop

import (
	"context"
	"fmt"
	"testing"

	"gcode/internal/design"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPerformanceSettingsUsesSharedControlsAcrossThemesAndSizes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{900, 1320} {
			for _, size := range []float32{13, 26} {
				t.Run(fmt.Sprintf("dark=%t/width=%d/font=%g", dark, width, size), func(t *testing.T) {
					a := testApp(t, "default")
					a.palette = design.Palette("gcode", dark)
					a.state.Settings.General.Language = i18n.Chinese
					calls := 0
					a.capturePerformance = func(context.Context) (string, error) { calls++; return "", nil }
					a.performanceLogDirectory = "C:/test/logs"
					tt := ui.NewTester(func() {
						c := ui.Current()
						theme := a.palette.UI()
						theme.FontSize = size
						c.SetTheme(theme)
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.performanceSettings() })
					}, float32(width), 600)
					tt.SetLocale(i18n.Chinese)
					for _, label := range []string{"Open logs folder", "Capture performance (15s)"} {
						info, ok := tt.AccessByRole(ui.RoleButton, a.t(label))
						if !ok || info.Bounds.X < 0 || info.Bounds.X+info.Bounds.W > float32(width) || info.Bounds.Y+info.Bounds.H > 600 {
							t.Fatalf("action outside viewport: %+v", info)
						}
					}
					if calls != 0 {
						t.Fatal("rendering started a capture")
					}
					a.performanceCaptureStatus().Set(performanceCaptureState{running: true})
					tt.Frame()
					info, ok := tt.AccessByRole(ui.RoleButton, a.t("Capturing performance…"))
					if !ok || !info.Disabled {
						t.Fatalf("capture action still enabled: %+v", info)
					}
					const result = "capture-result"
					a.performanceCaptureStatus().Set(performanceCaptureState{result: result})
					tt.Frame()
					info, ok = tt.AccessByRole(ui.RoleButton, a.t("Capture performance (15s)"))
					if !ok || info.Disabled || !tt.HasText(result) {
						t.Fatal("completed capture did not restore the action and show its result")
					}
				})
			}
		}
	}
}

func TestPerformanceCaptureFinishesBeforeBackendShutdown(t *testing.T) {
	a := testApp(t, "default")
	done := make(chan struct{})
	a.performanceDone = done
	a.startClose()
	select {
	case <-a.ctx.Done():
	default:
		close(done)
		t.Fatal("capture context not canceled")
	}
	select {
	case <-a.closeDone:
		close(done)
		t.Fatal("backend shutdown did not wait for profiler")
	default:
	}
	close(done)
	a.Close()
}
