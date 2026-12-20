//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/resources"
)

func TestDesktopLocalGlobalSkillSettings(t *testing.T) {
	binary, artifacts := testPaths(t)
	home, data, extra := t.TempDir(), filepath.Join(artifacts, "data"), t.TempDir()
	env := []string{"HOME=" + home, "USERPROFILE=" + home}
	addSkill := func(root, name string) string {
		t.Helper()
		path := filepath.Join(root, name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\nname: "+name+"\ndescription: Review project changes\n---\nRead the diff first."), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	global := addSkill(filepath.Join(home, ".agents", "skills"), "review-diff")
	custom := addSkill(extra, "custom-review")
	start := func(phase, theme string) *nativeApp {
		t.Helper()
		app := startAppWithEnv(t, binary, artifacts, phase, data, "Compact mode", env, "--local", "--appearance", theme, "--language", "en", "--width", "900", "--height", "650")
		app.act("settings-nav-Skills", "press", "")
		return app
	}
	inspect := func(app *nativeApp, name, path string) {
		t.Helper()
		app.act("resource-view:skill-"+name, "press", "")
		detail := app.waitKey("resource-file-path")
		want, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.Stat(detail.Label)
		if err != nil || !os.SameFile(got, want) {
			t.Fatalf("skill %q opened %q; want %q", name, detail.Label, path)
		}
		if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "key", "key": "Escape"}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	app := start("first", "dark")
	inspect(app, "review-diff", global)
	app.act("skill-roots-add", "press", "")
	app.act("resource-directory-path", "setValue", extra)
	app.act("directory-save", "press", "")
	app.await("skill directory saved on the host", func() error {
		config, err := resources.ReadSettings(data)
		if err != nil {
			return err
		}
		if len(config.SkillRoots) != 1 {
			return fmt.Errorf("configured directories: %v", config.SkillRoots)
		}
		want, err := os.Stat(extra)
		if err != nil {
			return err
		}
		got, err := os.Stat(config.SkillRoots[0])
		if err != nil || !os.SameFile(got, want) {
			return fmt.Errorf("configured directories: %v", config.SkillRoots)
		}
		return nil
	})
	inspect(app, "custom-review", custom)
	app.capture("skill-directories")
	app.stop()
	reopened := start("reopened", "light")
	inspect(reopened, "review-diff", global)
	inspect(reopened, "custom-review", custom)
	reopened.capture("restored-skills")
}
