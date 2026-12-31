//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/storage"
)

func TestDesktopLocalComposerConversationWidth(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, windowWidth := range []int{900, 1680} {
			t.Run(fmt.Sprintf("%s-%d", appearance, windowWidth), func(t *testing.T) {
				binary, artifacts := testPaths(t)
				data := filepath.Join(artifacts, "profile")
				store, err := storage.Open(storage.Options{Directory: data})
				if err != nil {
					t.Fatal(err)
				}
				core, err := openExecutionCore(t, host.Options{Storage: store})
				if err != nil {
					t.Fatal(err)
				}
				defer core.Close()
				settings := executionSettings(t, core)
				settings.Appearance.TranscriptWidth = 1200
				if windowWidth == 900 {
					settings.Appearance.TranscriptFont = "Geist"
					settings.Appearance.TranscriptFontSize = 18
					settings.Appearance.TranscriptDensity = "relaxed"
				}
				if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
					t.Fatal(err)
				}
				if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: "Conversation width"}); err != nil {
					t.Fatal(err)
				}
				snapshot, err := core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				sessionID := snapshot.Sessions[0].ID

				configureChat(t, core, chatEndpoint(t, func(string) string {
					return "## 对话阅读\n\n调整 `TranscriptWidth` 时，输入框会跟随对话内容居中。\n\n> 已保存的宽度会保留。\n\n```go\nfunc contentWidth(pane, limit int) int {\n\treturn min(pane, limit)\n}\n```"
				}))
				sendTurn(t, core, sessionID, "local/assistant", "调整内容宽度后，输入框应同步调整。")
				if err := core.Close(); err != nil {
					t.Fatal(err)
				}
				app := startApp(t, binary, artifacts, "width", data, "--local", "--appearance", appearance,
					"--width", fmt.Sprint(windowWidth), "--height", "880")
				app.act("back-to-conversations", "press", "")
				app.act("sidebar-session:"+sessionID, "press", "")
				waitInfo := func(visible bool) {
					t.Helper()
					app.await("info card visibility", func() error {
						tree, err := app.client.tree()
						if err != nil {
							return err
						}
						// The branch/changes row is the card's stable anchor;
						// its wording changes with the interface language.
						found := false
						for _, node := range tree.Nodes {
							var key string
							if json.Unmarshal(node.Key, &key) == nil && key == "session-info-branch-changes" {
								found = true
							}
						}
						if found != visible {
							return fmt.Errorf("info card visible=%t, want %t", found, visible)
						}
						return nil
					})
				}
				// Pin the info card closed so this test measures the conversation
				// width independently of the card's automatic docking threshold.
				app.act("titlebar-session-info", "press", "")
				waitInfo(true)
				app.act("titlebar-session-info", "press", "")
				waitInfo(false)
				waitWidth := func(width int) {
					t.Helper()
					app.await("conversation width is persisted", func() error {
						saved, err := readCommittedSnapshot(data)
						if err != nil {
							return err
						}
						p, want := saved.Settings.Appearance, settings.Appearance
						if p.TranscriptFont != want.TranscriptFont || p.TranscriptFontSize != want.TranscriptFontSize || p.TranscriptDensity != want.TranscriptDensity {
							return fmt.Errorf("reading preferences changed during width adjustment: %s %v %s", p.TranscriptFont, p.TranscriptFontSize, p.TranscriptDensity)
						}
						if got := p.TranscriptWidth; got != float64(width) {
							return fmt.Errorf("width=%v, want %d", got, width)
						}
						return nil
					})
				}
				for _, width := range []int{560, 1200, 800} {
					app.act("sidebar-settings", "press", "")
					app.act("settings-nav-Appearance", "press", "")
					app.act("conversation-width", "focus", "")
					key, currentWidth := "Home", 560
					if width == 1200 {
						key, currentWidth = "End", 1200
					}
					if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "key", "key": key}}}, nil); err != nil {
						t.Fatal(err)
					}
					waitWidth(currentWidth)
					for currentWidth < width {
						app.act("conversation-width", "increment", "")
						currentWidth += 16
						waitWidth(currentWidth)
					}
					app.act("back-to-conversations", "press", "")
					app.act("sidebar-session:"+sessionID, "press", "")
					app.await("composer follows conversation width", func() error {
						tree, err := app.client.tree()
						if err != nil {
							return err
						}
						attach, err := tree.findKey("attach")
						if err != nil {
							return err
						}
						send, err := tree.findKey("send")
						if err != nil {
							return err
						}
						for _, pane := range tree.Nodes {
							if pane.Label != "Conversation pane" {
								continue
							}
							// Compact attach/send targets sit 9 DIP inside either
							// pill edge. Their geometry also proves both edges move.
							left, right := attach.Bounds.X-9, send.Bounds.X+send.Bounds.Width+9
							want := min(pane.Bounds.Width, float64(width)+32) - 32
							if math.Abs(right-left-want) > 1 ||
								math.Abs((left+right)/2-pane.Bounds.X-pane.Bounds.Width/2) > 1 {
								return fmt.Errorf("width %d: composer edges=%v,%v pane=%+v, want width=%v", width, left, right, pane.Bounds, want)
							}
							return nil
						}
						return fmt.Errorf("conversation pane missing")
					})
					app.capture(fmt.Sprintf("conversation-width-%d", width))
				}
			})
		}
	}
}
