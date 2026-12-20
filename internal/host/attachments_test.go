package host

import (
	"bytes"
	"fmt"
	"gcode/internal/attachmentio"
	"gcode/internal/workspace"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestFileAttachmentsPassManagedPathsInsteadOfContents(t *testing.T) {
	for _, test := range []struct {
		name string
		data []byte
	}{
		{"说明 文档.txt", []byte("file contents must not be inlined")},
		{"report.pdf", []byte("%PDF-1.7\n\x00\xffbinary PDF")},
		{"sheet.xlsx", []byte("PK\x03\x04\x00\xffbinary workbook")},
		{"archive.zip", []byte("PK\x03\x04\x00\xffbinary archive")},
		{"utf16.txt", []byte{0xff, 0xfe, 'a', 0}},
		{"empty.txt", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			core, _, _ := linkedFileTestCore(t)
			source := filepath.Join(t.TempDir(), test.name)
			if err := os.WriteFile(source, test.data, 0600); err != nil {
				t.Fatal(err)
			}
			items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{Paths: []string{source}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(source); err != nil {
				t.Fatal(err)
			}
			item := items[0]
			path := filepath.Join(core.storage.Directory(), "uploads", item.ID)
			if item.Name != test.name || filepath.Ext(path) != filepath.Ext(test.name) {
				t.Fatalf("file name or extension lost: %+v, %q", item, path)
			}
			core.mu.Lock()
			files, err := workspace.ResolveAttachments([]contracts.Attachment{{ID: item.ID, Name: "forged", AssetRef: "file:///forged"}}, core.state.Attachments)
			if err != nil {
				core.mu.Unlock()
				t.Fatal(err)
			}
			message, err := core.inputMessageLocked("Inspect this file", files)
			core.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("Inspect this file\n\n<attachment name=%q path=%q />", test.name, path)
			if message.Text != want || len(message.Images) != 0 {
				t.Fatalf("file did not become a path reference: %+v", message)
			}
			data, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, test.data) {
				t.Fatalf("agent path did not retain the original bytes: %q, %v", data, err)
			}
			if test.name == "说明 文档.txt" {
				tools, tasks := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
				defer tasks.Close()
				for _, tool := range tools {
					if tool.Definition().Name != "read" {
						continue
					}
					output, err := tool.Execute(t.Context(), t.TempDir(), []byte(fmt.Sprintf(`{"path":%q}`, path)))
					if err != nil || !strings.Contains(output.Text, string(test.data)) {
						t.Fatalf("agent Read could not use the attachment path: %+v, %v", output, err)
					}
				}
			}
		})
	}
}

func TestLocalFileReferencesKeepImagesManaged(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	dir := t.TempDir()
	picture := filepath.Join(dir, "picture.png")
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(picture, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ordinary := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(ordinary, []byte("notes"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		Paths: []string{picture, ordinary, picture}, ReferenceFiles: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].MIME != "image/png" || items[0].AssetRef == "" ||
		items[1].LocalPath != ordinary || items[1].AssetRef != "" ||
		items[2].MIME != "image/png" || items[2].AssetRef == "" {
		t.Fatalf("mixed imports lost order or input type: %+v", items)
	}
	if err := os.Remove(picture); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	message, err := core.inputMessageLocked("", items)
	core.mu.Unlock()
	if err != nil || len(message.Images) != 2 || !strings.Contains(message.Text, fmt.Sprintf("path=%q", ordinary)) {
		t.Fatalf("mixed imports did not reach agent input: %+v, %v", message, err)
	}
}

func TestClipboardBinaryAttachmentAndImageKeepTheirInputTypes(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, mime string
		data       []byte
		image      bool
	}{
		{"report.pdf", "application/pdf", []byte("%PDF-1.7\n\x00\xff"), false},
		{"Image.png", "image/png", picture.Bytes(), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
				Clipboard: &contracts.ClipboardAttachment{Name: test.name, MIME: test.mime, Data: test.data},
			})
			if err != nil {
				t.Fatal(err)
			}
			core.mu.Lock()
			message, err := core.inputMessageLocked("", items)
			core.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if test.image {
				if len(message.Images) != 1 || message.Images[0].Width != 2 || message.Images[0].Height != 3 ||
					!strings.Contains(message.Text, `image="original"`) || !strings.Contains(message.Text, " path=") {
					t.Fatalf("image input changed: %+v", message)
				}
			} else if len(message.Images) != 0 || !strings.Contains(message.Text, " path=") {
				t.Fatalf("binary clipboard input did not become a file reference: %+v", message)
			}
		})
	}
}

