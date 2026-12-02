package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

type conversationAttachmentImporter func(context.Context, contracts.AttachmentImportRequest) ([]contracts.Attachment, error)

func (fn conversationAttachmentImporter) ImportAttachments(ctx context.Context, request contracts.AttachmentImportRequest) ([]contracts.Attachment, error) {
	return fn(ctx, request)
}

func TestConversationAttachmentBatchKeepsSuccessfulScopedUploads(t *testing.T) {
	directory := t.TempDir()
	paths := []string{filepath.Join(directory, "first.txt"), filepath.Join(directory, "second.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var calls int
	secondError := errors.New("connection lost during second upload")
	importer := conversationAttachmentImporter(func(_ context.Context, request contracts.AttachmentImportRequest) ([]contracts.Attachment, error) {
		if request.SessionID != "selected-session" || len(request.Paths) != 1 || request.Paths[0] != paths[calls] {
			t.Fatalf("upload %d did not preserve the selected file and session: %+v", calls, request)
		}
		calls++
		if calls == 2 {
			return nil, secondError
		}
		return []contracts.Attachment{{ID: "first-ref"}}, nil
	})
	if _, err := uploadConversationFiles(t.Context(), importer, "selected-session", paths, 1, 30); err == nil || calls != 0 {
		t.Fatal("batch exceeding remaining count was uploaded")
	}
	if _, err := uploadConversationFiles(t.Context(), importer, "selected-session", paths, 2, 13); err == nil || calls != 0 {
		t.Fatal("batch exceeding remaining bytes was uploaded")
	}
	items, err := uploadConversationFiles(t.Context(), importer, "selected-session", paths, 2, 14)
	if !errors.Is(err, secondError) || len(items) != 1 || items[0].ID != "first-ref" || calls != 2 {
		t.Fatalf("partial upload lost its successful typed ref: %+v, calls=%d, err=%v", items, calls, err)
	}
}
