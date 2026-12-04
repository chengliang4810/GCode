package engine

import (
	"os"
	"path/filepath"
	"testing"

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
	if err := core.Execute(t.Context(), contracts.Command{Kind: "attachment.release", ID: item.ID}); err != nil {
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
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	core.mu.Lock()
	if err := core.ensureSessionDataLocked(session.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.state.Messages[session.ID] = []contracts.Message{{ID: "message", SessionID: session.ID, Role: "user", Blocks: []contracts.Block{{Kind: "attachment", Attachment: &item}}}}
	err := core.persistLocked(session.ID)
	core.evictSessionLocked(session.ID, core.sessionIndex(session.ID))
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "attachment.release", ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ReadResource(t.Context(), item.AssetRef); err != nil {
		t.Fatalf("unloaded historical attachment was removed: %v", err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.branch", ID: session.ID, Name: "attachment fork"}); err != nil {
		t.Fatal(err)
	}
	fork := core.state.Sessions[0]
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := core.ReadResource(t.Context(), item.AssetRef); err != nil {
		t.Fatal("source deletion removed a fork's attachment", err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "session.delete", ID: fork.ID}); err != nil {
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
