package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestAnnotationHistoryAcrossProtocols(t *testing.T) {
	const answer = "Checked."
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			ctx := t.Context()
			started, release := make(chan struct{}), make(chan struct{})
			requests := make(chan string, 8)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Messages, Input json.RawMessage }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				requests <- string(body.Messages) + string(body.Input)
				if calls.Add(1) == 1 {
					close(started)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				goalResponse(w, protocol, answer, nil, true)
			}))
			t.Cleanup(server.Close)
			home, repo := t.TempDir(), temporaryGitRepository(t)
			core := openStorageTestCore(t, home)
			defer func() { _ = core.Close() }()
			saveModelCheckConfig(t, core, modelCheckConfig(protocol, server.URL))
			if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repo}}); err != nil {
				t.Fatal(err)
			}
			project := waitForProjectFiles(t, core).Projects[0]
			var id string
			send := func(key string, checkout *contracts.CheckoutPlan) {
				t.Helper()
				note := contracts.Annotation{Index: 1, URL: "https://example.org/" + key, Element: "button", Selector: "#target-" + key, Text: "selected-" + key}
				if err := core.SendMessage(ctx, contracts.SendMessage{ProjectID: project.ID, SessionID: id, ModelID: "checks/unselected",
					RequestID: key, Checkout: checkout, Text: "Inspect " + key, Annotations: []contracts.Annotation{note}}); err != nil {
					t.Fatal(err)
				}
			}
			send("checkout", &contracts.CheckoutPlan{Kind: contracts.CheckoutNew, Base: "main"})
			select {
			case <-started:
			case <-time.After(30 * time.Second):
				t.Fatal("checkout request did not start")
			}
			state, err := core.Snapshot(ctx)
			if err != nil || len(state.Sessions) != 1 || state.Sessions[0].CWD == repo {
				t.Fatalf("expected a new worktree session, got %v", err)
			}
			id = state.Sessions[0].ID
			send("follow", nil)
			send("edited", nil)
			send("steer", nil)
			state, err = core.Snapshot(ctx, id)
			if err != nil || len(state.Queue) != 3 {
				t.Fatalf("expected three pending inputs, got %d, %v", len(state.Queue), err)
			}
			if err := core.EditQueuedMessage(ctx, contracts.EditQueuedMessage{SessionID: id, ID: state.Queue[1].ID, ExpectedText: &state.Queue[1].Text, Text: "Inspect edited again"}); err != nil {
				t.Fatal(err)
			}
			if err := core.SteerQueuedMessage(ctx, contracts.SteerQueuedMessage{SessionID: id, RunID: contracts.ActiveRunID(state, id), ID: state.Queue[2].ID}); err != nil {
				t.Fatal(err)
			}
			close(release)
			waitSubagentState(t, core, func(s contracts.Snapshot) bool {
				return len(s.Queue) == 0 && len(s.Runs) == 3 && runsFinished(s)
			}, id)
			send("direct", nil)
			waitIdle(t, core, id)
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			core = openStorageTestCore(t, home)
			state, err = core.Snapshot(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			disk, err := core.journal.Read(state.Sessions[0], core.journal.Records[id])
			if err != nil {
				t.Fatal(err)
			}

			order := []string{"checkout", "steer", "follow", "edited", "direct"}
			messages := state.Messages[id]
			if len(requests) != len(order) || len(disk.History) != 2*len(order) || len(disk.Context) != len(disk.History) || len(messages) != len(disk.History) {
				t.Fatalf("unexpected request/display/history/context sizes: %d/%d/%d/%d", len(requests), len(messages), len(disk.History), len(disk.Context))
			}
			view := requireHistoryNode(t, core, id, messages[len(messages)-1].ID, 2*len(order))
			for i, key := range order {
				body := <-requests
				display, reply := messages[2*i], messages[2*i+1]
				if display.Role != "user" || reply.Role != "assistant" || contracts.MessageText(reply) != answer ||
					view.Nodes[2*i].ID != display.ID || view.Nodes[2*i+1].ID != reply.ID || view.Nodes[2*i+1].ParentID != display.ID {
					t.Errorf("%s lost its request and reply pair in the session tree", key)
				}
				if key == "steer" && (reply.TurnID == "" || reply.TurnID != messages[1].TurnID || reply.ID == messages[1].ID) {
					t.Error("steering must start a distinct reply within the checkout run")
				}
				for name, rows := range map[string][]model.Message{"history": disk.History, "context": disk.Context} {
					row := rows[2*i+1]
					if row.Role != "assistant" || row.ReplyID != reply.ID || row.Text != answer {
						t.Errorf("%s %s lost the link to the displayed reply", key, name)
					}
				}
				text := "Inspect " + key
				if key == "edited" {
					text += " again"
				}
				if len(display.Blocks) != 2 || display.Blocks[0].Text != text || display.Blocks[1].Annotation == nil || display.Blocks[1].Annotation.Text != "selected-"+key {
					t.Errorf("%s did not retain separate text and annotation blocks", key)
				}
				history, execution := disk.History[2*i], disk.Context[2*i]
				if history.SourceText != text || execution.SourceText != text || history.Text != execution.Text ||
					len(history.InputIDs) != 1 || history.InputIDs[0] != display.ID || len(execution.InputIDs) != 1 || execution.InputIDs[0] != display.ID {
					t.Errorf("%s display, history and context no longer reference the same input", key)
				}
				for name, content := range map[string]string{"request": body, "history": history.Text, "context": execution.Text} {
					if strings.Count(content, "selected-"+key) != 1 || strings.Count(content, "#target-"+key) != 1 ||
						strings.Count(content, "https://example.org/"+key) != 1 || strings.Contains(content, "gcode-annotation:") {
						t.Errorf("%s %s must carry exactly one readable selection, selector and URL", key, name)
					}
				}
				if strings.Count(body, "selected-") != i+1 {
					t.Errorf("request %s lost or duplicated earlier annotations", key)
				}
			}
		})
	}
}