func TestAttachmentsAndLinkedImagesKeepHistoricalRootAfterSwitch(t *testing.T) {
	options := storage.Options{Home: t.TempDir()}
	store, err := storage.Open(options)
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(t.Context())
	session := snapshot.Sessions[0]
	oldRoot, oldID := store.Directory(), store.ActiveRootID()
	importText := func(sessionID, text string) contracts.Attachment {
		t.Helper()
		items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
			SessionID: sessionID,
			Clipboard: &contracts.ClipboardAttachment{Name: "notes.txt", Data: []byte(text)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return items[0]
	}
	original := importText(session.ID, "original root content")
	target := filepath.Join(options.Home, "next-data-root")
	if err := store.RequestDirectory(target); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(options)
	if err != nil {
		t.Fatal(err)
	}
	core, err = openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	continued := importText(session.ID, "continued historical session")
	draft := importText("", "new draft")
	if continued.StorageRootID != oldID || draft.StorageRootID != store.ActiveRootID() || oldID == draft.StorageRootID {
		t.Fatalf("incorrect root binding: continued %+v, draft %+v", continued, draft)
	}
	if _, err := os.Stat(filepath.Join(oldRoot, "uploads", continued.ID)); err != nil {
		t.Fatal("historical attachment was not written to its bound root:", err)
	}
	if _, err := os.Stat(filepath.Join(target, "uploads", continued.ID)); !os.IsNotExist(err) {
		t.Fatalf("historical attachment was copied into the new root: %v", err)
	}
	// Matching names in another registered root never redirect a resource.
	if err := os.WriteFile(filepath.Join(target, "uploads", original.ID), []byte("wrong root"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := core.ReadResource(t.Context(), original.AssetRef)
	if err != nil || string(data) != "original root content" {
		t.Fatalf("resource followed the current root: %q, %v", data, err)
	}
	imagePath := filepath.Join(t.TempDir(), "linked.svg")
	if err := os.WriteFile(imagePath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0600); err != nil {
		t.Fatal(err)
	}
	linked, err := core.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: session.ID, Path: imagePath})
	if err != nil || !strings.HasPrefix(linked.File.AssetRef, attachmentio.ManagedPrefix+oldID+"/") {
		t.Fatalf("historical linked image cache changed roots: %+v, %v", linked, err)
	}
	// Unavailability must not cause fallback writes, and retrying after the
	// registered root returns must make the existing session usable again.
	marker := filepath.Join(oldRoot, ".gcode-root.json")
	if err := os.Rename(marker, marker+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ReadResource(t.Context(), original.AssetRef); err == nil {
		t.Error("read an unavailable registered root")
	}
	_, importErr := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		SessionID: session.ID,
		Clipboard: &contracts.ClipboardAttachment{Name: "offline.txt", Data: []byte("blocked")},
	})
	if err := os.Rename(marker+".offline", marker); err != nil {
		t.Fatal(err)
	}
	if importErr == nil {
		t.Fatal("import fell back from an unavailable session root")
	}
	restored := importText(session.ID, "restored root")
	if restored.StorageRootID != oldID {
		t.Fatal("restored session did not retain its root")
	}
}

