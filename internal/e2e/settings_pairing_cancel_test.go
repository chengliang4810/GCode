//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestDesktopPairingCancelDiscardsDeviceNameDraft(t *testing.T) {
	binary, artifacts := testPaths(t)
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			data := filepath.Join(artifacts, "data-"+appearance)
			app := startAppReady(t, binary, artifacts, "pairing-cancel-"+appearance, data, "connection-pair",
				"--route", "settings/Devices", "--language", "en", "--appearance", appearance,
				"--width", "1180", "--height", "860")

			app.capture("devices")
			app.act("connection-pair", "press", "")
			initial := app.waitKey("pair-device-name").Value
			app.capture("pairing-open")
			app.act("pair-device-name", "setValue", "Temporary device")
			app.await("typed device name is visible", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("pair-device-name")
				if err != nil {
					return err
				}
				if node.Value != "Temporary device" {
					return fmt.Errorf("device name=%q, want typed value", node.Value)
				}
				return nil
			})
			app.capture("typed")

			app.act("connection-pair-cancel", "press", "")
			app.await("cancel closes the pairing dialog", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("pair-device-name"); err == nil {
					return fmt.Errorf("pairing dialog is still open")
				}
				return nil
			})
			app.act("connection-pair", "press", "")
			reopened := app.waitKey("pair-device-name")
			app.capture("reopened")
			if reopened.Value != initial {
				t.Fatalf("reopened device name=%q, want initial value %q", reopened.Value, initial)
			}
		})
	}
}
