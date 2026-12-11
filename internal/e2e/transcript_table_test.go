//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

func TestDesktopLocalMarkdownTables(t *testing.T) {
	for _, scene := range []struct {
		appearance, language string
		width, height        int
	}{
		{"light", "en", 900, 600}, {"dark", "zh-CN", 1320, 880},
	} {
		t.Run(scene.appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create", Name: "Native Markdown tables"}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := core.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			sessionID := snapshot.Sessions[0].ID
			settings := snapshot.Settings
			settings.Appearance.ReduceMotion = true
			if err := core.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			source := "A table with Chinese text and inline formatting.\n\n| 支柱 | 当前状态 |\n|---|---|\n| 修订感知 | `internal/storage/store.go` 已有 **revision + CAS** |\n| 事件日志 | [说明](https://example.com/docs) 与 `Runtime.Events()` 可读回 |\n\n"
			source += "| Column 1 | Column 2 | Column 3 | Column 4 | Column 5 | Column 6 |\n|---|---|---|---|---|---|\n"
			for i := range 40 {
				source += fmt.Sprintf("| row %d long-value-abcdefghijklmnopqrstuvwxyz | second long-value-abcdefghijklmnopqrstuvwxyz | third | fourth | fifth | final long-value-abcdefghijklmnopqrstuvwxyz |\n", i)
			}
			editFixtureConversation(t, data, sessionID, func(_ *contracts.Session, messages *[]contracts.Message) {
				*messages = []contracts.Message{{ID: "native-table-message", SessionID: sessionID, Role: "assistant",
					Blocks: []contracts.Block{{ID: "native-table-block", Kind: "text", Text: source}}}}
			})
			app := startApp(t, binary, artifacts, "tables", data, "--local", "--appearance", scene.appearance, "--language", scene.language,
				"--width", fmt.Sprint(scene.width), "--height", fmt.Sprint(scene.height))
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			var tables []string
			app.await("both Markdown tables are present in the transcript", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				tables = tableActionKeys(tree, "markdown-table:")
				if len(tables) != 2 {
					return fmt.Errorf("table groups=%v, want two", tables)
				}
				return nil
			})
			scrollTableToolbarIntoView(app, tables[0])
			app.capture("inline-table-before-focus")
			firstID := focusTableActions(app, tables[0])
			app.capture("inline-table-keyboard-actions")
			tabToTablePreview(app, firstID)
			for _, target := range []string{"table-export:" + firstID, "table-add:" + firstID, tables[0]} {
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "key", "key": "Shift+Tab"}}}, nil); err != nil {
					t.Fatal(err)
				}
				app.await("reverse focus to "+target, func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					node, err := tree.findKey(target)
					if err != nil || tree.Focus != node.ID {
						return fmt.Errorf("focus %q, expected %s: %v", tree.Focus, target, err)
					}
					return nil
				})
			}
			tabToTablePreview(app, firstID)
			if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "key", "key": "Enter"}}}, nil); err != nil {
				t.Fatal(err)
			}
			app.waitKey("table-preview-close:" + firstID)
			app.capture("table-preview")
			app.act("table-preview-close:"+firstID, "press", "")

			scrollTableToolbarIntoView(app, tables[1])
			secondID := focusTableActions(app, tables[1])
			app.await("wide table scrollbar stays above the composer", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				bar, err := tree.findKey("table-horizontal-scroll:" + secondID)
				if err != nil {
					return err
				}
				input, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if bar.Bounds.Y+bar.Bounds.Height > input.Bounds.Y-4 {
					return fmt.Errorf("scrollbar overlaps input: bar=%+v input=%+v", bar.Bounds, input.Bounds)
				}
				return nil
			})
			app.act("table-horizontal-scroll:"+secondID, "increment", "")
			app.capture("wide-table-scroll")
			tree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tree.findKey("table-expand-width:" + secondID); err == nil {
				before := app.waitKey("table-frame:" + secondID)
				app.act("table-expand-width:"+secondID, "press", "")
				app.await("wide table borrows available conversation width", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					frame, err := tree.findKey("table-frame:" + secondID)
					if err != nil {
						return err
					}
					if frame.Bounds.Width <= before.Bounds.Width+16 || frame.Bounds.X < 0 || frame.Bounds.X+frame.Bounds.Width > float64(scene.width)+1 {
						return fmt.Errorf("invalid expanded frame: before=%+v after=%+v", before.Bounds, frame.Bounds)
					}
					bar, err := tree.findKey("table-horizontal-scroll:" + secondID)
					if err != nil {
						return err
					}
					if math.Abs(bar.Bounds.X-frame.Bounds.X) > 1 || bar.Bounds.X+bar.Bounds.Width > float64(scene.width)+1 {
						return fmt.Errorf("expanded scrollbar escaped its table: bar=%+v frame=%+v", bar.Bounds, frame.Bounds)
					}
					return nil
				})
				app.capture("expanded-width")
			}
			secondID = focusTableActions(app, tables[1])
			app.act("table-preview:"+secondID, "press", "")
			header := app.waitKey("table-preview-header:" + secondID)
			content := app.waitKey("table-preview-content:" + secondID)
			if err := app.client.call("input", map[string]any{"events": []map[string]any{{
				"type": "wheel", "x": content.Bounds.X + content.Bounds.Width/2, "y": content.Bounds.Y + content.Bounds.Height/2, "dy": 250, "precise": true,
			}}}, nil); err != nil {
				t.Fatal(err)
			}
			app.await("preview keeps its header fixed while body scrolls", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				after, err := tree.findKey("table-preview-header:" + secondID)
				if err != nil {
					return err
				}
				if math.Abs(after.Bounds.Y-header.Bounds.Y) > 1 {
					return fmt.Errorf("header moved")
				}
				return nil
			})
			app.capture("wide-table-preview")
			app.act("table-preview-close:"+secondID, "press", "")
		})
	}
}

