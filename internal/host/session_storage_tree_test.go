package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
)

func appendHistoryTurn(t *testing.T, core *Host, session contracts.Session, text, answer string) (string, string) {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.journal.EnsureLoaded(session.ID); err != nil {
		t.Fatal(err)
	}
	core.journal.AppendMessage(contracts.SendMessage{SessionID: session.ID, Text: text}.UserMessage(contracts.NewID("message"), time.Now()))
	visible := core.state.Messages[session.ID]
	input := visible[len(visible)-1].ID
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "user", Text: text, SourceText: text, UserInput: true, InputIDs: []string{input}})
	reply := contracts.NewID("message")
	core.state.Messages[session.ID] = append(visible, contracts.Message{ID: reply, SessionID: session.ID, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{Kind: "text", Text: answer}}})
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "assistant", Text: answer, ReplyID: reply})
	if err := core.persistLocked(session.ID); err != nil {
		t.Fatal(err)
	}
	return input, reply
}

func requireHistoryNode(t *testing.T, core *Host, sessionID, leaf string, total int) tree.View {
	t.Helper()
	view, err := core.SessionTree(t.Context(), sessionID)
	if err != nil || view.SessionID != sessionID || view.LeafID != leaf || len(view.Nodes) != total {
		t.Fatalf("session tree %+v, expected leaf %s and %d nodes, error %v", view, leaf, total, err)
	}
	return view
}

