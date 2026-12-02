//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/privacy"
)

// A settings text draft must be committed when the user navigates away while
// the field still owns focus. This is a real local-core/native-window check:
// the engine.json value is the durable result, not just the accessibility tree.
func TestDesktopLocalPrivacyDraftCommitsWhenNavigatingAway(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "profile")
			args := []string{"--local", "--appearance", appearance, "--route", "settings/Privacy", "--width", "900", "--height", "760"}
			app := startAppReady(t, binary, artifacts, "privacy-draft", data, "Mask sensitive information", args...)
			app.waitChecked("Mask sensitive information", false)
			app.act("Mask sensitive information", "press", "")
			app.waitChecked("Mask sensitive information", true)
			app.waitChecked("Mask secrets", true)
			app.act("privacy-words-input", "focus", "")
			app.act("privacy-words-input", "setValue", "NAVIGATION_SECRET")
			app.capture("draft-before-navigation")

			// The field remains focused. Navigating through the settings rail is
			// the user action that currently bypasses the blur-based commit.
			app.act("settings-nav-General", "press", "")
			app.waitKey("data-directory")
			app.await("privacy draft persistence after navigation", func() error {
				got, err := persistedPrivacyWords(filepath.Join(data, "engine.json"))
				if err != nil {
					return err
				}
				if len(got) != 1 || got[0] != "NAVIGATION_SECRET" {
					return fmt.Errorf("saved privacy word = %v", got)
				}
				return nil
			})
			app.capture("after-navigation")

			app.act("settings-nav-Privacy", "press", "")
			input := app.waitKey("privacy-words-input")
			if input.Value != "NAVIGATION_SECRET" {
				t.Fatalf("reopened privacy draft value = %q", input.Value)
			}
			app.capture("reopened")
			app.act("privacy-words-input", "focus", "")
			app.act("privacy-words-input", "setValue", "ROUTE_SECRET")
			app.act("back-to-conversations", "press", "")
			app.await("privacy draft also saves when leaving Settings", func() error {
				got, err := persistedPrivacyWords(filepath.Join(data, "engine.json"))
				if err != nil {
					return err
				}
				if len(got) != 1 || got[0] != "ROUTE_SECRET" {
					return fmt.Errorf("saved privacy word after leaving Settings = %v", got)
				}
				return nil
			})
		})
	}
}

func persistedPrivacyWords(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var disk struct {
		Snapshot struct {
			Settings struct {
				Privacy privacy.Settings `json:"privacy"`
			} `json:"settings"`
		} `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &disk); err != nil {
		return nil, err
	}
	return disk.Snapshot.Settings.Privacy.Words, nil
}
