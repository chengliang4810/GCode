package memory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestMemoryOperationAndSnapshot(t *testing.T) {
	cmd := contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: "repo", Content: "使用 Go 编写服务端"}
	encoded, err := json.Marshal(cmd.Freeze())
	if err != nil || !bytes.Contains(encoded, []byte(`"action":"save"`)) {
		t.Fatalf("encode operation: %s, %v", encoded, err)
	}
	var decoded contracts.EditMemory
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded.Clone() != cmd {
		t.Fatalf("round trip: %+v, %v", decoded, err)
	}
	for _, invalid := range []contracts.EditMemory{
		{}, {Action: contracts.SaveMemory, Content: " "}, {Action: contracts.SaveMemory, Content: strings.Repeat("字", contracts.MaxMemoryRunes+1)},
		{Action: contracts.DeleteMemory}, {Action: contracts.ClearMemory, ID: "wrong"},
		{Action: contracts.ClearAllMemory, ProjectID: "repo"}, {Action: contracts.ToggleMemory, Content: "ignored"},
		{Action: contracts.ClearMemory, ProjectID: " "},
	} {
		if invalid.Validate() == nil {
			t.Errorf("accepted invalid command: %+v", invalid)
		}
	}
	if err := (contracts.EditMemory{Action: contracts.SaveMemory, Content: strings.Repeat("字", contracts.MaxMemoryRunes)}).Validate(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if state := s.Snapshot(); !state.Enabled || !state.AutoCapture || state.Restricted || len(state.Entries) != 0 {
		t.Fatalf("new state: %+v", state)
	}
	if _, err := os.Stat(s.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("open wrote storage: %v", err)
	}
	if err := s.Edit(cmd); err != nil {
		t.Fatal(err)
	}
	state := s.Snapshot()
	first := state.Entries[0]
	if first.Source != contracts.MemoryManual || first.ID == "" || first.SessionID != "" || first.CreatedAt.IsZero() {
		t.Fatalf("missing metadata: %+v", first)
	}
	cloned := state.Clone()
	cloned.Entries[0].Content = "mutated"
	if state.Entries[0] != first {
		t.Fatal("clone leaked a mutation")
	}
	state.Entries[0].Content = "changed outside the service"
	cmd.Content = " 使用  GO 编写服务端。 "
	if err := s.Edit(cmd); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; !slices.Equal(got, []contracts.MemoryEntry{first}) {
		t.Fatalf("duplicate write changed state: %+v", got)
	}

	cmd.ID, cmd.Content = first.ID, "服务端统一用 Go 语言"
	cmd.Expected = cmd.Version(s.Snapshot().Entries)
	if err := s.Edit(cmd); err != nil {
		t.Fatal(err)
	}
	updated := s.Snapshot().Entries[0]
	if updated.ID != first.ID || updated.CreatedAt != first.CreatedAt || updated.Content != cmd.Content || updated.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("updated entry: %+v", updated)
	}
	cmd.ProjectID, cmd.Expected = "", ""
	if !errors.Is(s.Edit(cmd), errNotFound) || !errors.Is(s.Edit(contracts.EditMemory{Action: contracts.DeleteMemory, ID: first.ID}), errNotFound) {
		t.Fatal("cross-scope update or deletion allowed")
	}
	for _, project := range []string{"", "other"} {
		if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: project, Content: updated.Content}); err != nil {
			t.Fatal(err)
		}
	}
	if err := editCurrent(s, contracts.EditMemory{Action: contracts.ClearMemory}); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 2 || got[0].ProjectID != "other" || got[1] != updated {
		t.Fatalf("global clear crossed scopes: %+v", got)
	}
	if err := editCurrent(s, contracts.EditMemory{Action: contracts.ClearMemory, ProjectID: "other"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil || !slices.Equal(reopened.Snapshot().Entries, []contracts.MemoryEntry{updated}) {
		t.Fatalf("reopen after project clear: %v", err)
	}
	if err := reopened.Edit(contracts.EditMemory{Action: contracts.ToggleMemory}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(reopened.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: "do not store"}), errDisabled) {
		t.Fatal("saved while disabled")
	}
	if err := editCurrent(reopened, contracts.EditMemory{Action: contracts.ClearAllMemory}); err != nil {
		t.Fatal(err)
	}
	reopened, err = Open(root)
	if err != nil || reopened.Snapshot().Enabled || len(reopened.Snapshot().Entries) != 0 {
		t.Fatalf("disabled clear was not durable: %v", err)
	}
	data, err := os.ReadFile(reopened.path)
	if err != nil || bytes.Contains(data, []byte("restricted")) || bytes.Contains(data, []byte("服务端")) {
		t.Fatalf("unexpected data persisted: %s, %v", data, err)
	}
}

func TestMemoryWriteFailureAndCorruptInput(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemory}); err == nil || !s.Snapshot().Enabled {
		t.Fatal("failed replacement must not publish a new state")
	}
	if _, err := Open(""); err == nil {
		t.Fatal("accepted an empty root")
	}
	for _, raw := range []string{"null", "{}", "{", `{"enabled":true,"entries":[{"content":"unfinished"}]}`} {
		dir := t.TempDir()
		path := filepath.Join(dir, "memory.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir); err == nil {
			t.Fatalf("accepted corrupt input %q", raw)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != raw {
			t.Fatal("open changed corrupt storage")
		}
	}
}

