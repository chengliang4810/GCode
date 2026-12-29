package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

func TestCommitPrunesOnlyDeletedRecordsAfterRetry(t *testing.T) {
	roots, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer roots.Close()
	state := contracts.Snapshot{Messages: make(map[string][]contracts.Message)}
	repo := New(roots, &state)
	keep, err := repo.Create(contracts.CreateSession{Name: "keep"}, "")
	if err != nil {
		t.Fatal(err)
	}
	queued, err := repo.Create(contracts.CreateSession{Name: "queued"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Commit(); err != nil {
		t.Fatal(err)
	}
	delete(repo.Transcripts, keep.ID)
	cursor := repo.Records[keep.ID]
	const orphan = "000000000001"
	repo.Records[orphan] = cursor
	shared, staged, unused := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	repo.Images[keep.ID] = ImageRefs{RootID: keep.StorageRootID, Hashes: []string{shared}}
	repo.Images[queued.ID] = ImageRefs{RootID: queued.StorageRootID, Hashes: []string{staged}}
	repo.Images[orphan] = ImageRefs{RootID: keep.StorageRootID, Hashes: []string{shared, unused}}
	for id := range repo.Records {
		repo.OutputRefs[id] = []string{id}
	}
	repo.StageDeletion(map[string]string{queued.ID: queued.StorageRootID})

	// Force index encoding to fail after pruning, then retry the same deletion.
	state.Sessions[0].UpdatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := repo.Commit(); err == nil {
		t.Fatal("expected index encoding failure")
	}
	for _, id := range []string{keep.ID, queued.ID, orphan} {
		if repo.Records[id] == "" || len(repo.Images[id].Hashes) == 0 || !slices.Equal(repo.OutputRefs[id], []string{id}) {
			t.Fatalf("failed commit lost record or references for %s", id)
		}
	}
	state.Sessions[0].UpdatedAt = keep.UpdatedAt
	if err := repo.Commit(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(roots.ConfigDirectory(), storage.IndexFile))
	if err != nil {
		t.Fatal(err)
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	if len(index.Records) != 1 || index.Records[keep.ID] != cursor ||
		len(index.Images) != 1 || !slices.Equal(index.Images[keep.ID].Hashes, []string{shared}) ||
		len(index.ToolOutputRefs) != 1 || !slices.Equal(index.ToolOutputRefs[keep.ID], []string{keep.ID}) {
		t.Fatal("expected only the unloaded session and its references")
	}
	job := index.SessionGarbage[queued.ID]
	if !slices.Equal(job.Images, []string{staged}) || !slices.Equal(job.Outputs, []string{queued.ID}) ||
		!slices.Equal(index.ImageGarbage, []RootImage{{RootID: keep.StorageRootID, Hash: unused}}) {
		t.Fatalf("incorrect queued or unreferenced assets: %+v %+v", job, index.ImageGarbage)
	}
}
