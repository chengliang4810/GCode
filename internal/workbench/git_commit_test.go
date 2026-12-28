package workbench

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/gitworkspace"
	"gcode/internal/host"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
)

func TestGitCommitIncludeAllErrorKeepsStagedSelection(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			state, _, snapshot := testWorkspace(t)
			project := snapshot.Projects[0]
			git := func(args ...string) string {
				t.Helper()
				out, err := gitworkspace.Output(t.Context(), project.Path, args...)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			git("init", "-b", "main")
			git("config", "user.name", "Test")
			git("config", "user.email", "test@example.invalid")
			git("config", "commit.gpgSign", "false")
			git("add", "README.md")
			snapshot.Settings.Appearance.Mode = mode
			state.ProjectID = project.ID
			state.Update(snapshot)
			state.OpenSurface("history")
			tt := ui.NewTester(func() {
				if mode == "dark" {
					ui.Current().SetTheme(ui.DarkTheme())
				} else {
					ui.Current().SetTheme(ui.LightTheme())
				}
				state.historyView()
			}, 420, 600)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%v: %v", err, tt.Texts())
				}
			}
			const all = "Include all unstaged and untracked files"
			click("Commit changes")
			tt.Advance(designsystem.DialogEnterDuration)
			click("Commit message")
			tt.Type("Keep staged")
			click(all)
			if box, ok := tt.AccessByRole(ui.RoleCheckBox, all); !ok || !box.Checked {
				t.Fatal("could not select all before the filter failed")
			}
			writeWorkspaceFile(t, project.Path, ".git/info/attributes", []byte("*.go filter=broken\n"))
			git("config", "filter.broken.required", "true")
			git("config", "filter.broken.clean", "echo preview-filter-failed >&2; exit 1")
			click("Refresh")
			box, ok := tt.AccessByRole(ui.RoleCheckBox, all)
			if !ok || !box.Disabled || box.Checked {
				t.Fatalf("all-files option still available or checked: %+v, %v", box, tt.Texts())
			}
			tt.ClickAt(box.Bounds.Center())
			if box, ok := tt.AccessByRole(ui.RoleCheckBox, all); !ok || box.Checked {
				t.Fatal("disabled all-files option accepted a click")
			}
			if !tt.HasText("preview-filter-failed") || !tt.HasText("README.md") {
				t.Fatalf("missing filter reason or staged list: %v", tt.Texts())
			}
			var alert ui.AccessInfo
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleAlert && strings.Contains(node.Name, "preview-filter-failed") {
					alert = node
					break
				}
			}
			if alert.Bounds.W <= 0 || alert.Bounds.H <= 0 {
				t.Fatal("filter error not exposed as a visible alert")
			}
			if alert.Bounds.X+alert.Bounds.W > box.Bounds.X+box.Bounds.W-design.SpaceMD {
				t.Fatalf("filter error overlaps the scrollbar: alert=%+v checkbox=%+v", alert.Bounds, box.Bounds)
			}
			if dir := os.Getenv("GCODE_HISTORY_EVIDENCE"); dir != "" {
				t.Logf("checkbox=%+v alert=%+v", box.Bounds, alert.Bounds)
				f, err := os.Create(filepath.Join(dir, "git-commit-all-error-"+mode+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			click("Commit")
			if got := git("ls-tree", "-r", "--name-only", "HEAD"); got != "README.md" || git("log", "-1", "--format=%s") != "Keep staged" {
				t.Fatalf("staged selection or draft lost: %q", got)
			}
		})
	}
}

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
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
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