func TestNormalizedDuplicatesAndEditConflictAreScopeLocal(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	save := contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: "p", Content: "文档使用 Go"}
	if err := s.Edit(save); err != nil {
		t.Fatal(err)
	}
	save.Content = "文档使用　ＧＯ 。"
	if err := s.Edit(save); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 1 {
		t.Fatalf("same-scope duplicates: %+v", got)
	}
	save.ProjectID = ""
	if err := s.Edit(save); err != nil {
		t.Fatal(err)
	}
	save.ProjectID, save.Content = "p", "文档使用 Rust"
	if err := s.Edit(save); err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot().Entries
	save.ID, save.Content = before[0].ID, "文档使用 go!"
	save.Expected = save.Version(before)
	if err := s.Edit(save); !errors.Is(err, errDuplicate) {
		t.Fatal("editing over another ID should report a conflict")
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 3 || !slices.Equal(got, before) {
		t.Fatalf("conflict changed entries: %+v", got)
	}
	if err := editCurrent(s, contracts.EditMemory{Action: contracts.DeleteMemory, ProjectID: "p", ID: before[2].ID}); err != nil {
		t.Fatal(err)
	}
	if got := s.Recall(contracts.Session{ID: "new", ProjectID: "p"}, "Go"); !strings.Contains(got, before[1].ID) || strings.Contains(got, before[2].ID) {
		t.Fatalf("wrong copy after deletion: %q", got)
	}
}

func TestOpenRejectsDuplicateFactsWithoutRewritingTheFile(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, fact := range []string{"编辑器使用 Vim", "编辑器使用 Emacs"} {
		if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: fact}); err != nil {
			t.Fatal(err)
		}
	}
	state := s.Snapshot()
	state.Entries[0].Content = "编辑器使用 VIM。"
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); !errors.Is(err, errDuplicate) {
		t.Fatal("same fact under two IDs would survive deletion of one ID")
	}
	if got, err := os.ReadFile(s.path); err != nil || !bytes.Equal(got, data) {
		t.Fatal("failed open changed the file")
	}
}

func TestRestrictedIsOnlyForRemoteProjection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "memory.json")
	state := contracts.MemoryState{Restricted: true, Enabled: true, Entries: []contracts.MemoryEntry{}}
	data, err := json.Marshal(state.Clone())
	if err != nil || !bytes.Contains(data, []byte(`"restricted":true`)) {
		t.Fatalf("missing restriction on wire: %s, %v", data, err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(root)
	if err != nil || s.Snapshot().Restricted {
		t.Fatalf("disk overrode access: %v", err)
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemory}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte("restricted")) {
		t.Fatalf("projected access persisted: %s, %v", data, err)
	}
}

func TestConcurrentMemoryEditsAndReads(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			content := fmt.Sprintf("Renderer preference %d", i)
			if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: content}); err != nil {
				t.Error(err)
				return
			}
			s.Snapshot().Entries[0].Content = "foreign mutation"
			if s.Recall(contracts.Session{ID: "test"}, "Renderer") == "" {
				t.Error("read missed committed entries")
			}
		})
	}
	wg.Wait()
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Snapshot().Entries; len(got) != 12 || !slices.Equal(got, s.Snapshot().Entries) {
		t.Fatalf("lost concurrent updates: %+v", got)
	}
}

func TestMemoryEditAfterClockRollbackRemainsReadable(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: "I prefer blue"}); err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(5 * time.Minute)
	entry := &s.state.Entries[0]
	entry.CreatedAt, entry.UpdatedAt = future, future
	if err = editCurrent(s, contracts.EditMemory{Action: contracts.SaveMemory, ID: entry.ID, Content: "I prefer green"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Snapshot().Entries[0]
	if got.Content != "I prefer green" || got.UpdatedAt.Before(future) {
		t.Fatalf("invalid memory after rollback: %+v", got)
	}
}

func editCurrent(s *Service, cmd contracts.EditMemory) error {
	cmd.Expected = cmd.Version(s.Snapshot().Entries)
	return s.Edit(cmd)
}

func TestStaleMemoryCommandsCannotChangeNewerEntries(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, ProjectID: "p", Content: "I prefer blue"}); err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot().Entries
	change := contracts.EditMemory{Action: contracts.SaveMemory, ID: before[0].ID, ProjectID: "p", Content: "I prefer green"}
	if err := editCurrent(s, change); err != nil {
		t.Fatal(err)
	}
	change.Content = "I prefer red"
	for _, cmd := range []contracts.EditMemory{
		change,
		{Action: contracts.DeleteMemory, ID: change.ID, ProjectID: "p"},
		{Action: contracts.ClearMemory, ProjectID: "p"},
		{Action: contracts.ClearAllMemory},
	} {
		if err := s.Edit(cmd); !errors.Is(err, errChanged) {
			t.Fatalf("missing version for %s: %v", cmd.Action, err)
		}
		cmd.Expected = cmd.Version(before)
		if err := s.Edit(cmd); !errors.Is(err, errChanged) {
			t.Fatalf("stale %s: %v", cmd.Action, err)
		}
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 1 || got[0].Content != "I prefer green" {
		t.Fatalf("stale operation changed memory: %+v", got)
	}
	clear := contracts.EditMemory{Action: contracts.ClearMemory, ProjectID: "p"}
	clear.Expected = clear.Version(s.Snapshot().Entries)
	if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: "I prefer coffee"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(clear); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 1 || got[0].Content != "I prefer coffee" {
		t.Fatalf("cross-scope clear: %+v", got)
	}
}
