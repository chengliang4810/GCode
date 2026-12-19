package engine

import (
	"bytes"
	"context"
	"gcode/internal/resources"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestHookTranscriptCacheIsReleasedAfterConversationDeletion(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	sid := core.state.Sessions[0].ID
	core.mu.Lock()
	if err := core.journal.EnsureLoaded(sid); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.journal.Transcripts[sid].History = []model.Message{{Role: "user", Text: "retained text"}}
	if err := core.persistLocked(sid); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()
	path, err := core.writeHookTranscript(sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	env, err := resources.HookEnvironmentFile(core.storage.Directory(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env, []byte("export FEATURE=on\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: sid}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	_, cached := core.hookFiles[sid]
	core.mu.Unlock()
	if cached {
		t.Fatal("deleted conversation remains pinned by hook transcript cache")
	}
	core.mu.Lock()
	encoded := core.journal.Cached(sid)
	core.mu.Unlock()
	if encoded {
		t.Fatal("deleted conversation remains pinned by encoding cache")
	}
	waitSessionCleanup(t, core)
	if _, err := os.Stat(env); !os.IsNotExist(err) {
		t.Fatalf("deleted conversation retained hook environment: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("deleted conversation retained hook transcript: %v", err)
	}
}

func TestHookTranscriptCleanupLeavesUnownedFiles(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	session := core.state.Sessions[0]
	core.mu.Unlock()
	path := filepath.Join(core.storage.Directory(), "sessions", session.ID, "hook-transcript.jsonl")
	for name, content := range map[string]string{
		"foreign":   `{"sessionId":"other","uuid":"other-0"}`,
		"malformed": `{"sessionId":`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := core.removeHookTranscript(session); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != content {
				t.Fatalf("unowned transcript changed: %v", err)
			}
		})
	}
}

func TestHookTranscriptRebuildsAfterExternalChange(t *testing.T) {
	for _, kind := range []string{"delete", "truncate", "replace"} {
		t.Run(kind, func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
				t.Fatal(err)
			}
			sid := core.state.Sessions[0].ID
			defer pinSessionView(t, core, sid)()
			core.journal.Transcripts[sid].History = []model.Message{{Role: "user", Text: "first"}}
			path, err := core.writeHookTranscript(sid, nil)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "delete":
				err = os.Remove(path)
			case "truncate":
				err = os.WriteFile(path, nil, 0600)
			case "replace":
				other := path + ".replacement"
				if err = os.WriteFile(other, []byte("not a transcript\n"), 0600); err == nil {
					err = os.Remove(path)
				}
				if err == nil {
					err = os.Rename(other, path)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			core.journal.Transcripts[sid].History = append(core.journal.Transcripts[sid].History, model.Message{Role: "assistant", Text: "second"})
			if _, err = core.writeHookTranscript(sid, nil); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || bytes.Count(data, []byte("\n")) != 2 || !bytes.Contains(data, []byte("first")) || !bytes.Contains(data, []byte("second")) || bytes.Contains(data, []byte("not a transcript")) {
				t.Fatalf("changed export was appended instead of rebuilt: %s %v", data, err)
			}
		})
	}
}

func TestHookTranscriptReusesUnchangedAndAppendsOnlyNewRecords(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	sid := core.state.Sessions[0].ID
	defer pinSessionView(t, core, sid)()
	core.journal.Transcripts[sid].History = []model.Message{{Role: "user", Text: "first"}}
	path, err := core.writeHookTranscript(sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	anchor := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, anchor, anchor); err != nil {
		t.Fatal(err)
	}
	// The externally changed stamp requires one safe full replacement.
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	first, _ := os.Stat(path)
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := os.Stat(path)
	if !os.SameFile(first, unchanged) || !first.ModTime().Equal(unchanged.ModTime()) {
		t.Fatal("unchanged export rewrote the transcript")
	}
	core.journal.Transcripts[sid].History = append(core.journal.Transcripts[sid].History, model.Message{Role: "assistant", Text: "second"})
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	appended, _ := os.Stat(path)
	data, err := os.ReadFile(path)
	if err != nil || !os.SameFile(first, appended) || bytes.Count(data, []byte("\n")) != 2 {
		t.Fatalf("append replaced or duplicated records: %s %v", data, err)
	}
	core.journal.Transcripts[sid].History[0].Text = "revised"
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if !bytes.Contains(data, []byte("revised")) || bytes.Contains(data, []byte("first")) {
		t.Fatalf("changed prefix was not replaced: %s", data)
	}
	core.journal.Transcripts[sid].History = core.journal.Transcripts[sid].History[:1]
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if bytes.Count(data, []byte("\n")) != 1 {
		t.Fatalf("shortened history was appended: %s", data)
	}
	core.providers = []model.Provider{{APIKey: "revised"}}
	if _, err := core.writeHookTranscript(sid, nil); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if bytes.Contains(data, []byte("revised")) {
		t.Fatal("new credentials did not invalidate prior redaction")
	}
}

func TestHookTranscriptUsesExistingBoundDirectory(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	firstRoot := core.storage.Directory()
	storeTestMessage(t, core, session.ID, "original transcript")
	secondRoot := filepath.Join(home, "next-runtime")
	if err := core.storage.RequestDirectory(secondRoot); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	defer core.Close()
	defer pinSessionView(t, core, session.ID)()
	directory := filepath.Join(firstRoot, "sessions", session.ID)
	for _, text := range []string{"first export", "replaced export"} {
		core.mu.Lock()
		core.journal.Transcripts[session.ID].History = []model.Message{{Role: "user", Text: text}}
		core.mu.Unlock()
		path, err := core.writeHookTranscript(session.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if path != filepath.Join(directory, "hook-transcript.jsonl") {
			t.Fatalf("historical transcript followed the active root: %q", path)
		}
		content, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(content, []byte(text)) {
			t.Fatalf("transcript was not atomically replaced: %s, %v", content, err)
		}
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".transcript-") {
			t.Fatal("transcript export left a temporary file")
		}
	}
	retained := directory + ".retained"
	if err := os.Rename(directory, retained); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(retained, directory)
	if _, err := core.writeHookTranscript(session.ID, nil); err == nil {
		t.Fatal("missing historical conversation directory was accepted")
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("transcript export recreated a missing historical directory")
	}
	if _, err := os.Stat(filepath.Join(secondRoot, "sessions", session.ID)); !os.IsNotExist(err) {
		t.Fatal("transcript export created a replacement under the active root")
	}
}

func TestHookTranscriptRejectsDirectorySymlinks(t *testing.T) {
	for _, name := range []string{"session directory", "sessions parent"} {
		t.Run(name, func(t *testing.T) {
			core := openStorageTestCore(t, t.TempDir())
			defer core.Close()
			if err := core.CreateSession(context.Background(), contracts.CreateSession{}); err != nil {
				t.Fatal(err)
			}
			session := core.state.Sessions[0]
			directory := filepath.Join(core.storage.Directory(), "sessions", session.ID)
			external := t.TempDir()
			protected := filepath.Join(external, "hook-transcript.jsonl")
			if name == "sessions parent" {
				directory = filepath.Dir(directory)
				protected = filepath.Join(external, session.ID, "hook-transcript.jsonl")
			}
			if err := os.MkdirAll(filepath.Dir(protected), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(protected, []byte("user-owned external transcript"), 0600); err != nil {
				t.Fatal(err)
			}
			retained := directory + ".retained"
			if err := os.Rename(directory, retained); err != nil {
				t.Fatal(err)
			}
			defer os.Rename(retained, directory)
			if err := os.Symlink(external, directory); err != nil {
				t.Skipf("directory symlink creation unavailable: %v", err)
			}
			defer os.Remove(directory)
			if _, err := core.writeHookTranscript(session.ID, nil); err == nil {
				t.Fatal("transcript export followed a directory symlink")
			}
			content, err := os.ReadFile(protected)
			if err != nil || string(content) != "user-owned external transcript" {
				t.Fatalf("transcript export changed external data: %q, %v", content, err)
			}
		})
	}
}

func TestHookTranscriptRedactsHookSecretsAcrossTextAndArguments(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	sid := core.state.Sessions[0].ID
	defer pinSessionView(t, core, sid)()
	const env = "GCODE_HOOK_TEST_AUTH"
	t.Setenv(env, "hook-runtime-test")
	core.mu.Lock()
	core.state.Settings.Hooks = []contracts.HookRule{{
		ID: "check-hook", Type: "http", Enabled: true, Event: contracts.HookUserPromptSubmit,
		AllowedEnvVars: []string{env}, Headers: map[string]string{"Authorization": "Bearer hook-header-test"},
	}}
	core.journal.Transcripts[sid].History = []model.Message{
		{Role: "user", Text: "keep visible hook-runtime-test hook-header-test"},
		{Role: "assistant", Calls: []model.Call{{ID: "id", Name: "read", Arguments: `{"path":["hook-runtime-test"],"hook-header-test":"secret"}`}}},
	}
	core.mu.Unlock()
	path, err := core.writeHookTranscript(sid, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte("keep visible")) || bytes.Contains(body, []byte("hook-runtime-test")) || bytes.Contains(body, []byte("hook-header-test")) {
		t.Fatal("hook credential retained in the exported conversation or surrounding content lost")
	}
}