func TestSessionTreeMultipleBranchesSurviveRestart(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "original"}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	first, answer := appendHistoryTurn(t, core, session, "提问", "first answer")
	_, original := appendHistoryTurn(t, core, session, "提问", "original path")
	view := requireHistoryNode(t, core, session.ID, original, 4)
	if view.Nodes[0].ID != first || view.Nodes[0].ParentID != "" || view.Nodes[1].ParentID != first || view.Nodes[2].ParentID != answer {
		t.Fatal("invalid displayed parent IDs", view)
	}
	path := filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal)
	prefix, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, session.ID, answer); err != nil {
		t.Fatal(err)
	}
	requireHistoryNode(t, core, session.ID, answer, 4)
	_, alternate := appendHistoryTurn(t, core, session, "提问", "alternate path")
	view = requireHistoryNode(t, core, session.ID, alternate, 6)
	if view.Nodes[4].ParentID != answer || view.Nodes[5].ParentID != view.Nodes[4].ID {
		t.Fatal("new branch not rooted at the selection", view)
	}
	rows := view.Rows()
	if len(rows) != 6 || rows[0].Depth != 0 || !rows[1].OnPath || !rows[2].Branch || rows[2].OnPath || rows[3].Depth != 1 ||
		rows[3].ID != original || !rows[4].Branch || !rows[4].OnPath || rows[5].ID != alternate || rows[5].Depth != 1 {
		t.Fatal("tree rows do not preserve the selected path and sibling branches", rows)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(after, prefix) || bytes.Count(after, []byte("original path")) != bytes.Count(prefix, []byte("original path")) {
		t.Fatal("history was overwritten or duplicated", err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	requireHistoryNode(t, core, session.ID, alternate, 6)
	if core.journal.Transcripts.Loaded(session.ID) {
		t.Fatal("tree read pinned an evicted body")
	}
	for _, check := range []struct {
		node, text string
		count      int
	}{{original, "original path", 4}, {first, "提问", 1}, {alternate, "alternate path", 4}, {answer, "first answer", 2}, {alternate, "alternate path", 4}} {
		if err := core.SwitchSessionNode(ctx, session.ID, check.node); err != nil {
			t.Fatal(err)
		}
		requireHistoryNode(t, core, session.ID, check.node, 6)
		snap, err := core.Snapshot(ctx, session.ID)
		if err != nil || len(snap.Messages[session.ID]) != check.count || contracts.MessageText(snap.Messages[session.ID][check.count-1]) != check.text {
			t.Fatal("wrong displayed branch", check, err)
		}
		disk, err := core.journal.Read(session, core.journal.Records[session.ID])
		if err != nil || len(disk.History) != check.count || len(disk.Context) != check.count || disk.History[check.count-1].Text != check.text || disk.Context[check.count-1].Text != check.text {
			t.Fatal("wrong model branch", check, err)
		}
	}
	if err := core.SwitchSessionNode(ctx, session.ID, "unknown"); err == nil {
		t.Fatal("unknown node accepted")
	}
	requireHistoryNode(t, core, session.ID, alternate, 6)
}

func TestSessionTreeForkSelectsExactAssistantWithToolAfterRestart(t *testing.T) {
	const first = "检查完成"
	for _, tc := range []struct{ name, final string }{
		{"same", first}, {"substring", "完成"}, {"unrelated", "后续结论"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			type wireMessage struct {
				Role    string
				Content json.RawMessage
				CallID  string `json:"tool_call_id"`
			}
			next := make(chan []wireMessage, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ Messages []wireMessage }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				switch calls.Add(1) {
				case 1:
					w.Header().Set("Content-Type", "text/event-stream")
					sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": first}}}})
					goalResponse(w, model.Chat, "", &model.Call{ID: "inspect", Name: "read", Arguments: `{"path":"proof.txt"}`}, true)
				case 2:
					goalResponse(w, model.Chat, tc.final, nil, true)
				case 3:
					goalResponse(w, model.Chat, first+tc.final, nil, true)
				case 4:
					next <- body.Messages
					goalResponse(w, model.Chat, "continued", nil, true)
				default:
					t.Error("unexpected extra request")
					goalResponse(w, model.Chat, "done", nil, true)
				}
			}))
			t.Cleanup(server.Close)
			ctx, home, project := t.Context(), t.TempDir(), t.TempDir()
			core := openStorageTestCore(t, home)
			defer func() { _ = core.Close() }()
			saveModelCheckConfig(t, core, modelCheckConfig(model.Chat, server.URL))
			if err := os.WriteFile(filepath.Join(project, "proof.txt"), []byte("tool-evidence"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
				t.Fatal(err)
			}
			state := waitForProjectFiles(t, core)
			if err := core.SendMessage(ctx, contracts.SendMessage{ProjectID: state.Projects[0].ID, ModelID: "checks/unselected", Text: "Inspect proof.txt"}); err != nil {
				t.Fatal(err)
			}
			parent := waitIdle(t, core).Sessions[0]
			if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: parent.ID, Text: "later turn"}); err != nil {
				t.Fatal(err)
			}
			waitIdle(t, core, parent.ID)
			if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID, RequestID: "whole-branch"}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(ctx)
			if err != nil || len(state.Sessions) != 2 {
				t.Fatalf("missing branch: %v", err)
			}
			child := state.Sessions[0]
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			core = openStorageTestCore(t, home)
			view, err := core.SessionTree(ctx, child.ID)
			if err != nil || len(view.Nodes) != 4 || view.Nodes[1].Text != first+tc.final ||
				view.Nodes[2].Text != "later turn" || view.Nodes[3].Text != view.Nodes[1].Text || view.Nodes[3].ID == view.Nodes[1].ID {
				t.Fatalf("unexpected fork nodes: %+v, %v", view.Nodes, err)
			}
			selected := view.Nodes[1].ID
			if err := core.SwitchSessionNode(ctx, child.ID, selected); err != nil {
				t.Fatal(err)
			}
			requireHistoryNode(t, core, child.ID, selected, 4)
			disk, err := core.journal.Read(child, core.journal.Records[child.ID])
			if err != nil || len(disk.Messages) != 2 || disk.Messages[1].ID != selected {
				t.Fatalf("wrong display path: %v", err)
			}
			for name, rows := range map[string][]model.Message{"history": disk.History, "context": disk.Context} {
				if len(rows) != 4 || rows[1].ReplyID != selected || rows[1].Text != first || len(rows[1].Calls) != 1 || rows[1].Calls[0].ID != "inspect" ||
					rows[2].CallID != "inspect" || !strings.Contains(rows[2].Text, "tool-evidence") ||
					rows[3].ReplyID != selected || rows[3].Text != tc.final {
					t.Errorf("%s should end at the selected reply's final model round, got %d entries", name, len(rows))
				}
			}
			if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: child.ID, Text: "continue from here"}); err != nil {
				t.Fatal(err)
			}
			waitIdle(t, core, child.ID)
			select {
			case rows := <-next:
				var assistants, tools int
				want := []string{first, tc.final}
				for _, m := range rows {
					switch m.Role {
					case "user":
						if bytes.Contains(m.Content, []byte("later turn")) {
							t.Error("continued past the selected node")
						}
					case "assistant":
						if assistants >= len(want) || !bytes.Contains(m.Content, []byte(want[assistants])) {
							t.Errorf("unexpected assistant content: %s", m.Content)
						}
						assistants++
					case "tool":
						tools++
						if assistants != 1 || m.CallID != "inspect" || !bytes.Contains(m.Content, []byte("tool-evidence")) {
							t.Error("tool result lost its call or contents")
						}
					}
				}
				if assistants != len(want) || tools != 1 {
					t.Fatalf("next request got %d assistants and %d tools", assistants, tools)
				}
			default:
				t.Fatal("continuation never reached provider")
			}
		})
	}
}

