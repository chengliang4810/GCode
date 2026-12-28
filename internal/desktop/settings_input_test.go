package desktop

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/remote"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsGlobalInstructionsLoadBelongsToNavigation(t *testing.T) {
	app, core := settingsTestApp(t)
	if err := core.WriteGlobalInstructions(t.Context(), "", "Original"); err != nil {
		t.Fatal(err)
	}
	app.selectSettingsSection("Personalization")
	if app.agentsDraft != "Original" {
		t.Fatal("navigation did not load instructions")
	}
	if err := core.WriteGlobalInstructions(t.Context(), "Original", "Changed on disk"); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(func() { app.personalizationSettings() }, 900, 800)
	for range 4 {
		tester.Frame()
	}
	if app.agentsDraft != "Original" {
		t.Fatal("rendering restarted instruction I/O")
	}
	app.selectSettingsSection("General")
	app.selectSettingsSection("Personalization")
	if app.agentsDraft != "Changed on disk" {
		t.Fatal("returning to settings did not refresh instructions")
	}
}

func TestSettingsGlobalInstructionsRemoteHostDoesNotTouchLocalPath(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{600, 1320} {
			t.Run(fmt.Sprintf("dark=%v/width=%d", dark, width), func(t *testing.T) {
				app, core := settingsTestApp(t)
				t.Cleanup(func() { _ = core.Close() })
				// The host is a paired-device listener: pair one client in a
				// temporary configuration entrance instead of a shared token.
				devices, err := remote.OpenDevices(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				code, _, err := devices.IssueCode()
				if err != nil {
					t.Fatal(err)
				}
				_, token, err := devices.Pair(code, "instructions client")
				if err != nil {
					t.Fatal(err)
				}
				handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
				if err != nil {
					t.Fatal(err)
				}
				host := httptest.NewServer(handler)
				defer host.Close()
				client, err := remote.NewClient(host.URL, token)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				app.service = client
				local := t.TempDir()
				path := filepath.Join(local, "AGENTS.md")
				if err := os.WriteFile(path, []byte("local sentinel"), 0600); err != nil {
					t.Fatal(err)
				}
				app.state.Runtime.ConfigDirectory = local
				app.state.Runtime.Remote = true
				if err := core.WriteGlobalInstructions(t.Context(), "", "host original"); err != nil {
					t.Fatal(err)
				}
				app.selectSettingsSection("Personalization")
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(app.palette.UI())
					app.personalizationSettings()
					textButton("Other")
				}, float32(width), 800)
				if app.agentsDraft != "host original" {
					t.Fatalf("loaded local path instead of host: %q", app.agentsDraft)
				}
				if err := tt.Click("AGENTS.md"); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("remote edit")
				if err := tt.Click("Other"); err != nil {
					t.Fatal(err)
				}
				text, err := core.ReadGlobalInstructions(t.Context())
				if err != nil || text != "remote edit" {
					t.Fatalf("host edit missing: %q %v", text, err)
				}
				data, err := os.ReadFile(path)
				if err != nil || string(data) != "local sentinel" {
					t.Fatalf("client wrote host path locally: %q %v", data, err)
				}
			})
		}
	}
}

func TestSettingsGlobalInstructionsSaveOnBlurAndNavigation(t *testing.T) {
	app, _ := settingsTestApp(t)
	path := filepath.Join(app.state.Runtime.ConfigDirectory, "AGENTS.md")
	app.selectSettingsSection("Personalization")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.personalizationSettings()
		textButton("Other")
	}, 900, 800)
	if err := tt.Click("AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	tt.Type("local test instructions")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("instructions were saved before blur")
	}
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "local test instructions" {
		t.Fatalf("instructions did not save on blur: %v", err)
	}
	if err := tt.Click("AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("instructions after navigation")
	app.selectSettingsSection("General")
	data, err = os.ReadFile(path)
	if err != nil || string(data) != "instructions after navigation" {
		t.Fatalf("navigation lost the focused draft: %v", err)
	}
}

