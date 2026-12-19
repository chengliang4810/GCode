package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func imageFixture(data []byte) model.Image {
	return (model.Image{MIME: "image/png", Width: 3, Height: 2, Data: base64.StdEncoding.EncodeToString(data)}).WithCachedHashes()
}

func imageObjectPath(root string, data []byte) string {
	sum := sha256.Sum256(data)
	return filepath.Join(root, "session-images", hex.EncodeToString(sum[:]))
}

func requireStoredBytes(t *testing.T, root string, data []byte) {
	t.Helper()
	got, err := os.ReadFile(imageObjectPath(root, data))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("stored image bytes differ: %v", err)
	}
}

func TestSessionImagesShareWithinRootAndCopyAcrossRoots(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	run := func(command contracts.Operation) {
		t.Helper()
		if err := command.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	run(contracts.CreateSession{})
	parent := core.state.Sessions[0]
	oldRoot := core.storage.Directory()
	visible := []byte("prepared image pixels")
	core.mu.Lock()
	if err := core.ensureSessionDataLocked(parent.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.transcripts[parent.ID].History = []model.Message{{Role: "user", Text: "read image", UserInput: true, Images: []model.Image{imageFixture(visible)}}}
	core.transcripts[parent.ID].Context = model.CloneMessages(core.transcripts[parent.ID].History)
	err := core.persistLocked(parent.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(oldRoot, "sessions", parent.ID, storage.SessionJournal))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(before, []byte(imageFixture(visible).Data)) || bytes.Count(before, []byte(filepath.Base(imageObjectPath(oldRoot, visible)))) != 1 {
		t.Fatal("record contains embedded image bytes or duplicated context")
	}
	run(contracts.ForkSession{Action: contracts.ForkBranch, SessionID: parent.ID})
	sibling := core.state.Sessions[0].ID
	objects, err := os.ReadDir(filepath.Join(oldRoot, "session-images"))
	if err != nil || len(objects) != 1 {
		t.Fatalf("one conversation should store one binary file: %d, %v", len(objects), err)
	}
	requireStoredBytes(t, oldRoot, visible)

	next := filepath.Join(home, "second-root")
	run(contracts.ChangeStorage{Path: next})
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	run(contracts.ForkSession{Action: contracts.ForkBranch, SessionID: sibling})
	child := core.state.Sessions[0]
	if child.StorageRootID == parent.StorageRootID {
		t.Fatal("branch did not bind to the new root")
	}
	run(contracts.DeleteSession{ID: parent.ID})
	waitSessionCleanup(t, core)
	requireStoredBytes(t, oldRoot, visible)
	requireStoredBytes(t, next, visible)
	run(contracts.DeleteSession{ID: sibling})
	waitSessionCleanup(t, core)
	if _, err := os.Stat(imageObjectPath(oldRoot, visible)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("last reference did not release the old root's blob: %v", err)
	}
	requireStoredBytes(t, next, visible)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	disk, err := core.readSessionDisk(child, core.sessionRecords[child.ID])
	if err != nil {
		t.Fatal(err)
	}
	reader := sessionImageReader{sessionImageStore: sessionImageStore{storage: core.storage, rootID: child.StorageRootID}}
	defer reader.close()
	if err := disk.mapImages(reader.resolve); err != nil {
		t.Fatal(err)
	}
	if !disk.History[0].Images[0].Equal(imageFixture(visible)) || !disk.Context[0].Images[0].Equal(imageFixture(visible)) {
		t.Fatal("cross-root fork lost data or image metadata")
	}
}

func TestSessionImageIndexFailurePreservesCommittedObjects(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.ensureSessionDataLocked(session.ID); err != nil {
		t.Fatal(err)
	}
	save := func(raw []byte) error {
		core.transcripts[session.ID].History = []model.Message{{Role: "user", Images: []model.Image{imageFixture(raw)}}}
		core.transcripts[session.ID].Context = model.CloneMessages(core.transcripts[session.ID].History)
		return core.persistLocked(session.ID)
	}
	a, b := []byte("old"), []byte("new")
	if err := save(a); err != nil {
		t.Fatal(err)
	}
	record := core.sessionRecords[session.ID]
	indexPath := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	if err := os.Rename(indexPath, indexPath+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(indexPath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := save(b); err == nil {
		t.Fatal("index failure was accepted")
	}
	if core.sessionRecords[session.ID] != record || !slices.Equal(core.sessionImages[session.ID].Hashes, []string{filepath.Base(imageObjectPath("", a))}) {
		t.Fatal("failed transaction advanced the record or its image references")
	}
	requireStoredBytes(t, core.storage.Directory(), a)
	if _, err := os.Stat(imageObjectPath(core.storage.Directory(), b)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged image survived rollback: %v", err)
	}
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(indexPath+".saved", indexPath); err != nil {
		t.Fatal(err)
	}
	if err := save(b); err != nil {
		t.Fatal(err)
	}
	requireStoredBytes(t, core.storage.Directory(), b)
	if _, err := os.Stat(imageObjectPath(core.storage.Directory(), a)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("superseded image survived retry: %v", err)
	}
}

func TestSessionImageCommitProtectsConcurrentLastRelease(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	parent := newTestSession(t, core, "", "first owner")
	raw := []byte("shared while committing")
	core.transcripts[parent.ID].History = []model.Message{{Role: "user", Images: []model.Image{imageFixture(raw)}}}
	if err := core.persistLocked(parent.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	child := newTestSession(t, core, "", "next owner")
	hash := core.sessionImages[parent.ID].Hashes[0]
	core.transcripts[child.ID].History = []model.Message{{Role: "user", Images: []model.Image{{MIME: "image/png", BlobSHA256: hash, BlobSize: int64(len(raw))}}}}
	writing, deleting := make(chan struct{}), make(chan struct{})
	deleted := make(chan error, 1)
	go func() {
		<-writing
		close(deleting)
		deleted <- core.DeleteSession(t.Context(), contracts.DeleteSession{ID: parent.ID})
	}()
	close(writing)
	<-deleting
	err := core.persistProgressLocked(child.ID)
	core.mu.Unlock()
	deleteErr := <-deleted
	if err != nil || deleteErr != nil {
		t.Fatal(err, deleteErr)
	}
	requireStoredBytes(t, core.storage.Directory(), raw)
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: child.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(imageObjectPath(core.storage.Directory(), raw)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("last committed owner did not release the blob: %v", err)
	}
}

func TestSessionImageDamageKeepsTranscriptReadableAndStopsModel(t *testing.T) {
	for _, mode := range []string{"missing", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				sendImageReadAnswer(w, model.Chat)
			}))
			defer server.Close()
			home := t.TempDir()
			core := openStorageTestCore(t, home)
			defer func() { _ = core.Close() }()
			saveModelCheckConfig(t, core, model.Provider{ID: "images", Name: "Images", BaseURL: server.URL, Protocol: model.Chat, Models: []model.Model{{ID: "vision"}}})
			if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
				t.Fatal(err)
			}
			id := core.state.Sessions[0].ID
			raw := []byte("prepared bytes")
			core.mu.Lock()
			if err := core.ensureSessionDataLocked(id); err != nil {
				core.mu.Unlock()
				t.Fatal(err)
			}
			core.appendUserLocked(id, "readable history")
			core.transcripts[id].History = []model.Message{{Role: "user", Text: "readable history", Images: []model.Image{imageFixture(raw)}}}
			core.transcripts[id].Context = model.CloneMessages(core.transcripts[id].History)
			err := core.persistLocked(id)
			core.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			object := imageObjectPath(core.storage.Directory(), raw)
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			if mode == "missing" {
				err = os.Remove(object)
			} else {
				err = os.WriteFile(object, bytes.Repeat([]byte{'x'}, len(raw)), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			core = openStorageTestCore(t, home)
			view, err := core.Snapshot(t.Context(), id)
			if err != nil || len(view.Messages[id]) != 1 || view.Messages[id][0].Blocks[0].Text != "readable history" {
				t.Fatal("damaged image hid readable text", err)
			}
			send := func() contracts.Snapshot {
				t.Helper()
				if err := core.SendMessage(t.Context(), contracts.SendMessage{Send: &contracts.SendRequest{SessionID: id, ModelID: "images/vision", Text: "continue"}}); err != nil {
					t.Fatal(err)
				}
				return waitIdle(t, core, id)
			}
			failed := send()
			if requests.Load() != 0 || !strings.Contains(failed.Runs[len(failed.Runs)-1].Error, filepath.Base(object)) {
				t.Fatal("image failure did not stop the request with its digest", failed.Runs)
			}
			if err := os.WriteFile(object, raw, 0600); err != nil {
				t.Fatal(err)
			}
			retried := send()
			if requests.Load() != 1 || retried.Sessions[0].LastOutcome != "completed" {
				t.Fatal("repaired image could not be retried", retried.Runs)
			}
		})
	}
}

func TestSessionImageNoncanonicalPayloadRoundTripsExactly(t *testing.T) {
	d := sessionDisk{History: []model.Message{{Images: []model.Image{{MIME: "image/png", Data: "YW\r\nJj"}, {MIME: "custom", Data: "opaque!!"}, {MIME: "custom", Data: "Zh=="}}}}}
	before, err := json.Marshal(d.History)
	if err != nil {
		t.Fatal(err)
	}
	core := &Engine{}
	hashes, err := core.storeSessionImages(&d, nil)
	after, encodeErr := json.Marshal(d.History)
	if err != nil || encodeErr != nil || len(hashes) != 0 || !bytes.Equal(before, after) {
		t.Fatal("noncanonical payloads changed", err, encodeErr)
	}
}

func TestSessionImageCleanupResumesAfterRootReturns(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	defer func() { _ = core.Close() }()
	core.mu.Lock()
	session := newTestSession(t, core, "", "offline")
	pixels := []byte("old root image")
	core.transcripts[session.ID].History = []model.Message{{Role: "user", Images: []model.Image{imageFixture(pixels)}}}
	err := core.persistLocked(session.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	oldRoot := core.storage.Directory()
	other := []byte("unowned object with a digest-shaped name")
	if err := os.WriteFile(imageObjectPath(oldRoot, other), other, 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.ChangeStorage(t.Context(), contracts.ChangeStorage{Path: filepath.Join(home, "online")}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	marker := filepath.Join(oldRoot, ".gcode-root.json")
	if err := os.Rename(marker, marker+".offline"); err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	requireStoredBytes(t, oldRoot, pixels)
	index, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), "engine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var committed diskState
	if err := json.Unmarshal(index, &committed); err != nil {
		t.Fatal(err)
	}
	job, queued := committed.SessionGarbage[session.ID]
	if !queued || job.Record == "" || len(job.Images) != 1 || committed.Records[session.ID] != "" {
		t.Fatalf("offline cleanup was not committed with logical deletion: %+v", job)
	}
	body := filepath.Join(oldRoot, "sessions", session.ID, storage.SessionJournal)
	if _, err := os.Stat(body); err != nil {
		t.Fatalf("offline cleanup lost its source record: %v", err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(marker+".offline", marker); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	waitSessionCleanup(t, core)
	if _, err := os.Stat(imageObjectPath(oldRoot, pixels)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed cleanup did not resume: %v", err)
	}
	if _, err := os.Stat(body); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("committed cleanup did not remove the body: %v", err)
	}
	requireStoredBytes(t, oldRoot, other)
}