func TestDesktopLocalCollapsedUserTableScrollbar(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", Name: "Collapsed user table"}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			sessionID := snapshot.Sessions[0].ID
			settings := snapshot.Settings
			settings.Appearance.ReduceMotion = true
			if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			source := "| Column 1 | Column 2 | Column 3 | Column 4 | Column 5 |\n|---|---|---|---|---|\n"
			source += strings.Repeat("| long-cell-abcdefghijklmnopqrstuvwxyz | first | second | third | long-cell-abcdefghijklmnopqrstuvwxyz |\n", 40)
			editFixtureConversation(t, data, sessionID, func(_ *contracts.Session, messages *[]contracts.Message) {
				*messages = []contracts.Message{
					{ID: "folded-table", SessionID: sessionID, Role: "user",
						Blocks: []contracts.Block{{ID: "user-table", Kind: "text", Text: source}}},
					{ID: "continue", SessionID: sessionID, Role: "user",
						Blocks: []contracts.Block{{ID: "continue-text", Kind: "text", Text: "继续呢"}}},
				}
			})
			app := startApp(t, binary, artifacts, "collapsed-user-table", data,
				"--local", "--appearance", appearance, "--language", "en", "--width", "900", "--height", "600")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			app.await("folded user table stays inside its bubble", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				input, err := tree.findKey("input")
				if err != nil {
					return err
				}
				folded := false
				for _, node := range tree.Nodes {
					folded = folded || node.Label == "Expand message"
					var key string
					_ = json.Unmarshal(node.Key, &key)
					if strings.HasPrefix(key, "table-expand-width:") {
						return fmt.Errorf("user table can expand outside its bubble")
					}
					if strings.HasPrefix(key, "table-horizontal-scroll:") &&
						node.Bounds.Y < input.Bounds.Y && node.Bounds.Y+node.Bounds.Height > input.Bounds.Y-60 {
						return fmt.Errorf("user table scrollbar escaped above input: %+v", node.Bounds)
					}
				}
				if !folded {
					return fmt.Errorf("folded user message is not visible")
				}
				return nil
			})
			app.capture("folded-user-table")
		})
	}
}

func tableActionKeys(tree accessTree, prefix string) []string {
	var keys []string
	for _, node := range tree.Nodes {
		var key string
		if json.Unmarshal(node.Key, &key) == nil && strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	return keys
}

func focusTableActions(app *nativeApp, key string) string {
	app.t.Helper()
	app.act(key, "focus", "")
	var id string
	app.await("table frame for "+key, func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		root, err := tree.findKey(key)
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			var frameKey string
			if node.Parent != root.ID || json.Unmarshal(node.Key, &frameKey) != nil {
				continue
			}
			if suffix, ok := strings.CutPrefix(frameKey, "table-frame:"); ok {
				id = suffix
				return nil
			}
		}
		return fmt.Errorf("table %s has no frame", key)
	})
	for _, action := range []string{"table-add:", "table-export:", "table-preview:"} {
		app.waitKey(action + id)
	}
	return id
}

func tabToTablePreview(app *nativeApp, id string) {
	app.t.Helper()
	var focusTrace []string
	const maxTabs = 3
	for step := 0; step <= maxTabs; step++ {
		tree, err := app.client.tree()
		if err != nil {
			app.t.Fatal(err)
		}
		for _, node := range tree.Nodes {
			if node.ID == tree.Focus {
				focusTrace = append(focusTrace, string(node.Key))
				break
			}
		}
		preview, err := tree.findKey("table-preview:" + id)
		if err == nil && tree.Focus == preview.ID {
			return
		}
		if step == maxTabs {
			break
		}
		if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "key", "key": "Tab"}}}, nil); err != nil {
			app.t.Fatal(err)
		}
		previousFocus := tree.Focus
		app.await("Tab moves focus from "+previousFocus, func() error {
			current, err := app.client.tree()
			if err != nil {
				return err
			}
			if current.Focus == "" || current.Focus == previousFocus {
				return fmt.Errorf("focus still at %q", current.Focus)
			}
			return nil
		})
	}
	app.t.Fatalf("Tab could not reach the table preview action from its table (focus order: %q)", focusTrace)
}

func scrollTableToolbarIntoView(app *nativeApp, key string) {
	app.t.Helper()
	app.await("table header is in the visible conversation", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		node, err := tree.findKey(key)
		if err != nil {
			return err
		}
		viewport, err := tree.findKey("chat-transcript-list")
		if err != nil {
			return err
		}
		if node.Bounds.Y >= viewport.Bounds.Y && node.Bounds.Y+36 <= viewport.Bounds.Y+viewport.Bounds.Height-8 {
			return nil
		}
		if err := app.client.call("input", map[string]any{"events": []map[string]any{{
			"type": "wheel", "x": viewport.Bounds.X + viewport.Bounds.Width - 10, "y": viewport.Bounds.Y + 20,
			"dy": node.Bounds.Y - viewport.Bounds.Y - 36, "precise": true,
		}}}, nil); err != nil {
			return err
		}
		return fmt.Errorf("scrolling table toolbar into view")
	})
}
