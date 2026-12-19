package engine

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestOneSessionStreamsDuringAnotherSessionSave(t *testing.T) {
	t.Run("commit", func(t *testing.T) { streamDuringSave(t, false) })
	t.Run("rollback", func(t *testing.T) { streamDuringSave(t, true) })
}

func streamDuringSave(t *testing.T, fail bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	send := make(chan struct{})
	finish := make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		part := func(text string) {
			sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": text}}}})
			w.(http.Flusher).Flush()
		}
		part("first")
		select {
		case <-send:
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		}
		part(" second")
		select {
		case <-finish:
		case <-r.Context().Done():
			return
		case <-ctx.Done():
			return
		}
		sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newSession := func() contracts.Session {
		if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
			t.Fatal(err)
		}
		next, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return next.Sessions[0]
	}
	saving, active := newSession(), newSession()
	events, err := core.Subscribe(ctx, active.ID, saving.ID)
	if err != nil {
		t.Fatal(err)
	}
	<-events
	if err = core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{SessionID: active.ID, Text: "Reply", ModelID: "goal/model"}}); err != nil {
		t.Fatal(err)
	}
	waitText := func(text string) {
		t.Helper()
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					t.Fatal("subscription closed")
				}
				if ev.SessionID == active.ID && ev.Kind == contracts.EventMessageDelta && ev.Text == text {
					return
				}
			case <-ctx.Done():
				t.Fatalf("missing delta %q", text)
			}
		}
	}
	waitText("first")
	if fail {
		core.mu.Lock()
		err := core.persistLocked(active.ID)
		core.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	}

	started, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	defer resume()
	saved := make(chan error, 1)
	blockedPath := t.TempDir()
	go func() {
		if fail {
			err := core.mutate(ctx, mutationScope{sessionID: saving.ID}, func(tx *mutation) error {
				return core.withStateUnlocked(true, func() error {
					close(started)
					<-release
					return os.WriteFile(blockedPath, []byte("write"), 0600)
				})
			})
			if err == nil {
				saved <- fmt.Errorf("write to a directory succeeded")
				return
			}
			saved <- nil
			return
		}
		core.mu.Lock()
		defer core.mu.Unlock()
		err := core.holdPersistenceLocked(saving.ID, true, started, release)
		if err == nil {
			if _, dirty := core.journal.Dirty[active.ID]; !dirty {
				saved <- fmt.Errorf("newer text lost its pending write")
				return
			}
			disk, readErr := core.journal.Read(active, core.journal.Records[active.ID])
			err = readErr
			if err == nil && lastReplyText(disk.Messages) != "first" {
				err = fmt.Errorf("in-flight save mixed revisions: %q", lastReplyText(disk.Messages))
			}
		}
		saved <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(send)
	waitText(" second")
	live, err := core.Snapshot(ctx, active.ID)
	if err != nil || lastReplyText(live.Messages[active.ID]) != "first second" {
		t.Fatalf("live snapshot: %q %v", lastReplyText(live.Messages[active.ID]), err)
	}
	resume()
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if fail {
		core.mu.Lock()
		revision := core.state.Revision
		err := core.persistLocked()
		disk, readErr := core.journal.Read(active, core.journal.Records[active.ID])
		core.mu.Unlock()
		if revision < live.Revision || err != nil || readErr != nil || lastReplyText(disk.Messages) != "first second" {
			t.Fatalf("rollback lost streamed progress: revision=%v want >=%v disk=%q save=%v read=%v", revision, live.Revision, lastReplyText(disk.Messages), err, readErr)
		}
	}
	close(finish)
	settled := waitIdle(t, core, active.ID)
	if text := lastReplyText(settled.Messages[active.ID]); text != "first second" {
		t.Fatalf("after save: %q", text)
	}
}

func lastReplyText(messages []contracts.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != "assistant" {
			continue
		}
		for _, b := range messages[i].Blocks {
			if b.Kind == "text" {
				return b.Text
			}
		}
	}
	return ""
}
