package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"github.com/egoist/mygo/ui"
)

func TestFileShutdownManualDraftIsolationAndExplicitDiscard(t *testing.T) {
	s, core, snapshot := testWorkspace(t)
	s.snapshot.Settings.Files.Autosave = false
	id := snapshot.Projects[0].ID + ":internal/theme.go"
	s.SwitchSession("one")
	s.OpenFile(id)
	first := s.documents[id]
	first.editor.Buffer.Set("one\r\nnext\nlast\r")
	want := first.fileText()
	s.SwitchSession("two")
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("do not keep")
	tt := ui.NewTester(s.View, 900, 600)
	s.CloseActive()
	tt.Frame()
	if err := tt.Click("Don't save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("temporary")
	d.editor.Buffer.Set(d.file.Content)
	edits := s.FileEditsOnClose()
	if len(edits) != 1 || edits[0].text != want || edits[0].write {
		t.Fatalf("manual edits included clean, restored or discarded text: %+v", edits)
	}
	dir := t.TempDir()
	for _, remote := range []bool{true, true, false} {
		if err := SettleFileEdits(t.Context(), core, edits, dir, remote); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"local", "remote"} {
		files, err := filepath.Glob(filepath.Join(dir, "file-recovery", source, "*.json"))
		if err != nil || len(files) != 1 {
			t.Fatalf("expected one isolated copy per source: %v %v", files, err)
		}
		got, err := os.ReadFile(files[0])
		var draft struct{ ProjectID, Path, Text string }
		if err != nil || json.Unmarshal(got, &draft) != nil || draft.Text != want || draft.ProjectID != first.file.ProjectID || draft.Path != first.file.Path {
			t.Fatalf("wrong manual recovery data: %+v %v", draft, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(snapshot.Projects[0].Path, first.file.Path)); err != nil || string(got) != first.file.Content {
		t.Fatalf("manual edit overwrote original: %q %v", got, err)
	}
}

func TestFileShutdownManualSaveProtectsNewerUnsubmittedInput(t *testing.T) {
	s, core, snap := testWorkspace(t)
	s.snapshot.Settings.Files.Autosave = false
	id := snap.Projects[0].ID + ":internal/theme.go"
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("B")
	s.Dispatch = func(contracts.Operation, func(error) bool) {}
	s.save(id)
	d.editor.Buffer.Set("C")
	s.save(id)
	d.editor.Buffer.Set("D")
	edits := s.FileEditsOnClose()
	dir := t.TempDir()
	if err := SettleFileEdits(t.Context(), core, edits, dir, false); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(snap.Projects[0].Path, d.file.Path)); err != nil || string(got) != "C" {
		t.Fatalf("wrong manual save: %q %v", got, err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "file-recovery", "local", "*.json"))
	if len(files) != 1 {
		t.Fatalf("unsubmitted input lost: %v", files)
	}
	data, err := os.ReadFile(files[0])
	var draft struct{ Text string }
	if err != nil || json.Unmarshal(data, &draft) != nil || draft.Text != "D" {
		t.Fatalf("recovered %q %v", draft.Text, err)
	}
}

func TestFileShutdownTimeoutPreservesBothPaneEdits(t *testing.T) {
	s, core, snap := testWorkspace(t)
	snap.Settings.Files.Autosave = true
	s.Update(snap)
	other := leafState(t, core, snap, "second")
	id := snap.Projects[0].ID + ":internal/theme.go"
	s.OpenFile(id)
	other.OpenFile(id)
	s.documents[id].editor.Buffer.Set("first draft")
	other.documents[id].editor.Buffer.Set("second draft")
	edits := append(s.FileEditsOnClose(), other.FileEditsOnClose()...)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := SettleFileEdits(ctx, core, edits, dir, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("missing shutdown error: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "file-recovery", "remote", "*.json"))
	if len(files) != 2 {
		t.Fatalf("two independent edits shared a recovery slot: %v", files)
	}
}

func TestFileShutdownDoesNotRecoverIdenticalConfirmedPaneEdits(t *testing.T) {
	s, core, snap := testWorkspace(t)
	snap.Settings.Files.Autosave = true
	s.Update(snap)
	other := leafState(t, core, snap, "second")
	id := snap.Projects[0].ID + ":internal/theme.go"
	for _, pane := range []*State{s, other} {
		pane.OpenFile(id)
		pane.documents[id].editor.Buffer.Set("shared change")
	}
	edits := append(s.FileEditsOnClose(), other.FileEditsOnClose()...)
	dir := t.TempDir()
	if err := SettleFileEdits(t.Context(), core, edits, dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "file-recovery")); !os.IsNotExist(err) {
		t.Fatalf("confirmed remote content retained locally: %v", err)
	}
}

func TestFileShutdownRejectsQueuedWriteAfterGitSwitchWithIdenticalBytes(t *testing.T) {
	s, core, snap := testWorkspace(t)
	p := snap.Projects[0]
	git := func(args ...string) {
		t.Helper()
		if _, err := gitworkspace.Output(t.Context(), p.Path, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("add", "internal/theme.go")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgSign=false", "commit", "-m", "baseline")
	refresh := func() {
		t.Helper()
		if err := core.RefreshProjectFiles(t.Context(), contracts.RefreshProjectFiles{ID: p.ID}); err != nil {
			t.Fatal(err)
		}
		s.Update(projectSnapshot(t, core))
	}
	refresh()
	id := p.ID + ":internal/theme.go"
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("only for main")
	s.snapshot.Settings.Files.Autosave = true
	edits := s.FileEditsOnClose()
	git("switch", "-c", "topic")
	if err := SettleFileEdits(t.Context(), core, edits, t.TempDir(), false); err == nil {
		t.Error("write accepted before the file scan noticed an external switch")
	}
	refresh()
	if s.snapshot.Projects[0].Branch != "topic" {
		t.Fatal("checkout change not observed")
	}
	if d.conflict == nil || d.conflict.DocumentBranch != "topic" || d.file.DocumentBranch != "main" {
		t.Fatalf("branch change did not preserve the original owner: %+v %+v", d.file, d.conflict)
	}
	if err := SettleFileEdits(t.Context(), core, edits, t.TempDir(), false); err == nil {
		t.Error("stale save accepted on another branch")
	}
	if got, err := os.ReadFile(filepath.Join(p.Path, "internal/theme.go")); err != nil || string(got) != "package theme\n" || d.fileText() != "only for main" {
		t.Fatalf("branch switch wrote to the wrong checkout or lost draft: %q %v", got, err)
	}
}