func TestImportAttachmentsBindsSourceSessionAndRejectsUnavailableSession(t *testing.T) {
	core, _, session := linkedFileTestCore(t)
	payload := []byte("source session attachment")
	items, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		SessionID: session.ID,
		Clipboard: &contracts.ClipboardAttachment{Name: "notes.txt", Data: payload},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].StorageRootID != session.StorageRootID ||
		items[0].AssetRef != attachmentio.ManagedRef(session.StorageRootID, items[0].ID) {
		t.Fatalf("attachment lost its source storage: %+v", items)
	}
	read, err := core.ReadResource(t.Context(), items[0].AssetRef)
	if err != nil || !bytes.Equal(read, payload) {
		t.Fatalf("read imported resource = %q, %v", read, err)
	}
	for _, unavailable := range []string{"missing", session.ID} {
		if unavailable == session.ID {
			core.mu.Lock()
			core.state.Sessions[core.state.SessionIndex(session.ID)].StorageRootID = "missing-root"
			core.state.Sessions[core.state.SessionIndex(session.ID)].StorageError = "session storage is unavailable"
			core.mu.Unlock()
		}
		if _, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
			SessionID: unavailable,
			Clipboard: &contracts.ClipboardAttachment{Name: "blocked.txt", Data: payload},
		}); err == nil {
			t.Fatalf("accepted unavailable session %q", unavailable)
		}
	}
}

func TestReadResourceRejectsInvalidRootAndPathReferences(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	rootID := core.storage.ActiveRootID()
	for _, ref := range []string{
		"resource://managed/attachment-old-format",
		"resource://managed/missing-root/secret",
		attachmentio.ManagedRef(rootID, "../secret"),
		attachmentio.ManagedRef(rootID, `..\secret`),
		attachmentio.ManagedRef(rootID, "file:stream"),
		attachmentio.ManagedRef(rootID, "file\x00name"),
		attachmentio.ManagedRef(rootID, "."),
		attachmentio.ManagedRef("..", "secret"),
		attachmentio.ManagedRef("", "secret"),
	} {
		t.Run(strings.ReplaceAll(ref, "/", "_"), func(t *testing.T) {
			if _, err := core.ReadResource(t.Context(), ref); err == nil {
				t.Fatalf("accepted invalid resource reference %q", ref)
			}
		})
	}
}

func TestReadResourceRejectsSymlinkOutsideDataRoot(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("must not be disclosed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(core.storage.Directory(), "uploads", "escape")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := core.ReadResource(t.Context(), attachmentio.ManagedRef(core.storage.ActiveRootID(), "escape")); err == nil {
		t.Fatal("managed resource escaped its data root through a symlink")
	}
}

func TestReadResourceUsesWorkspaceCredentialPolicy(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	rootID := core.storage.ActiveRootID()
	uploads := filepath.Join(core.storage.Directory(), "uploads")
	fixture := filepath.Join(core.storage.ConfigDirectory(), "connection.json")
	if err := os.WriteFile(fixture, []byte("fixture only"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(fixture, filepath.Join(uploads, "fixture-alias")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if _, err := core.ReadResource(t.Context(), attachmentio.ManagedRef(rootID, "fixture-alias")); err == nil {
		t.Fatal("managed resource did not enforce the shared file identity guard")
	}
}

func TestImportAttachmentsRejectsUploadsSymlinkOutsideDataRoot(t *testing.T) {
	core, _, session := linkedFileTestCore(t)
	outside := t.TempDir()
	uploads := filepath.Join(core.storage.Directory(), "uploads")
	if err := os.Remove(uploads); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, uploads); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := core.ImportAttachments(t.Context(), contracts.AttachmentImportRequest{
		SessionID: session.ID,
		Clipboard: &contracts.ClipboardAttachment{Name: "escape.txt", Data: []byte("must stay inside")},
	}); err == nil {
		t.Fatal("managed upload escaped its data root through a symlink")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("upload wrote outside its data root: %v, %v", entries, err)
	}
}
