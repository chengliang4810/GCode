package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestBatchDropsIncompleteUploads(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	u := Uploads{Roots: store}
	dir := t.TempDir()
	path := filepath.Join(dir, "first.csv")
	if err := os.WriteFile(path, []byte("name,amount"), 0600); err != nil {
		t.Fatal(err)
	}
	input := contracts.AttachmentImportRequest{Paths: []string{path}, Clipboard: &contracts.ClipboardAttachment{Name: "broken.png", Data: []byte("\x89PNG\r\n\x1a\n")}}
	if _, err := u.Stage(t.Context(), store.ActiveRootID(), input); err == nil {
		t.Fatal("accepted corrupt PNG after first file")
	}
	root := filepath.Join(store.Directory(), "uploads")
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("retained partial upload: %v %v", entries, err)
	}
	input.Clipboard = nil
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := u.Stage(ctx, store.ActiveRootID(), input); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	batch, err := u.Stage(t.Context(), store.ActiveRootID(), input)
	if err != nil {
		t.Fatal(err)
	}
	defer batch.Close()
	owned := filepath.Join(root, batch.Items[0].ID)
	if err := os.Rename(owned, owned+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := batch.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(owned)
	if err != nil || string(data) != "replacement" {
		t.Fatal("rollback removed a different file", err)
	}
}

func BenchmarkStageAttachmentBatch(b *testing.B) {
	store, err := storage.Open(storage.Options{Home: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	u := Uploads{Roots: store}
	path := filepath.Join(b.TempDir(), "data.csv")
	if err := os.WriteFile(path, make([]byte, 8<<20), 0600); err != nil {
		b.Fatal(err)
	}
	req := contracts.AttachmentImportRequest{Paths: []string{path, path, path, path}}
	b.SetBytes(32 << 20)
	b.ReportAllocs()
	for b.Loop() {
		batch, err := u.Stage(b.Context(), store.ActiveRootID(), req)
		if err != nil {
			b.Fatal(err)
		}
		if err := batch.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
