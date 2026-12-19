package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gcode/internal/contracts"
	sessionstore "gcode/internal/session/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestSessionStorageCorpus(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	expected := map[string][]byte{}
	pixels := []byte("shared image")
	for n := 0; n < sessionstore.CacheCapacity+2; n++ {
		core.mu.Lock()
		session := newTestSession(t, core, "", fmt.Sprintf("conversation %d", n))
		core.mu.Unlock()
		path := filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal)
		var prior []byte
		for turn := range 4 {
			text := fmt.Sprintf("会话 %d，第 %d 轮。", n, turn) + strings.Repeat("正文内含换行符\n\t\\", 8192)
			core.mu.Lock()
			core.journal.AppendMessage(contracts.SendMessage{SessionID: session.ID, Text: text}.UserMessage(contracts.NewID("message"), time.Now()))
			visible := core.state.Messages[session.ID]
			input := model.Message{Role: "user", UserInput: true, Text: text, SourceText: text, InputIDs: []string{visible[len(visible)-1].ID}}
			if turn == 0 {
				input.Images = []model.Image{imageFixture(pixels)}
			}
			core.journal.Transcripts[session.ID].Append(input)
			record := sessionstore.Record{SessionID: session.ID, RootID: session.StorageRootID, Session: session, Messages: visible, History: core.journal.Transcripts[session.ID].History, Context: core.journal.Transcripts[session.ID].Context, Prompt: model.ClonePrompt(core.journal.Transcripts[session.ID].Prompt)}
			want, err := json.Marshal(record)
			if err == nil {
				err = core.persistLocked(session.ID)
			}
			core.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			expected[session.ID] = want
			body, err := os.ReadFile(path)
			if err != nil || !bytes.HasPrefix(body, prior) || len(body) == len(prior) {
				t.Fatal("journal was rewritten or did not grow", err)
			}
			if turn > 0 && bytes.Contains(body[len(prior):], []byte(fmt.Sprintf("会话 %d，第 0 轮。", n))) {
				t.Fatal("append duplicated an earlier large exchange")
			}
			prior = body
		}
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if len(core.journal.Transcripts) != 0 {
		t.Fatal("startup loaded conversation bodies")
	}
	entries, err := os.ReadDir(filepath.Join(core.storage.Directory(), "session-images"))
	if err != nil || len(entries) != 1 {
		t.Fatal("shared picture was not deduplicated", err)
	}
	for _, session := range core.state.Sessions {
		disk, err := core.journal.Read(session, core.journal.Records[session.ID])
		if err != nil {
			t.Fatal(err)
		}
		err = core.journal.ResolveImages(session.StorageRootID, &disk)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(disk)
		if err != nil || !bytes.Equal(got, expected[session.ID]) {
			t.Fatalf("reopened %s differs from the full typed conversation, got %d want %d bytes: %v", session.ID, len(got), len(expected[session.ID]), err)
		}
		delete(expected, session.ID)
	}
	if len(expected) != 0 {
		t.Fatal("conversation index lost sessions")
	}
}
