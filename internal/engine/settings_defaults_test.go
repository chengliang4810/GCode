package engine

import (
	"context"
	"encoding/json"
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

// 旧设置文件里没有的字段读出来是空串。空串必须补成当前默认值，否则设置页的
// 选择器没有可显示的那一项，看上去就是空白。
func TestMissingSettingsChoicesReadAsDefaults(t *testing.T) {
	home := t.TempDir()
	core := openStoredCore(t, home)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(home, ".gcode", "engine.json")
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	var disk diskState
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	disk.Snapshot.Settings.WorkflowMode = ""
	disk.Snapshot.Settings.General.ThreadNamingModel = ""
	if data, err = json.Marshal(disk); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, data, 0600); err != nil {
		t.Fatal(err)
	}
	reopened := openStoredCore(t, home)
	defer reopened.Close()
	snapshot, err := reopened.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.WorkflowMode != contracts.DefaultWorkflowMode ||
		snapshot.Settings.General.ThreadNamingModel != contracts.DefaultThreadNamingModel {
		t.Fatalf("unset choices did not read as defaults: workflow=%q naming=%q",
			snapshot.Settings.WorkflowMode, snapshot.Settings.General.ThreadNamingModel)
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
	settings.WorkflowMode = contracts.WorkflowModeDisabled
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
	if restored.Settings.WorkflowMode != contracts.WorkflowModeDisabled || restored.Settings.General.ThreadNamingModel != "first-message" {
		t.Fatalf("saved choices were rewritten: workflow=%q naming=%q",
			restored.Settings.WorkflowMode, restored.Settings.General.ThreadNamingModel)
	}
}
