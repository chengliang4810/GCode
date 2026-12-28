//go:build e2e

package e2e

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gcode/internal/design"
)

func TestDesktopLocalSidebarEmpty(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			app := startApp(t, binary, artifacts, "empty-sidebar", filepath.Join(artifacts, "data"),
				"--local", "--language", "en", "--appearance", appearance, "--width", "900")
			app.act("back-to-conversations", "press", "")
			empty := app.waitKey("sidebar-empty:projects")
			if empty.Label != "No projects added" {
				t.Fatalf("empty projects label=%q", empty.Label)
			}
			app.waitKey("section:conversations:toggle")
			app.waitKey("sidebar-add-conversation")
			app.act("sidebar-add-conversation", "press", "")
			app.waitKey("input")

			toggle := app.waitKey("sidebar-toggle")
			back := app.waitKey("sidebar-back")
			if math.Abs(toggle.Bounds.Y+toggle.Bounds.Height/2-back.Bounds.Y-back.Bounds.Height/2) > 0.5 {
				t.Fatal("toolbar controls do not share a center line")
			}
			newChat := app.waitKey("sidebar-new-conversation")
			sidebar := design.Sidebar()
			if runtime.GOOS == "darwin" && os.Getenv("GCODE_E2E_HEADLESS") != "1" {
				// Equal traffic light insets put the close button's column at
				// the toolbar center, even when AppKit changes the button size.
				center := toggle.Bounds.Y + toggle.Bounds.Height/2
				if math.Abs(center-22) > 1 {
					t.Fatalf("toolbar center does not match traffic lights: %+v", toggle.Bounds)
				}
				iconCenter := newChat.Bounds.X + float64(sidebar.RowPaddingX+sidebar.IconSize/2)
				if math.Abs(iconCenter-center) > 0.5 {
					t.Fatalf("new conversation icon does not match close button column: %+v", newChat.Bounds)
				}
				if toggle.Bounds.X < 80 {
					t.Fatalf("sidebar toggle crowds traffic lights: %+v", toggle.Bounds)
				}
			} else if math.Abs(newChat.Bounds.X-float64(sidebar.PaddingX)) > 0.5 {
				t.Fatalf("new conversation row does not use the sidebar inset: %+v", newChat.Bounds)
			}
			app.capture("empty-sidebar")
		})
	}
}
