package main

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func conversationActionApp(t *testing.T) *app {
	t.Helper()
	a := newApp()
	a.language = i18n.English
	a.screen = screenTranscript
	a.openSession = "s1"
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", ProjectID: "work", Title: "Original title", UpdatedAt: time.Now()}},
		Projects: []contracts.Project{{ID: "work", Name: "Work"}},
	}
	return a
}

func TestConversationHeadingShowsOnlyAnActualHostTitle(t *testing.T) {
	for _, shape := range []struct {
		name  string
		width int
		dark  bool
	}{
		{name: "narrow light", width: 320},
		{name: "wide dark", width: 1050, dark: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			a := conversationActionApp(t)
			row := &a.link.mirror.state.Sessions[0]
			row.Title = "New conversation"
			row.TitlePlaceholder = true
			tt := ui.NewTesterWith(func() { a.view() }, float32(shape.width), 860, ui.TesterOptions{Dark: shape.dark})
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleHeading, row.Title); ok {
				t.Fatal("the header showed the list placeholder")
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Conversation actions")); !ok {
				t.Fatal("the conversation actions disappeared with the title")
			}
			row.Title, row.TitlePlaceholder = "Summarize the workspace", false
			a.hostProjectionChanged()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleHeading, row.Title); !ok {
				t.Fatalf("the header did not display the host title: %v", tt.Texts())
			}
			row.Title = "New conversation"
			a.hostProjectionChanged()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleHeading, row.Title); !ok {
				t.Fatal("the header hid an explicit title that matched the placeholder spelling")
			}
		})
	}
}

func writeConversationActionShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GCODE_CONVERSATION_MENU_EVIDENCE_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(tt.Texts(), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func settleConversationFailure(a *app, command contracts.Command) {
	a.chatPanel.busy = true
	a.settleConversationAction(a.link, a.openSession, a.chatPanel.panelID, command,
		errors.New("the fixture rejected the conversation action"))
}

func settleConversationSuccess(a *app, command contracts.Command) {
	a.chatPanel.busy = true
	a.settleConversationAction(a.link, a.openSession, a.chatPanel.panelID, command, nil)
}

func TestConversationCopyLinkWritesDesktopReference(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := conversationActionApp(t)
		// Copying the known session reference does not need an active host command.
		a.link.phase = phaseIdle
		a.openConversationPanel(conversationMore)
		tt := ui.NewTesterWith(func() { a.view() }, 320, 860, ui.TesterOptions{Dark: dark})
		if err := tt.Click(a.t("Copy session link")); err != nil {
			t.Fatal(err)
		}
		ref := contracts.PromptReference{Kind: "session", ID: "s1", Label: "Original title"}
		if got := tt.Clipboard(); got != ref.Markdown() || !tt.HasText(a.t("Copied")) {
			t.Fatalf("clipboard = %q, visible text = %v", got, tt.Texts())
		}
	}
}

func TestConversationRenameFailureKeepsPanelAndDraft(t *testing.T) {
	a := conversationActionApp(t)
	tt := build(t, a)
	a.openConversationPanel(conversationRename)
	a.chatPanel.title = "Draft title"
	tt.Frame()
	writeConversationActionShot(t, tt, "rename-failure-before")

	title := "Draft title"
	command := contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: &title},
	}
	settleConversationFailure(a, command)
	tt.Frame()
	writeConversationActionShot(t, tt, "rename-failure-after")

	if !a.chatPanelOpen.Get() || a.chatPanel.title != "Draft title" {
		t.Fatalf("rename failure closed or reset the editor: open=%v title=%q notice=%q", a.chatPanelOpen.Get(), a.chatPanel.title, a.notice)
	}
	if !tt.HasText("Unexpected problem") && !tt.HasText("fixture rejected") {
		t.Fatalf("rename failure is not shown in the open panel: %v", tt.Texts())
	}
}

func TestConversationArchiveFailureKeepsConfirmation(t *testing.T) {
	a := conversationActionApp(t)
	tt := build(t, a)
	a.openConversationPanel(conversationArchive)
	tt.Frame()
	writeConversationActionShot(t, tt, "archive-failure-before")

	command := contracts.Command{Kind: "session.archive", ID: "s1", Enabled: true}
	settleConversationFailure(a, command)
	tt.Frame()
	writeConversationActionShot(t, tt, "archive-failure-after")

	if !a.chatPanelOpen.Get() || a.chatPanel.kind != conversationArchive {
		t.Fatalf("archive failure closed the confirmation: open=%v kind=%d notice=%q", a.chatPanelOpen.Get(), a.chatPanel.kind, a.notice)
	}
	if !tt.HasText("Unexpected problem") && !tt.HasText("fixture rejected") {
		t.Fatalf("archive failure is not shown in the open panel: %v", tt.Texts())
	}
}

func TestConversationActionFailureDoesNotReopenAfterBack(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationRename)
	a.chatPanel.title = "Draft title"
	panelID := a.chatPanel.panelID
	a.chatPanelOpen.Set(false)
	a.chatPanel.busy = true
	a.settleConversationAction(a.link, a.openSession, panelID, contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("Draft title")},
	}, errors.New("the fixture rejected the conversation action"))
	if a.chatPanelOpen.Get() || a.notice != "" {
		t.Fatalf("a failed action restored a dismissed panel: open=%v notice=%q", a.chatPanelOpen.Get(), a.notice)
	}
}

