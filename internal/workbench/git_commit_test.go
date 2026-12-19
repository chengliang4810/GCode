package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/gitworkspace"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
)

func TestGitCommitFromHistory(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	git := func(args ...string) string {
		t.Helper()
		value, err := gitworkspace.Output(ctx, root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	git("init", "-b", "main")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgSign", "false")
	git("commit", "--allow-empty", "-m", "Start")
	for _, file := range []string{"draft.txt", "ready.txt"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("Content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "ready.txt")
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state := New(nil, core)
	defer state.Close()
	state.ProjectID = snapshot.Projects[0].ID
	state.Update(snapshot)
	state.OpenSurface("history")
	tt := ui.NewTester(state.historyView, 620, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
	}
	click("Commit changes")
	if !tt.HasText("ready.txt") || !tt.HasText("draft.txt") {
		t.Fatalf("status: %v", tt.Texts())
	}
	click("Commit message")
	tt.Type("Save staged changes")
	click("Commit")
	if files := git("ls-tree", "-r", "--name-only", "HEAD"); files != "ready.txt" || !tt.HasText("Save staged changes") {
		t.Fatalf("staged commit: %q, %v", files, tt.Texts())
	}
	click("Commit changes")
	click("Include all unstaged and untracked files")
	click("Commit message")
	tt.Type("Save draft")
	click("Commit")
	if files := git("ls-tree", "-r", "--name-only", "HEAD"); files != "draft.txt\nready.txt" || !tt.HasText("Save draft") {
		t.Fatalf("all files: %q, %v", files, tt.Texts())
	}
}