func TestSessionTreeFailureIsFeedbackOnly(t *testing.T) {
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "failed request", http.StatusBadRequest)
			return
		}
		goalResponse(w, model.Chat, "recovered", nil, true)
	}))
	ctx := t.Context()
	sendGoal(t, core, "fail once")
	state := waitIdle(t, core)
	parent := state.Sessions[0]
	state, err := core.Snapshot(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	messages := state.Messages[parent.ID]
	failure := messages[len(messages)-1]
	if len(failure.Blocks) == 0 || failure.Blocks[0].Kind != "error" {
		t.Fatal("missing failure feedback")
	}
	if err := core.SwitchSessionNode(ctx, parent.ID, failure.ID); err == nil {
		t.Error("accepted a presentation-only leaf")
	}
	if id, err := core.ForkSessionNode(ctx, tree.Fork{SessionID: parent.ID, NodeID: failure.ID, RequestID: "failure-fork"}); err == nil || id != "" {
		t.Fatal("created a branch from a failure notice")
	}
	view, err := core.SessionTree(ctx, parent.ID)
	if err != nil || len(view.Nodes) != 1 || view.LeafID != messages[0].ID {
		t.Errorf("failed turn should expose only the request: %+v, %v", view, err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: parent.ID, Text: "retry"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, core, parent.ID)
	if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	child := state.Sessions[0]
	directory := core.storage.ConfigDirectory()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	next, err := openTestHost(t, Options{Storage: data})
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	for _, session := range []contracts.Session{parent, child} {
		disk, err := next.journal.Read(session, next.journal.Records[session.ID])
		if err != nil || len(disk.Messages) != len(messages)+2 || disk.Messages[len(messages)-1].Blocks[0].Kind != "error" {
			t.Fatalf("lost failure feedback on restart: %v", err)
		}
		view := requireHistoryNode(t, next, session.ID, disk.Messages[len(messages)+1].ID, 3)
		if view.Nodes[1].Text != "retry" || view.Nodes[1].ParentID != view.Nodes[0].ID || view.Nodes[2].ParentID != view.Nodes[1].ID {
			t.Fatalf("incorrect selectable path: %+v", view)
		}
		for i, node := range view.Nodes {
			if err := next.SwitchSessionNode(ctx, session.ID, node.ID); err != nil {
				t.Fatalf("cannot select %q: %v", node.Text, err)
			}
			selected, err := next.journal.Read(session, next.journal.Records[session.ID])
			if err != nil || len(selected.History) != i+1 || len(selected.Context) != i+1 || selected.Messages[len(selected.Messages)-1].ID != node.ID {
				t.Fatalf("wrong prefix at %q: history=%d context=%d err=%v", node.Text, len(selected.History), len(selected.Context), err)
			}
		}
	}
}

func TestSessionTreeReplyBecomesSelectableAtExecutionCommit(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	_, previous := appendHistoryTurn(t, core, session, "start", "first")
	release := pinSessionView(t, core, session.ID)
	defer release()
	reply := contracts.Message{ID: contracts.NewID("message"), SessionID: session.ID, Role: "assistant", Blocks: []contracts.Block{{Kind: "text", Text: "next"}}}
	core.mu.Lock()
	core.state.Messages[session.ID] = append(core.state.Messages[session.ID], reply)
	err := core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	requireHistoryNode(t, core, session.ID, previous, 2)
	core.mu.Lock()
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "assistant", ReplyID: reply.ID, Text: "next"})
	core.mu.Unlock()
	_, final := appendHistoryTurn(t, core, session, "continue", "last")
	requireHistoryNode(t, core, session.ID, final, 5)
	if err := core.SwitchSessionNode(ctx, session.ID, reply.ID); err != nil {
		t.Fatal(err)
	}
	disk, err := core.journal.Read(session, core.journal.Records[session.ID])
	if err != nil || len(disk.Messages) != 3 || len(disk.History) != 3 || len(disk.Context) != 3 || disk.History[2].ReplyID != reply.ID {
		t.Fatalf("reply was not bound to its own execution: %v", err)
	}
}

