//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopLocalPerformanceDiagnostics(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			app := startAppReady(t, binary, artifacts, "performance", data, "performance-capture", "--local", "--route", "settings/about", "--appearance", appearance, "--width", "900", "--height", "700")
			app.capture("performance-ready")
			app.act("performance-capture", "press", "")
			app.await("capture is running", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("performance-capture")
				if err != nil {
					return err
				}
				if node.Label != "Capturing performance…" {
					return fmt.Errorf("capture label: %q", node.Label)
				}
				return nil
			})
			app.capture("performance-recording")
			app.await("diagnostic saved", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("performance-result")
				if err != nil {
					return err
				}
				if !strings.Contains(node.Label, "Performance capture saved") {
					return fmt.Errorf("capture status: %s", node.Label)
				}
				return nil
			})
			app.capture("performance-saved")
			matches, err := filepath.Glob(filepath.Join(data, "logs", "performance", "capture-*", "summary.json"))
			if err != nil || len(matches) != 1 {
				t.Fatalf("capture files: %v %v", matches, err)
			}
			bytes, err := os.ReadFile(matches[0])
			if err != nil {
				t.Fatal(err)
			}
			var summary struct {
				CPUDuration float64 `json:"cpu_duration_seconds"`
			}
			if err := json.Unmarshal(bytes, &summary); err != nil {
				t.Fatal(err)
			}
			if summary.CPUDuration < 15 {
				t.Fatalf("CPU profile stopped too early: %g", summary.CPUDuration)
			}
			app.stop()
			log, err := os.ReadFile(filepath.Join(data, "logs", "performance", "gcode.log"))
			if err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{`"event":"startup"`, `"event":"sample"`, `"event":"capture_saved"`, `"/gc/heap/live:bytes"`} {
				if !strings.Contains(string(log), marker) {
					t.Fatalf("missing performance log %s", marker)
				}
			}
		})
	}
	t.Run("close-during-capture", func(t *testing.T) {
		binary, artifacts := testPaths(t)
		data := filepath.Join(artifacts, "data")
		app := startAppReady(t, binary, artifacts, "close", data, "performance-capture", "--local", "--route", "settings/about", "--capture", filepath.Join(artifacts, "closing.png"), "--capture-delay", "2s", "--exit-after-capture")
		app.act("performance-capture", "press", "")
		select {
		case <-app.done:
		case <-time.After(stateTimeout):
			t.Fatal("closing did not cancel performance capture")
		}
		app.stop()
		log, err := os.ReadFile(filepath.Join(data, "logs", "performance", "gcode.log"))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{`"event":"shutdown"`, `"event":"capture_failed"`} {
			if !strings.Contains(string(log), marker) {
				t.Fatalf("missing close diagnostic %s", marker)
			}
		}
		if strings.Contains(string(log), "runtime log write failed") {
			t.Fatal("capture wrote after core storage closed")
		}
		matches, _ := filepath.Glob(filepath.Join(data, "logs", "performance", "capture-*"))
		if len(matches) != 0 {
			t.Fatalf("canceled profile left files: %v", matches)
		}
	})
}