func TestConversationActionIgnoresDuplicateSubmit(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationRename)
	a.chatPanel.busy = true
	panelID := a.chatPanel.panelID
	a.sendConversationAction(contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("Draft title")},
	})
	if !a.chatPanelOpen.Get() || !a.chatPanel.busy || a.chatPanel.panelID != panelID {
		t.Fatalf("duplicate submit changed the active request: %+v", a.chatPanel)
	}
}

func TestConversationActionFailureCannotOverwriteANewPanel(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationRename)
	oldPanelID := a.chatPanel.panelID
	a.chatPanelOpen.Set(false)
	a.openConversationPanel(conversationRename)
	a.chatPanel.title = "New draft"
	a.chatPanel.busy = true
	a.settleConversationAction(a.link, a.openSession, oldPanelID, contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("Old draft")},
	}, errors.New("the fixture rejected the conversation action"))
	if a.chatPanel.title != "New draft" || a.chatPanel.notice != "" || !a.chatPanel.busy {
		t.Fatalf("stale action overwrote the new panel: title=%q notice=%q", a.chatPanel.title, a.chatPanel.notice)
	}
}

func TestConversationPinAndModelKeepTheirCloseOnSubmitBehavior(t *testing.T) {
	for _, command := range []contracts.Command{
		{Kind: "session.update", Session: &contracts.SessionUpdate{ID: "s1", Pinned: ptr(true)}},
		{Kind: "session.update", Session: &contracts.SessionUpdate{ID: "s1", ModelID: ptr("model")}},
	} {
		if conversationActionKeepsPanel(command) {
			t.Fatalf("existing action unexpectedly became an in-panel action: %+v", command)
		}
	}
	for _, command := range []contracts.Command{
		{Kind: "session.update", Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("title")}},
		{Kind: "session.archive", ID: "s1", Enabled: true},
	} {
		if !conversationActionKeepsPanel(command) {
			t.Fatalf("editor action does not keep its panel: %+v", command)
		}
	}
}

func TestConversationRenameSuccessClosesPanel(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationRename)
	a.chatPanel.title = "New title"
	command := contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("New title")},
	}
	settleConversationSuccess(a, command)
	if a.chatPanelOpen.Get() || a.screen != screenTranscript {
		t.Fatalf("successful rename left panel=%v screen=%d", a.chatPanelOpen.Get(), a.screen)
	}
}

func TestConversationRenameSuccessKeepsEditsMadeDuringRequest(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationRename)
	a.chatPanel.title = "Newer draft"
	settleConversationSuccess(a, contracts.Command{
		Kind:    "session.update",
		Session: &contracts.SessionUpdate{ID: "s1", Title: ptr("Submitted title")},
	})
	if !a.chatPanelOpen.Get() || a.chatPanel.busy || a.chatPanel.title != "Newer draft" {
		t.Fatalf("successful rename discarded the newer draft: %+v", a.chatPanel)
	}
}

func TestConversationArchiveCompletionLeavesAnotherScreenOpen(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationArchive)
	a.screen = screenSettings
	settleConversationSuccess(a, contracts.Command{Kind: "session.archive", ID: "s1", Enabled: true})
	if a.screen != screenSettings {
		t.Fatal("archive completion changed the active screen")
	}
}

func TestConversationRestoreKeepsCurrentConversationOpen(t *testing.T) {
	a := conversationActionApp(t)
	a.link.mirror.state.Sessions[0].Archived = true
	a.openConversationPanel(conversationMore)
	tt := ui.NewTester(a.view, 360, 800)
	tt.Frame()
	if !tt.HasText(a.t("Restore")) || tt.HasText(a.t("Archive")) {
		t.Fatalf("archived actions = %v", tt.Texts())
	}
	settleConversationSuccess(a, contracts.Command{Kind: "session.archive", ID: "s1"})
	if a.chatPanelOpen.Get() || a.screen != screenTranscript || a.openSession != "s1" {
		t.Fatal("restoring changed the active conversation")
	}
}

func TestConversationDeleteRequiresConfirmationAndReturnsToList(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationMore)
	tt := ui.NewTester(a.view, 360, 800)
	tt.Frame()
	menu, ok := tt.AccessByRole(ui.RoleDialog, a.t("Conversation actions"))
	if !ok {
		t.Fatal("conversation actions did not open")
	}
	tt.Scroll(menu.Bounds.Center(), 0, 700)
	if err := tt.Click(a.t("Delete")); err != nil {
		t.Fatal(err)
	}
	if a.chatPanel.kind != conversationDelete || a.chatPanel.busy || !tt.HasText(a.t("Delete session?")) {
		t.Fatal("delete skipped confirmation")
	}
	command := contracts.Command{Kind: "session.delete", ID: "s1"}
	settleConversationFailure(a, command)
	if !a.chatPanelOpen.Get() || a.chatPanel.notice == "" {
		t.Fatal("failed delete closed the confirmation or hid its error")
	}
	settleConversationSuccess(a, command)
	if a.chatPanelOpen.Get() || a.screen != screenSessions {
		t.Fatal("deleted conversation remained open")
	}
}

func TestConversationArchiveSuccessReturnsToList(t *testing.T) {
	a := conversationActionApp(t)
	a.openConversationPanel(conversationArchive)
	settleConversationSuccess(a, contracts.Command{Kind: "session.archive", ID: "s1", Enabled: true})
	if a.chatPanelOpen.Get() || a.screen != screenSessions {
		t.Fatalf("successful archive left panel=%v screen=%d", a.chatPanelOpen.Get(), a.screen)
	}
}
