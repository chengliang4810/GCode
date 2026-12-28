//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/processutil"
	"gcode/internal/storage"
)

// This uses a real desktop and core, a temporary Git repository and a local
// HTTP model fixture. It never uses an external provider or the user's data.
func TestDesktopLocalNamingAndWorktree(t *testing.T) {
	binary, artifacts := testPaths(t)
	repository := filepath.Join(artifacts, "repository")
	if err := os.MkdirAll(repository, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", repository}, args...)...)
		processutil.HideConsole(command)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("temporary git repository: %v: %s", err, output)
		}
	}
	git("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repository, "README.md"), []byte("Native worktree test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "--", "README.md")
	git("-c", "user.name=GCode test", "-c", "user.email=gcode-test@example.invalid", "commit", "-m", "Initial fixture")

	var namingRequests, chatRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		text := "The checkout is ready.\n\n$$\\frac{a}{b}+\\sqrt{x^2+y^2}$$"
		if strings.Contains(string(body), "Create a concise conversation title") {
			namingRequests.Add(1)
			text = "Native worktree conversation"
		} else {
			chatRequests.Add(1)
		}
		payload, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{
				"delta": map[string]any{"content": text}, "finish_reason": "stop",
			}},
		})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", payload)
	}))
	defer server.Close()

	data := filepath.Join(artifacts, "data")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	ctx := context.Background()
	config := model.Provider{
		ID: "native-test", Name: "Native local HTTP fixture", Protocol: model.Chat,
		BaseURL: server.URL, Models: []model.Model{{ID: "test-model", MaxOutput: 512}},
	}
	for _, command := range []contracts.Operation{
		contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}},
		contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repository}},
	} {
		if err := command.Apply(ctx, core); err != nil {
			_ = core.Close()
			t.Fatal(err)
		}
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	if len(snapshot.Projects) != 1 {
		_ = core.Close()
		t.Fatalf("fixture has %d projects, want one", len(snapshot.Projects))
	}
	settings := snapshot.Settings
	if settings.General.ThreadNamingModel != "current-model" {
		t.Fatalf("fresh desktop does not default to current-model naming: %q", settings.General.ThreadNamingModel)
	}
	worktrees := filepath.Join(data, "worktrees", filepath.Base(repository))
	// Test delivery separately through injected sinks; avoid OS notifications
	// or sounds from this real-window fixture.
	settings.Notifications = contracts.NotificationSettings{}
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}

	app := startApp(t, binary, artifacts, "conversation", data, "--local")
	app.act("auto-archive-choice", "press", "")
	app.act("auto-archive-7d", "press", "")
	app.act("auto-delete-choice", "press", "")
	app.act("auto-delete-custom", "press", "")
	app.act("auto-delete-days", "setValue", "19")
	app.act("auto-delete-save", "press", "")
	app.act("settings-nav-Worktrees", "press", "")
	app.act("worktree-cleanup-choice", "press", "")
	app.act("worktree-cleanup-14d", "press", "")
	app.await("independent retention settings committed", func() error {
		settings, err := readSavedSettings(data)
		if err != nil {
			return err
		}
		g := settings.General
		if g.AutoArchiveAfter != "7d" || g.AutoDeleteAfter != "19d" || g.WorktreeCleanupAfter != "14d" {
			return fmt.Errorf("retention = %q %q %q", g.AutoArchiveAfter, g.AutoDeleteAfter, g.WorktreeCleanupAfter)
		}
		return nil
	})
	app.act("worktree-new", "press", "")
	app.act("worktree-confirm-create", "press", "")
	var linked contracts.Worktree
	app.await("managed worktree committed", func() error {
		snapshot, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		for _, project := range snapshot.Projects {
			for _, tree := range project.Worktrees {
				if tree.StorageRootID != "" && tree.BaseRef == "main" {
					linked = tree
					_, err := os.Stat(filepath.Join(tree.Path, "README.md"))
					return err
				}
			}
		}
		return fmt.Errorf("managed worktree missing")
	})
	key := "worktree-" + linked.ID
	app.waitKey(key + "-details")
	app.act("settings-nav-General", "press", "")
	app.waitKey("auto-archive-choice")
	app.act("settings-nav-Worktrees", "press", "")
	app.waitKey("worktree-project")
	tree, err := app.client.tree()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range tree.Nodes {
		if node.Label == linked.Branch {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("reopening worktrees did not immediately show the linked branch")
	}
	app.capture("reopened-worktrees")
	app.waitKey(key + "-details")
	app.capture("managed-worktrees")
	app.act(key+"-remove", "press", "")
	app.waitKey("worktree-confirm-remove")
	app.capture("managed-remove")
	app.act("worktree-confirm-remove", "press", "")
	app.await("managed worktree removed", func() error {
		if _, err := os.Stat(linked.Path); !os.IsNotExist(err) {
			return fmt.Errorf("managed path still exists")
		}
		snapshot, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		for _, project := range snapshot.Projects {
			for _, tree := range project.Worktrees {
				if tree.ID == linked.ID {
					return fmt.Errorf("the worktree record remains")
				}
			}
		}
		return nil
	})
	git("show-ref", "--verify", "--quiet", "refs/heads/"+linked.Branch)

	app.act("back-to-conversations", "press", "")
	app.act("composer-project-picker", "press", "")
	app.act("composer-project-option:"+snapshot.Projects[0].ID, "press", "")
	app.act("composer-new-worktree", "press", "")
	app.act("input", "setValue", "Prepare this conversation in its own checkout")
	app.act("send", "press", "")

	var accepted contracts.Session
	app.await("named conversation accepted in a real data-root worktree", func() error {
		payload, err := os.ReadFile(filepath.Join(data, "index.json"))
		if err != nil {
			return err
		}
		var disk struct {
			Snapshot contracts.Snapshot `json:"snapshot"`
		}
		if err := json.Unmarshal(payload, &disk); err != nil {
			return err
		}
		for _, session := range disk.Snapshot.Sessions {
			if session.Title != "Native worktree conv" {
				continue
			}
			relative, err := filepath.Rel(worktrees, session.CWD)
			if err != nil || relative == "." || !filepath.IsLocal(relative) || filepath.Dir(session.CWD) != worktrees || session.WorktreeID == "" {
				return fmt.Errorf("accepted cwd %q is not a new worktree inside %q", session.CWD, worktrees)
			}
			if session.Status != contracts.Idle || session.LastOutcome != "completed" {
				return fmt.Errorf("conversation is not complete: %s %s", session.Status, session.LastOutcome)
			}
			accepted = session
			return nil
		}
		return fmt.Errorf("generated title not persisted")
	})
	app.waitKey("sidebar-session:" + accepted.ID)
	app.capture("named-worktree-with-math")
	app.stop()
	if namingRequests.Load() != 1 || chatRequests.Load() != 1 {
		t.Fatalf("model requests: naming=%d chat=%d, want one each", namingRequests.Load(), chatRequests.Load())
	}
	command := exec.Command("git", "-C", accepted.CWD, "rev-parse", "--show-toplevel")
	processutil.HideConsole(command)
	if output, err := command.CombinedOutput(); err != nil ||
		!strings.EqualFold(filepath.Clean(strings.TrimSpace(string(output))), filepath.Clean(accepted.CWD)) {
		t.Fatalf("created checkout is not registered with Git: %s, %v", output, err)
	}
	git("worktree", "remove", accepted.CWD)
	git("branch", "-D", accepted.Branch)
	if err := os.MkdirAll(filepath.Join(accepted.CWD, "output"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(accepted.CWD, "output", "retained.txt"), []byte("retained evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	git("switch", "-c", "project-next-task")
	resumed := startApp(t, binary, artifacts, "removed-worktree", data, "--local")
	resumed.act("back-to-conversations", "press", "")
	resumed.act("sidebar-session:"+accepted.ID, "press", "")
	resumed.await("removed worktree marker before a new task", func() error {
		tree, err := resumed.client.tree()
		if err != nil {
			return err
		}
		payload, err := json.Marshal(tree)
		if err != nil {
			return err
		}
		if !strings.Contains(string(payload), "Worktree removed") && !strings.Contains(string(payload), "工作树已移除") {
			return fmt.Errorf("removed worktree is not marked")
		}
		return nil
	})
	resumed.capture("removed-worktree-history")
	resumed.act("input", "setValue", "Continue in the project checkout")
	resumed.act("send", "press", "")
	resumed.await("next task persisted in project checkout", func() error {
		payload, err := os.ReadFile(filepath.Join(data, "index.json"))
		if err != nil {
			return err
		}
		var disk struct {
			Snapshot contracts.Snapshot `json:"snapshot"`
		}
		if err := json.Unmarshal(payload, &disk); err != nil {
			return err
		}
		for _, session := range disk.Snapshot.Sessions {
			if session.ID == accepted.ID && session.CWD == repository && session.Branch == "project-next-task" && session.WorktreeID == "" && !session.WorktreeMissing && session.Status == contracts.Idle {
				return nil
			}
		}
		return fmt.Errorf("next task has not completed in project checkout")
	})
	resumed.await("removed worktree marker cleared", func() error {
		tree, err := resumed.client.tree()
		if err != nil {
			return err
		}
		payload, err := json.Marshal(tree)
		if err != nil {
			return err
		}
		if strings.Contains(string(payload), "Worktree removed") || strings.Contains(string(payload), "工作树已移除") || !strings.Contains(string(payload), "project-next-task") {
			return fmt.Errorf("checkout labels have not updated")
		}
		return nil
	})
	resumed.capture("returned-to-project-checkout")
	resumed.stop()
}