func TestSettingsGlobalInstructionsRevertDuringSave(t *testing.T) {
	app, core := settingsTestApp(t)
	if err := core.WriteGlobalInstructions(t.Context(), "", "original"); err != nil {
		t.Fatal(err)
	}
	app.selectSettingsSection("Personalization")
	app.agentsSaving = true
	app.agentsDraft = "temporary"
	if err := core.WriteGlobalInstructions(t.Context(), "original", app.agentsDraft); err != nil {
		t.Fatal(err)
	}
	app.agentsDraft = "original"
	app.selectSettingsSection("General")
	if !app.agentsSavePending {
		t.Fatal("revert was lost while the first save was pending")
	}
	app.agentsSaved = "temporary"
	app.agentsSaving = false
	app.agentsSavePending = false
	app.saveGlobalAgentsDraft()
	if text, err := core.ReadGlobalInstructions(t.Context()); err != nil || text != "original" || app.agentsSaved != text {
		t.Fatalf("reverted draft lost: host=%q saved=%q err=%v", text, app.agentsSaved, err)
	}
}

func TestSettingsGlobalInstructionsCloseFlushesDraft(t *testing.T) {
	app, _ := settingsTestApp(t)
	path := filepath.Join(app.state.Runtime.ConfigDirectory, "AGENTS.md")
	app.selectSettingsSection("Personalization")
	app.agentsDraft = "最后一次编辑"
	app.Close()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != app.agentsDraft {
		t.Fatalf("close lost instruction draft: %q %v", data, err)
	}
}

func TestSettingsInputCommitOnlyOnChangedBlur(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		t.Run(map[bool]string{false: "input", true: "textarea"}[multiline], func(t *testing.T) {
			app := &App{}
			value, saved := "initial", ""
			count := 0
			tt := ui.NewTester(func() {
				var input ui.Element
				if multiline {
					input = designsystem.TextArea(&value).Element.Key("multiline").Style(style.Height(100))
				} else {
					input = designsystem.TextInput(&value).Key("field")
				}
				app.settingsInputCommit(input.Label("Field"), func() {
					saved = value
					count++
				})
				textButton("Other")
			}, 600, 400)
			if err := tt.Click("Field"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("edited")
			tt.Advance(time.Second)
			if count != 0 {
				t.Fatal("saved while focused")
			}
			if err := tt.Click("Other"); err != nil {
				t.Fatal(err)
			}
			if saved != "edited" || count != 1 {
				t.Fatalf("blur save = %q, count = %d", saved, count)
			}
			tt.Frame()
			if err := tt.Click("Field"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Other"); err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Fatal("unchanged focus cycle saved again")
			}
		})
	}
}

func TestGlobalInstructionsUnreadableNeverOverwritten(t *testing.T) {
	for _, bad := range [][]byte{{0xff}, bytes.Repeat([]byte("a"), contracts.MaxGlobalInstructionsBytes+1)} {
		app, _ := settingsTestApp(t)
		path := filepath.Join(app.state.Runtime.ConfigDirectory, "AGENTS.md")
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		app.OpenRoute("settings/Personalization")
		if app.agentsLoaded {
			t.Fatal("accepted unreadable baseline")
		}
		app.agentsDraft = "stale"
		app.saveGlobalAgentsDraft()
		app.OpenRoute("chat")
		app.Close()
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, bad) {
			t.Fatalf("overwritten after read failure: %v", err)
		}
	}
}

func TestGlobalInstructionsReentryAndConcurrentChange(t *testing.T) {
	app, core := settingsTestApp(t)
	app.OpenRoute("settings/Personalization")
	app.OpenRoute("chat")
	if err := core.WriteGlobalInstructions(t.Context(), "", "remote"); err != nil {
		t.Fatal(err)
	}
	app.OpenRoute("settings")
	if app.agentsDraft != "remote" {
		t.Fatalf("stale draft %q", app.agentsDraft)
	}
	app.agentsDraft = "unsaved"
	if err := core.WriteGlobalInstructions(t.Context(), "remote", "newer"); err != nil {
		t.Fatal(err)
	}
	app.saveGlobalAgentsDraft()
	if app.agentsDraft != "unsaved" || app.agentsSaved != "remote" {
		t.Fatal("lost local edit or accepted stale save")
	}
	if text, err := core.ReadGlobalInstructions(t.Context()); err != nil || text != "newer" {
		t.Fatalf("overwrote newer edit: %q %v", text, err)
	}
}
