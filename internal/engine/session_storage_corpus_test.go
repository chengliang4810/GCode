package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gcode/internal/storage"
)

// Point GCODE_TEST_SESSION_CORPUS at a read-only snapshot containing
// <root>/<session>/<sha256>.json. Writes only to t.TempDir. Count shared objects
// once per root and charge the additional index bytes at every optimized stage.
func TestSessionStorageCorpus(t *testing.T) {
	dir := os.Getenv("GCODE_TEST_SESSION_CORPUS")
	if dir == "" {
		t.Skip("no session corpus supplied")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatal("no input records in corpus", err)
	}
	cores := make(map[string]*Engine)
	index := make(map[string]sessionImageRefs)
	var original, imagesOnly, sharedContext, optimized, blobBytes int64
	var shared, blobs int
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if filepath.Base(name) != hex.EncodeToString(sum[:])+".json" {
			t.Fatal("corpus record checksum mismatch", name)
		}
		var disk sessionDisk
		if err := decodeSessionRecord(raw, &disk); err != nil {
			t.Fatal(err)
		}
		if !validSessionDirectoryID(disk.SessionID) || filepath.Base(filepath.Dir(name)) != disk.SessionID {
			t.Fatal("invalid session identity in corpus")
		}
		inputFormat, inputRoot := disk.Format, disk.RootID
		original += int64(len(raw))
		core := cores[disk.RootID]
		if core == nil {
			store, err := storage.Open(storage.Options{Directory: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			core = &Engine{storage: store}
			cores[disk.RootID] = core
		}
		// Each fixture root is independently registered. The ID length and all
		// business data are preserved; normalized IDs are used on both sides.
		disk.Format = engineDiskFormat
		disk.RootID = core.storage.ActiveRootID()
		disk.Session.StorageRootID = disk.RootID
		want, err := json.Marshal(disk)
		if err != nil {
			t.Fatal(err)
		}
		refs, err := core.storeSessionImages(&disk, make(map[rootImage]struct{}))
		if err != nil {
			t.Fatal(err)
		}
		if len(refs) > 0 {
			index[disk.SessionID] = sessionImageRefs{RootID: disk.RootID, Hashes: refs}
		}
		full, err := json.Marshal(disk)
		if err != nil {
			t.Fatal(err)
		}
		imagesOnly += int64(len(full))
		withContext := len(full)
		parts, err := core.encodeSessionRecord(disk)
		if err != nil {
			t.Fatal(err)
		}
		body := bytes.Join(parts, nil)
		var header struct {
			Shared bool `json:"contextFromHistory"`
		}
		if err := json.Unmarshal(body, &header); err != nil {
			t.Fatal(err)
		}
		if header.Shared {
			shared++
			view, err := json.Marshal(disk.Context)
			if err != nil {
				t.Fatal(err)
			}
			withContext += len(`,"contextFromHistory":true`) - len(`,"context":`) - len(view)
		}
		sharedContext += int64(withContext)
		sum = sha256.Sum256(body)
		record := hex.EncodeToString(sum[:])
		folder := filepath.Join(core.storage.Directory(), "sessions", disk.SessionID)
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := core.writeSessionRecord(disk.Session, record, parts); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(folder, record+".json"))
		if err != nil {
			t.Fatal(err)
		}
		optimized += info.Size()
		got, err := core.readSessionDisk(disk.Session, record)
		if err != nil {
			t.Fatal(err)
		}
		reader := sessionImageReader{sessionImageStore: sessionImageStore{storage: core.storage, rootID: disk.RootID}}
		err = got.mapImages(reader.resolve)
		reader.close()
		if err != nil {
			t.Fatal(err)
		}
		actual, err := json.Marshal(got)
		if err != nil || !bytes.Equal(actual, want) {
			t.Fatalf("record %s did not reproduce its complete typed contents: %v", disk.SessionID, err)
		}
		got.Format, got.RootID, got.Session.StorageRootID = inputFormat, inputRoot, inputRoot
		restored, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		// Check the original JSON as well: a typed-only comparison cannot
		// detect fields silently discarded by the initial decoder.
		var sourceFields, restoredFields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &sourceFields); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(restored, &restoredFields); err != nil {
			t.Fatal(err)
		}
		for field, value := range sourceFields {
			if bytes.Equal(value, restoredFields[field]) {
				continue
			}
			source, target := json.NewDecoder(bytes.NewReader(value)), json.NewDecoder(bytes.NewReader(restoredFields[field]))
			source.UseNumber()
			target.UseNumber()
			var a, b any
			if source.Decode(&a) != nil || target.Decode(&b) != nil || !reflect.DeepEqual(a, b) {
				t.Fatalf("source JSON differs after reopening record %s, field %s", disk.SessionID, field)
			}
		}
	}
	for _, core := range cores {
		dir := filepath.Join(core.storage.Directory(), "session-images")
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				t.Fatal(err)
			}
			blobs++
			blobBytes += info.Size()
		}
	}
	var extraIndexBytes int64
	if len(index) > 0 {
		raw, err := json.Marshal(index)
		if err != nil {
			t.Fatal(err)
		}
		extraIndexBytes = int64(len(`,"images":`) + len(raw))
	}
	extra := blobBytes + extraIndexBytes
	t.Logf("roots=%d sessions=%d sharedContext=%d objects=%d objectBytes=%d extraIndexBytes=%d", len(cores), len(files), shared, blobs, blobBytes, extraIndexBytes)
	t.Logf("bytes original=%d images=%d imagesAndContext=%d final=%d", original, imagesOnly+extra, sharedContext+extra, optimized+extra)
}
