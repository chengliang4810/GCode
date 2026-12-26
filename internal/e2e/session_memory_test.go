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
	"gcode/internal/host"
	"gcode/internal/storage"
)

func TestDesktopLocalLongSessionSwitch(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, host.Options{Storage: store})
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	defer core.Close()
	workspace := t.TempDir()
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
		t.Fatal(err)
	}
	projects, err := core.Snapshot(t.Context())
	if err != nil || len(projects.Projects) != 1 {
		t.Fatalf("project setup: %v", err)
	}
	if err := core.CreateSession(t.Context(), contracts.CreateSession{ProjectID: projects.Projects[0].ID, Name: "History 0"}); err != nil {
		t.Fatal(err)
	}
	parent := snapshot(t, core).Sessions[0].ID
	soak := os.Getenv("GCODE_SESSION_SOAK")
	rich := soak == "markdown" || soak == "extended"
	configureChat(t, core, chatEndpoint(t, func(string) string { return "Stored." }))
	history := strings.Repeat(" historical content", 640)
	if rich {
		history = strings.Repeat("\n\n## Results\n\n- **timing** and `values`\n- [reference](https://example.com)\n", 6)
		history += "\n\n```go\n" + strings.Repeat("fmt.Println(123, \"sample code\")\n", 256) + "```\n"
	}
	for i := range 128 {
		sendTurn(t, core, parent, "local/assistant", fmt.Sprintf("%s-%d%s", parent, i, history))
	}
	for i := 1; i < 4; i++ {
		if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent, Name: fmt.Sprintf("History %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	state := snapshot(t, core)
	if len(state.Sessions) != 4 {
		t.Fatalf("got %d conversations, want 4", len(state.Sessions))
	}
	lastUser := make(map[string]string)
	for _, session := range state.Sessions {
		lastUser[session.ID] = sendTurn(t, core, session.ID, "local/assistant", session.ID+"-128")
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	saved, err := readCommittedSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	for id, last := range lastUser {
		turns, tail := 0, ""
		for _, message := range saved.Messages[id] {
			if message.Role == "user" {
				turns++
				tail = message.ID
			}
		}
		if turns != 129 || tail != last {
			t.Fatalf("session %s restored %d turns, last user %q, want 129 turns ending at %q", id, turns, tail, last)
		}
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
