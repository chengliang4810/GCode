package engine

import (
	"context"

	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// openStoredCore 直接打开核心，不经过会固定命名模型以稳定调用次数的测试夹具：
// 这里要看的正是读盘后的设置本身。
func openStoredCore(t *testing.T, home string) *Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := Open(Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return core
}

func TestMissingSettingsChoicesReadAsDefaults(t *testing.T) {
	home := t.TempDir()
	core := openStoredCore(t, home)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".gcode", "host", "settings.json")
	if err := os.WriteFile(path, []byte(`{"general":{"threadNamingModel":""}}`), 0600); err != nil {
		t.Fatal(err)
	}
	reopened := openStoredCore(t, home)
	defer reopened.Close()
	snapshot, err := reopened.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.General.ThreadNamingModel != contracts.DefaultThreadNamingModel {
		t.Fatalf("unset choices did not read as defaults: naming=%q", snapshot.Settings.General.ThreadNamingModel)
	}
}

// 已经保存过的选择不因默认值变化而被改写。
func TestSavedSettingsChoicesSurviveRestart(t *testing.T) {
	home := t.TempDir()
	core := openStoredCore(t, home)
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.ThreadNamingModel = "first-message"
	if err := core.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openStoredCore(t, home)
	defer reopened.Close()
	restored, err := reopened.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if restored.Settings.General.ThreadNamingModel != "first-message" {
		t.Fatalf("saved choices were rewritten: naming=%q", restored.Settings.General.ThreadNamingModel)
	}
}
