//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

func TestDesktopLocalLongSessionSwitch(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, engine.Options{Storage: store})
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	defer core.Close()
	workspace := t.TempDir()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	projects, err := core.Snapshot(t.Context())
	if err != nil || len(projects.Projects) != 1 {
		t.Fatalf("project setup: %v", err)
	}
	for i := range 4 {
		if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create", ProjectID: projects.Projects[0].ID, Name: fmt.Sprintf("History %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 4 {
		t.Fatalf("session setup: %v", err)
	}

	soak := os.Getenv("GCODE_SESSION_SOAK")
	rich := soak == "markdown" || soak == "extended"
	lastUser := make(map[string]string)
	configureChat(t, core, chatEndpoint(t, func(string) string { return "Stored." }))
	for _, session := range state.Sessions {
		for i := range 129 {
			body := fmt.Sprintf("%s-%d", session.ID, i)
			if i < 128 && rich {
				body += strings.Repeat("\n\n## Results\n\n- **timing** and `values`\n- [reference](https://example.com)\n", 6)
				body += "\n\n```go\n" + strings.Repeat("fmt.Println(123, \"sample code\")\n", 256) + "```\n"
			} else if i < 128 {
				body += strings.Repeat(" historical content", 640)
			}
			lastUser[session.ID] = sendTurn(t, core, session.ID, "local/assistant", body)
		}
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	app := startApp(t, binary, artifacts, "switch", data, "--local")
	defer app.stop()
	app.act("back-to-conversations", "press", "")
	rounds := 2
	idle := 22 * time.Second
	if soak == "extended" {
		rounds, idle = 240, 135*time.Second
	} else if rich {
		rounds = 12
	} else if soak == "1" {
		rounds = 80
	}
	for round := range rounds {
		for _, session := range state.Sessions {
			app.act("sidebar-session:"+session.ID, "press", "")
			app.waitKey("user-message-date:" + lastUser[session.ID])
		}
		t.Logf("pid %d completed round %d", app.cmd.Process.Pid, round+1)
	}
	if rounds > 2 {
		// Leave two full 10-second performance sampling intervals after switching.
		time.Sleep(idle)
	}
}
