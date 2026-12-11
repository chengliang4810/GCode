package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/engine"
	"gcode/internal/i18n"
	"gcode/internal/storage"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// generalPageAppWithUnsetChoices 复现一个旧设置文件：建好数据目录后把两个选择字段
// 清空，再打开核心和桌面。这正是「刚安装完、设置文件里还没有这个字段」的形状。
func generalPageAppWithUnsetChoices(t *testing.T) (*App, *engine.Engine) {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	first, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(home, ".gcode", "engine.json")
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	snapshot, ok := disk["snapshot"].(map[string]any)
	if !ok {
		t.Fatal("engine index has no snapshot")
	}
	settings, ok := snapshot["settings"].(map[string]any)
	if !ok {
		t.Fatal("engine index has no settings")
	}
	general, ok := settings["general"].(map[string]any)
	if !ok {
		t.Fatal("engine index has no general settings")
	}
	settings["workflowMode"] = ""
	general["threadNamingModel"] = ""
	if data, err = json.Marshal(disk); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(core)
	if err != nil {
		core.Close()
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.palette = design.Palette("gcode-dark", true)
	return app, core
}

// 通用页上的两个选择器必须显示一项具体选项。旧设置文件里没有字段时读到的是空串，
// 触发器显示的就是空白下拉框——这条回归盯的是「显示得出一项」，而不只是「存得对」。
// 中文场景也验证选择「始终开启」能保存到核心。
func TestGeneralPageShowsWorkflowAndNamingChoices(t *testing.T) {
	for _, language := range []string{"en", i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			app, core := generalPageAppWithUnsetChoices(t)
			settings := app.state.Settings
			settings.General.Language = language
			if err := core.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := core.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			app.apply(snapshot)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { app.generalSettings() })
			}, 900, 1600)
			defer tt.Close()
			tt.SetLocale(language)
			wantWorkflow, wantNaming := "On demand", "Current conversation model"
			if language == i18n.Chinese {
				wantWorkflow, wantNaming = "按需", "当前对话模型"
			}
			// Find 要求整段文字相等，所以命中的是选择器触发器本身，而不是行说明里
			// 顺带提到的同一个词。
			for _, text := range []string{wantWorkflow, wantNaming} {
				if _, ok := tt.Find(text); !ok {
					t.Fatalf("general page does not show %q (naming setting %q): %q", text, app.state.Settings.General.ThreadNamingModel, tt.Texts())
				}
			}
			if language != i18n.Chinese {
				return
			}
			// 选中另一项后要落到核心，而不只是改界面上的字符串。
			if err := tt.Click(wantWorkflow); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("始终开启"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			snapshot, err = core.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if snapshot.Settings.WorkflowMode != contracts.WorkflowModeAlwaysOn {
				t.Fatalf("workflow choice was not saved: %q", snapshot.Settings.WorkflowMode)
			}
		})
	}
}
