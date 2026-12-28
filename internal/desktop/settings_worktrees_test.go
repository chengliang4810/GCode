package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/host"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
)

func TestWorktreesSettings(t *testing.T) {
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	root := initDesktopRepo(t)
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := t.Context()
	snapshot := func() contracts.Snapshot {
		t.Helper()
		state, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	settings := snapshot().Settings
	settings.General.Language = "en"
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	app, err := New(core)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var tt *ui.Tester
	render := func(section string, dark bool, width float32) {
		app.palette = design.Palette("gcode", dark)
		app.settingsSectionSignal().Set(section)
		tt = ui.NewTester(func() {
			c := ui.Current()
			theme := app.palette.UI()
			if width < 500 {
				theme.FontSize = 20
			}
			c.SetTheme(theme)
			app.settingsView()
		}, width, 1200)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
	}
	render("Worktrees", false, 900)
	if !tt.HasText("Open a Git project to manage its worktrees.") {
		t.Fatal("expected the empty projects view")
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !snapshot().Projects[0].GitDetected {
		if time.Now().After(deadline) {
			t.Fatal("project scan did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	app.apply(snapshot())
	tt.Frame()
	if _, ok := tt.Find("Create worktree"); !ok {
		t.Fatalf("project discovery did not update the open settings page: %v", tt.Texts())
	}
	render("General", false, 900)
	click("Choose Auto-archive inactive chats")
	click("7 days")
	if snapshot().Settings.General.AutoArchiveAfter != "7d" {
		t.Fatalf("archive not saved: %v", tt.Texts())
	}
	click("Choose Delete archived chats after")
	click("Custom…")
	click("Days")
	tt.Type("0")
	click("Save")
	if !tt.HasText("Enter a whole number from 1 to 36500.") || snapshot().Settings.General.AutoDeleteAfter != "" {
		t.Fatalf("invalid purge interval accepted: %v", tt.Texts())
	}
	click("Days")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("16")
	click("Save")
	if snapshot().Settings.General.AutoDeleteAfter != "16d" {
		t.Fatalf("purge not saved: %v", tt.Texts())
	}
	render("Worktrees", true, 640)
	click("Choose Clean up unused worktrees after")
	click("14 days")
	if _, ok := tt.Find("Days"); ok || snapshot().Settings.General.WorktreeCleanupAfter != "14d" {
		t.Fatalf("preset should save without a second prompt: %v", tt.Texts())
	}
	click("Choose Clean up unused worktrees after")
	click("Custom…")
	click("Cancel")
	if snapshot().Settings.General.WorktreeCleanupAfter != "14d" || !tt.HasText("14 days") {
		t.Fatal("cancelling custom cleanup changed the preset")
	}
	click("Choose Clean up unused worktrees after")
	click("Custom…")
	click("Days")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("12")
	click("Save")
	if snapshot().Settings.General.WorktreeCleanupAfter != "12d" || !tt.HasText("12 days") {
		t.Fatalf("cleanup not saved: %v", tt.Texts())
	}
	click("Choose Clean up unused worktrees after")
	click("Never")
	if snapshot().Settings.General.WorktreeCleanupAfter != "" || !tt.HasText("Never") {
		t.Fatal("disabling cleanup did not save immediately")
	}
	click("Create worktree")
	if !tt.HasText("Base branch") {
		t.Fatalf("create dialog missing: %v", tt.Texts())
	}
	click("Create")
	rows := snapshot().Projects[0].Worktrees
	if len(rows) != 2 || !tt.HasText(rows[1].Branch) {
		t.Fatalf("tree missing: %+v, %v", rows, tt.Texts())
	}
	tree := rows[1]
	open := "New chat in worktree — " + tree.Branch
	remove := "Remove worktree — " + tree.Branch
	app.draft = "Keep this draft"
	click(open)
	if app.draft != "Keep this draft" {
		t.Fatal("opening a worktree discarded a draft")
	}
	app.draft = ""
	click(open)
	deadline = time.Now().Add(10 * time.Second)
	for {
		state := snapshot()
		if state.RepoRefs[app.footerGit.Scope.Key()].State == contracts.LoadReady {
			app.apply(state)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worktree refs did not load")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if plan := app.composerFooterCheckoutPlan(); plan == nil || plan.Kind != contracts.CheckoutReuse || plan.Branch != tree.Branch || plan.Path != tree.Path {
		t.Fatalf("wrong checkout for new chat: %+v", plan)
	}
	render("Worktrees", false, 460)
	for _, label := range []string{open, remove, "Create worktree", "Choose Clean up unused worktrees after"} {
		bounds, ok := tt.Find(label)
		if !ok || bounds.X < 0 || bounds.X+bounds.W > 460 || bounds.W <= 0 {
			t.Fatalf("narrow control %q: %+v", label, bounds)
		}
	}
	head := filepath.Join(root, ".git", "HEAD")
	if err := os.Rename(head, head+".offline"); err != nil {
		t.Fatal(err)
	}
	click("Refresh worktrees")
	if err := os.Rename(head+".offline", head); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Error details"); !ok || !tt.HasText(tree.Branch) {
		t.Fatalf("failed refresh should keep the list and show an error: %v", tt.Texts())
	}
	if err := tt.Click(remove); err == nil && tt.HasText("The worktree directory will be removed. Its branch will be kept.") {
		t.Fatal("failed refresh permitted removal using stale status")
	}
	file := filepath.Join(tree.Path, "private.txt")
	if err := os.WriteFile(file, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	click("Refresh worktrees")
	if _, ok := tt.Find("Error details"); ok {
		t.Fatal("successful retry did not clear the error")
	}
	click("Worktree details — " + tree.Branch)
	if !tt.HasText("private.txt") {
		t.Fatalf("worktree changes missing: %v", tt.Texts())
	}
	click("Close dialog")
	if err := tt.Click(remove); err == nil && tt.HasText("The worktree directory will be removed. Its branch will be kept.") {
		t.Fatal("dirty tree permitted removal")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	click("Refresh worktrees")
	click(remove)
	click("Cancel")
	if _, err := os.Stat(tree.Path); err != nil {
		t.Fatal(err)
	}
	click(remove)
	click("Remove")
	if _, err := os.Stat(tree.Path); !os.IsNotExist(err) {
		t.Fatalf("worktree remained after confirmation: %v, %v", err, tt.Texts())
	}
}
