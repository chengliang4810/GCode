package engine

import (
	"bytes"
	"errors"
	sessionstore "gcode/internal/session/store"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
)

func appendHistoryTurn(t *testing.T, core *Engine, session contracts.Session, text, answer string) (string, string) {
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
	core.journal.Transcripts[session.ID].Append(model.Message{Role: "assistant", Text: answer})
	if err := core.persistLocked(session.ID); err != nil {
		t.Fatal(err)
	}
	return input, reply
}

func requireHistoryNode(t *testing.T, core *Engine, sessionID, leaf string, total int) tree.View {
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
	index := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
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
			if len(disk.Messages) != 0 || slices.ContainsFunc(disk.History, func(m model.Message) bool { return m.UserInput || len(m.InputIDs) > 0 }) {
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
