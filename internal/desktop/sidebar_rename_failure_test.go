package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type failingSidebarRenameService struct {
	contracts.Service
}

func (s failingSidebarRenameService) Execute(ctx context.Context, command contracts.Command) error {
	if command.Kind == "session.update" && command.Session != nil && command.Session.Title != nil {
		return errors.New("fixture rename failed")
	}
	return s.Service.Execute(ctx, command)
}

func TestSidebarRenameFailureRetainsDraftAndRetries(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
	}{
		{name: "light", mode: "light"},
		{name: "dark", mode: "dark"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			firstID := a.state.Sessions[0].ID
			a.selectSession(firstID)
			a.state.Settings.Appearance.Mode = tc.mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + tc.mode
			a.state.Settings.Appearance.FontSize = 20
			backend := a.service
			settings := a.state.Settings
			if err := backend.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			a.service = failingSidebarRenameService{Service: backend}
			original := sidebarSession(t, a, firstID).Title
			tt := ui.NewTester(a.View, 900, 600)

			if err := rightClickAccessible(tt, ui.RoleButton, original); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem("Rename"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Retryable renamed title")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()

			if got := sidebarSession(t, a, firstID).Title; got != original {
				t.Fatalf("failed rename changed the authoritative title: %q", got)
			}
			if a.sidebarUI.renameID != firstID || a.sidebarUI.renameTitle != "Retryable renamed title" {
				t.Fatalf("failed rename lost the editor draft: %+v", a.sidebarUI)
			}
			if a.sidebarUI.renameError != "fixture rename failed" || a.errorText != "" {
				t.Fatalf("failure escaped the inline editor: inline=%q global=%q", a.sidebarUI.renameError, a.errorText)
			}
			alert, ok := tt.AccessByRole(ui.RoleAlert, "Rename failed")
			if !ok || alert.Bounds.H <= 0 || alert.Description != "fixture rename failed" {
				t.Fatalf("inline rename alert lost the error details: %+v", alert)
			}
			if input, ok := tt.AccessByRole(ui.RoleTextField, "Session name"); !ok || !input.Focused || input.Value != "Retryable renamed title" {
				t.Fatalf("failed rename did not keep the focused draft input: %+v", input)
			}
			captureSidebarRenameEvidence(t, tt, a, tc.name, "failure")
			tt.MoveTo(ui.Point{X: alert.Bounds.X + alert.Bounds.W/2, Y: alert.Bounds.Y + alert.Bounds.H/2})
			tt.Advance(time.Second)
			if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok || !tt.HasExactText("fixture rename failed") {
				t.Fatal("the sidebar hides the full error from pointer users")
			}

			a.service = backend
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if got := sidebarSession(t, a, firstID).Title; got != "Retryable renamed title" {
				t.Fatalf("retry did not save the draft: %q", got)
			}
			if a.sidebarUI.renameID != "" || a.sidebarUI.renameRequestID != "" || a.sidebarUI.renameError != "" || a.errorText != "" {
				t.Fatalf("successful retry left rename state behind: %+v global=%q", a.sidebarUI, a.errorText)
			}
			captureSidebarRenameEvidence(t, tt, a, tc.name, "retry-success")
		})
	}
}

func TestSidebarRenameEscCancelsAndIgnoresLateFailure(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	original := sidebarSession(t, a, firstID).Title
	backend := a.service
	a.service = failingSidebarRenameService{Service: backend}
	tt := ui.NewTester(a.View, 900, 600)

	if err := rightClickAccessible(tt, ui.RoleButton, original); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Cancelled draft")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.sidebarUI.renameError != "fixture rename failed" || a.sidebarUI.renameTitle != "Cancelled draft" {
		t.Fatalf("failure did not leave a cancellable draft: %+v", a.sidebarUI)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sidebarUI.renameID != "" || a.sidebarUI.renameError != "" || a.sidebarUI.renameRequestID != "" {
		t.Fatalf("Escape did not cancel the pending rename: %+v", a.sidebarUI)
	}
	if got := sidebarSession(t, a, firstID).Title; got != original {
		t.Fatalf("Escape changed the title: %q", got)
	}
	a.service = backend

	// Simulate the old completion after a new editor has been opened. The late
	// failure must be swallowed rather than reopening the cancelled editor.
	a.startSidebarRename(firstID)
	a.sidebarUI.renameRequestID = "sidebar-rename-new"
	a.sidebarUI.renameTitle = "New draft after Escape"
	a.sidebarRenameCommandFinished("sidebar-rename-old", firstID, "Cancelled draft", errors.New("late fixture rename failure"))
	tt.Frame()
	if a.sidebarUI.renameID != firstID || a.sidebarUI.renameTitle != "New draft after Escape" || a.sidebarUI.renameError != "" || a.errorText != "" {
		t.Fatalf("late failure interrupted the new rename editor: %+v global=%q", a.sidebarUI, a.errorText)
	}
}

func TestSidebarRenameLateFailureDoesNotOverwriteAnotherSession(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	a.startSidebarRename(firstID)
	a.sidebarUI.renameRequestID = "sidebar-rename-old"
	a.sidebarUI.renameTitle = "Old draft"
	a.startSidebarRename(secondID)
	a.sidebarUI.renameTitle = "New draft"
	if !a.sidebarRenameCommandFinished("sidebar-rename-old", firstID, "Old draft", errors.New("late fixture rename failure")) {
		t.Fatal("late completion was not consumed")
	}
	if a.sidebarUI.renameID != secondID || a.sidebarUI.renameTitle != "New draft" || a.sidebarUI.renameError != "" || a.errorText != "" {
		t.Fatalf("late failure overwrote another session's rename: %+v global=%q", a.sidebarUI, a.errorText)
	}
}

func TestSidebarRenameAcknowledgementKeepsNewerInput(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.startSidebarRename(firstID)
	a.sidebarUI.renameRequestID = "pending-rename"
	a.sidebarUI.renameTitle = "Edited while saving"
	a.startSidebarRename(firstID)
	a.sidebarRenameCommandFinished("pending-rename", firstID, "First submission", nil)
	if a.sidebarUI.renameID != firstID || a.sidebarUI.renameTitle != "Edited while saving" || a.sidebarUI.renameRequestID != "" {
		t.Fatalf("the acknowledged save consumed newer input: %+v", a.sidebarUI)
	}
}

func captureSidebarRenameEvidence(t *testing.T, tt *ui.Tester, a *App, theme, phase string) {
	t.Helper()
	directory := os.Getenv("GCODE_SIDEBAR_RENAME_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("sidebar-rename-%s-%s-900x600-font20", phase, theme)
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	evidence, err := json.MarshalIndent(map[string]any{
		"phase":             phase,
		"theme":             theme,
		"renderer":          "MyGo ui.NewTester through App.View; not native-window or visual parity acceptance",
		"width":             900,
		"height":            600,
		"fontSize":          20,
		"renameID":          a.sidebarUI.renameID,
		"renameTitle":       a.sidebarUI.renameTitle,
		"renameRequestID":   a.sidebarUI.renameRequestID,
		"renameError":       a.sidebarUI.renameError,
		"globalError":       a.errorText,
		"currentTitle":      a.currentSession().Title,
		"accessibilityTree": tt.AccessAll(),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, name+".json"), append(evidence, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}
