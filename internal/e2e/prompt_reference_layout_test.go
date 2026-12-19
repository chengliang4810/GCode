//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

// Pixel alignment is asserted by the component test, and these native captures
// cover the mixed Latin/CJK message in both themes and a wrapped paragraph.
func TestDesktopLocalPromptReferenceAlignment(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			installProjectPrompts(t, data)
			core, err := openExecutionCore(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", Name: "Reference alignment"}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			sessionID := snapshot.Sessions[0].ID

			review := (contracts.PromptReference{Kind: "command", ID: "review", Label: "review"}).Markdown()
			docs := (contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}).Markdown()
			source := review + " 请检查 " + docs
			configureChat(t, core, chatEndpoint(t, func(string) string { return "已查看。" }))
			sendTurn(t, core, sessionID, "local/assistant", source)
			sendTurn(t, core, sessionID, "local/assistant", strings.Repeat("中英文 mixed text ", 8)+source)
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "reference-layout", data,
				"--local", "--appearance", appearance, "--language", "zh-CN", "--width", "900", "--height", "600")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sessionID, "press", "")
			app.await("mixed reference labels are visible", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if strings.Contains(node.Label, "review 请检查 文档") {
						return nil
					}
				}
				return fmt.Errorf("mixed reference message is missing")
			})
			app.capture("reference-alignment")
		})
	}
}