func TestSessionTreeUserNodeRetainsSummaryAndExcludesLaterExecution(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	_, earlier := appendHistoryTurn(t, core, session, "initial request", "earlier answer")
	release := pinSessionView(t, core, session.ID)
	defer release()
	core.mu.Lock()
	core.journal.Transcripts[session.ID].Context = []model.Message{{Role: "user", Summary: true, Text: "compressed initial exchange"}}
	core.journal.AppendMessage(contracts.SendMessage{SessionID: session.ID, Text: "next request"}.UserMessage(contracts.NewID("message"), time.Now()))
	request := core.state.Messages[session.ID][2].ID
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "user", Text: "next request", SourceText: "next request", UserInput: true, InputIDs: []string{request}})
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "assistant", Text: "hidden subsequent action"})
	err := core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, session.ID, earlier); err != nil {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, session.ID, request); err != nil {
		t.Fatal(err)
	}
	disk, err := core.journal.Read(session, core.journal.Records[session.ID])
	if err != nil {
		t.Fatal(err)
	}
	if len(disk.Messages) != 3 || len(disk.History) != 3 || len(disk.Context) != 2 || !disk.Context[0].Summary ||
		disk.Context[1].Text != "next request" || disk.History[2].Text != "next request" {
		t.Fatalf("selected context includes later execution or lost the summary: %+v, %+v", disk.History, disk.Context)
	}
}

