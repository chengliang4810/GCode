package engine

import (
	"fmt"
	"gcode/internal/model"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func importCleanupAttachment(t *testing.T, core *Engine) contracts.Attachment {
	t.Helper()
	source := filepath.Join(t.TempDir(), "draft.txt")
	if err := os.WriteFile(source, []byte("draft data"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{Paths: []string{source}})
	if err != nil {
		t.Fatal(err)
	}
	return items[0]
}

func TestAttachmentReleaseCollectsOnlyUnreferencedImport(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	item := importCleanupAttachment(t, core)
	path := filepath.Join(core.storage.Directory(), "uploads", item.ID)
	if err := core.ReleaseAttachment(t.Context(), contracts.ReleaseAttachment{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("discarded import retained: %v", err)
	}
	if len(core.state.Attachments) != 0 {
		t.Fatal("discarded import retained in catalog")
	}
}

func TestAttachmentReleaseRetainsUnloadedHistoryUntilConversationDeletion(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	item := importCleanupAttachment(t, core)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	core.mu.Lock()
	if err := core.journal.EnsureLoaded(session.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.state.Messages[session.ID] = []contracts.Message{{ID: "message", SessionID: session.ID, Role: "user", Blocks: []contracts.Block{{Kind: "attachment", Attachment: &item}}}}
	err := core.persistLocked(session.ID)
	core.evictSessionLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ReleaseAttachment(t.Context(), contracts.ReleaseAttachment{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ReadResource(t.Context(), item.AssetRef); err != nil {
		t.Fatalf("unloaded historical attachment was removed: %v", err)
	}
	if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkBranch, SessionID: session.ID, Name: "attachment fork"}); err != nil {
		t.Fatal(err)
	}
	fork := core.state.Sessions[0]
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := core.ReadResource(t.Context(), item.AssetRef); err != nil {
		t.Fatal("source deletion removed a fork's attachment", err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: fork.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if len(core.state.Attachments) != 0 {
		t.Fatal("last conversation deletion retained unused attachment")
	}
	if _, err := os.Stat(filepath.Join(core.storage.Directory(), "uploads", item.ID)); !os.IsNotExist(err) {
		t.Fatalf("deleted attachment file retained: %v", err)
	}
}

func TestAttachmentReleaseRespectsUnsavedReferences(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	one, two, three, four := importCleanupAttachment(t, core), importCleanupAttachment(t, core), importCleanupAttachment(t, core), importCleanupAttachment(t, core)
	core.mu.Lock()
	id := core.state.Sessions[0].ID
	if err := core.journal.EnsureLoaded(id); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.state.Queue = append(core.state.Queue, contracts.QueuedMessage{ID: "next", SessionID: id, Attachments: []contracts.Attachment{one}})
	core.journal.AppendMessage(contracts.SendMessage{SessionID: id, Text: "look", Attachments: []contracts.Attachment{two}}.UserMessage(contracts.NewID("message"), time.Now()))
	core.journal.Transcripts[id].Append(model.Message{Role: "assistant", Calls: []model.Call{{Name: "read", Arguments: fmt.Sprintf("{\"path\":%q}", three.AssetRef)}}})
	core.journal.Transcripts[id].Context = append(core.journal.Transcripts[id].Context, model.Message{Role: "user", Text: "Uploaded " + four.AssetRef})
	core.journal.MarkDirty(id)
	core.mu.Unlock()
	for _, item := range []contracts.Attachment{one, two, three, four} {
		if err := core.ReleaseAttachment(ctx, contracts.ReleaseAttachment{ID: item.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := core.ReadResource(ctx, item.AssetRef); err != nil {
			t.Fatalf("lost reference %q: %v", item.ID, err)
		}
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if len(core.state.Attachments) != 0 {
		t.Fatal("deleted conversation left attachment references")
	}
}