func TestSessionTreeNavigationRollbackAndBusyState(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	input, current := appendHistoryTurn(t, core, session, "ask", "answer")
	release := pinSessionView(t, core, session.ID)
	defer release()
	core.mu.Lock()
	core.state.Queue = append(core.state.Queue, contracts.QueuedMessage{ID: "queued", SessionID: session.ID, Text: "next"})
	core.mu.Unlock()
	if err := core.SwitchSessionNode(ctx, session.ID, input); err == nil {
		t.Fatal("pending inputs were moved to another branch")
	}
	core.mu.Lock()
	core.state.Queue = nil
	core.mu.Unlock()
	index := filepath.Join(core.storage.ConfigDirectory(), "index.json")
	if err := os.Rename(index, index+".hold"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(index, 0700); err != nil {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, session.ID, input); err == nil {
		t.Fatal("blocked index accepted navigation")
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(index+".hold", index); err != nil {
		t.Fatal(err)
	}
	requireHistoryNode(t, core, session.ID, current, 2)
	if len(core.journal.Transcripts[session.ID].History) != 2 || len(core.journal.Transcripts[session.ID].Context) != 2 || len(core.state.Messages[session.ID]) != 2 {
		t.Fatal("rejected navigation changed the live conversation")
	}
	if err := core.SwitchSessionNode(ctx, session.ID, input); err != nil {
		t.Fatal(err)
	}
	requireHistoryNode(t, core, session.ID, input, 2)
}

func TestSessionTreeSharedForkMetadataAndHiddenHistory(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	_, first := appendHistoryTurn(t, core, parent, "one", "previous")
	_, last := appendHistoryTurn(t, core, parent, "two", "latest")
	for _, kind := range []contracts.ForkSessionAction{contracts.ForkBranch, contracts.ForkSideChat} {
		if err := core.ForkSession(ctx, contracts.ForkSession{Action: kind, SessionID: parent.ID}); err != nil {
			t.Fatal(err)
		}
		child := core.state.Sessions[0]
		doc, _, err := core.journal.ReadJournal(child, core.journal.Records[child.ID])
		if err != nil || doc.Header.ParentSession != parent.ID || doc.Header.ParentEntry != last {
			t.Fatal("fork lost origin", kind, err)
		}
		disk, _, err := sessionstore.RestoreJournal(doc, doc.Head())
		if err != nil || len(disk.History) != 4 || disk.History[3].Text != "latest" {
			t.Fatal("fork lost its execution context", kind, err)
		}
		if child.SideChat {
			requireHistoryNode(t, core, child.ID, "", 0)
			if len(disk.Messages) != 0 || slices.ContainsFunc(disk.History, func(m model.Message) bool { return m.UserInput || len(m.InputIDs) > 0 || m.ReplyID != "" }) {
				t.Fatal("parent requests leaked into the side chat")
			}
			continue
		}
		if len(disk.Messages) != 4 || disk.Messages[1].ID == first || !slices.Equal(disk.History[0].InputIDs, []string{disk.Messages[0].ID}) {
			t.Fatal("fork reused parent message identities")
		}
		if err := core.SwitchSessionNode(ctx, child.ID, disk.Messages[0].ID); err != nil {
			t.Fatal(err)
		}
		requireHistoryNode(t, core, child.ID, disk.Messages[0].ID, 4)
		requireHistoryNode(t, core, parent.ID, last, 4)
	}
}

func TestSessionTreeInactiveBranchResourcesRetainedUntilFinalDeletion(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	ctx := t.Context()
	item := importCleanupAttachment(t, core)
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	parent := core.state.Sessions[0]
	_, branchPoint := appendHistoryTurn(t, core, parent, "text", "before files")
	long := strings.Repeat("output\n", 16000)
	output, err := core.journal.StoreOutput(ctx, parent, long)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("historical image")
	core.mu.Lock()
	core.journal.AppendMessage(contracts.SendMessage{SessionID: parent.ID, Text: "see files"}.UserMessage(contracts.NewID("message"), time.Now()))
	messages := core.state.Messages[parent.ID]
	message := &messages[len(messages)-1]
	message.Blocks = append(message.Blocks, contracts.Block{Kind: "attachment", Attachment: &item})
	selected := message.ID
	core.journal.Transcripts[parent.ID].Append(model.Message{Role: "user", UserInput: true, Text: "see files", InputIDs: []string{selected}, Images: []model.Image{imageFixture(raw)}, OutputFile: output})
	err = core.persistLocked(parent.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	child := core.state.Sessions[0]
	childView, err := core.SessionTree(ctx, child.ID)
	if err != nil || len(childView.Nodes) != 3 {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, child.ID, childView.Nodes[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := core.SwitchSessionNode(ctx, parent.ID, branchPoint); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if err := core.ReleaseAttachment(ctx, contracts.ReleaseAttachment{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: parent.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	requireStoredBytes(t, core.storage.Directory(), raw)
	if _, err := core.ReadResource(ctx, item.AssetRef); err != nil {
		t.Fatal("attachment referenced by an inactive path was removed", err)
	}
	if data, err := os.ReadFile(output); err != nil || string(data) != long {
		t.Fatal("hidden output was removed", err)
	}
	if err := core.SwitchSessionNode(ctx, child.ID, childView.Nodes[2].ID); err != nil {
		t.Fatal(err)
	}
	disk, err := core.journal.Read(child, core.journal.Records[child.ID])
	if err != nil || len(disk.History) != 3 || disk.History[2].OutputFile != output {
		t.Fatal("reactivated branch did not restore files", err)
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: child.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	for _, path := range []string{output, filepath.Join(core.storage.Directory(), "uploads", item.ID), imageObjectPath(core.storage.Directory(), raw)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("final owner left files behind", path, err)
		}
	}
}

func TestSessionTreeForkFailureAndConcurrentReplay(t *testing.T) {
	home := t.TempDir()
	core := openRetentionHost(t, home)
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "Parent"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	parent := state.Sessions[0]
	first, reply := appendHistoryTurn(t, core, parent, "source", "answer")
	request := tree.Fork{SessionID: parent.ID, NodeID: reply, RequestID: "history-retry", Title: "Copy"}
	t.Run("failed index commit", func(t *testing.T) {
		blockProjectIndex(t, core)
		if id, err := core.ForkSessionNode(ctx, request); err == nil || id != "" {
			t.Fatalf("uncommitted fork returned %q, %v", id, err)
		}
	})
	bad := request
	bad.NodeID = "absent"
	if id, err := core.ForkSessionNode(ctx, bad); err == nil || id != "" {
		t.Fatalf("unknown node accepted: %q (%v)", id, err)
	}
	dirs, err := os.ReadDir(filepath.Join(core.storage.Directory(), "sessions"))
	if err != nil || len(dirs) != 1 || dirs[0].Name() != parent.ID {
		t.Fatalf("failed forks on disk: %+v (%v)", dirs, err)
	}
	type result struct {
		id  string
		err error
	}
	replies := make(chan result, 4)
	for range cap(replies) {
		go func() { id, err := core.ForkSessionNode(ctx, request); replies <- result{id, err} }()
	}
	child := ""
	for range cap(replies) {
		r := <-replies
		if r.err != nil || r.id == "" || child != "" && child != r.id {
			t.Fatalf("unexpected replay %q (%v), earlier ID %q", r.id, r.err, child)
		}
		child = r.id
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openRetentionHost(t, home)
	if id, err := reopened.ForkSessionNode(ctx, request); err != nil || id != child {
		t.Fatalf("restarted replay: %q, %v", id, err)
	}
	bad.NodeID = first
	if id, err := reopened.ForkSessionNode(ctx, bad); err == nil || id != "" {
		t.Fatalf("accepted a different node on replay: %q, %v", id, err)
	}
	snapshot, err := reopened.Snapshot(ctx, child)
	if err != nil || len(snapshot.Sessions) != 2 || len(snapshot.Messages[child]) != 2 {
		t.Fatalf("fork count or transcript changed on replay: %d, %d (%v)", len(snapshot.Sessions), len(snapshot.Messages[child]), err)
	}
}
