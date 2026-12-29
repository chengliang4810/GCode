package desktop

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// A detail load that settles inside the reveal delay keeps the resting layout,
// so a cached or fast switch never flashes a spinner.
func TestLoadingPlaceholderWaitsForTheRevealDelay(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 700)
	delete(a.state.Messages, firstID)
	delete(a.loadingSince, firstID)
	a.markSessionDetailsLoading([]string{firstID})
	tt.Frame()
	if tt.HasText("Loading conversation…") {
		t.Fatal("a fresh load showed its spinner before the reveal delay")
	}
	tt.Advance(100 * time.Millisecond)
	if tt.HasText("Loading conversation…") {
		t.Fatal("the loading state appeared before the reveal delay")
	}
	tt.Advance(100 * time.Millisecond)
	if !tt.HasText("Loading conversation…") {
		t.Fatalf("the loading state never appeared after the reveal delay: %v", tt.Texts())
	}
	// The settled load leaves the pane as it was.
	a.sessionDetailsLoaded(firstID)
	tt.Frame()
	if tt.HasText("Loading conversation…") {
		t.Fatal("a settled load kept the loading state")
	}
}

func settledReply(t *testing.T, status string) (*App, contracts.Message) {
	t.Helper()
	path := t.TempDir()
	if err := os.WriteFile(filepath.Join(path, "note.md"), []byte("Review complete."), 0600); err != nil {
		t.Fatal(err)
	}
	paused := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	a := projectApp(t, path, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"note\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"note.md\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			return
		case 2:
			if status == contracts.RunStatusFailed {
				http.Error(w, "cannot continue", http.StatusBadRequest)
				return
			}
			if status == contracts.RunStatusInterrupted {
				close(paused)
				select {
				case <-r.Context().Done():
				case <-release:
				}
				return
			}
		}
		completeChat(w, r)
	})
	t.Cleanup(func() { close(release) })
	id := a.state.Sessions[0].ID
	a.selectSession(id)
	desktopExecute(t, a.service, contracts.SendMessage{SessionID: id, Text: "Read note.md"})
	if status == contracts.RunStatusInterrupted {
		select {
		case <-paused:
		case <-time.After(10 * time.Second):
			t.Fatal("follow-up model request did not start")
		}
		state, err := a.service.Snapshot(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		desktopExecute(t, a.service, contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(state, id)})
	}
	snapshot := awaitDesktopSnapshot(t, a.service, id, func(state contracts.Snapshot) bool { return state.Sessions[0].LastOutcome == status })
	a.apply(snapshot)
	for _, message := range snapshot.Messages[id] {
		if message.Role == "assistant" && message.TurnID != "" {
			return a, message
		}
	}
	t.Fatal("no assistant reply after the model read note.md")
	return nil, contracts.Message{}
}

// The footer offers a retry only for the reply whose own turn failed or was
// interrupted, and the click dispatches the engine's idempotent retry.
func TestRetryFooterDispatchesRetryForFailedReply(t *testing.T) {
	for _, status := range []string{contracts.RunStatusFailed, contracts.RunStatusInterrupted} {
		t.Run(status, func(t *testing.T) {
			a, message := settledReply(t, status)
			firstID := a.state.Sessions[0].ID
			a.palette = design.Palette("gcode-light", false)
			tt := transcriptTester(t, a, &message, 760, 900, false)
			if _, ok := tt.Find("Retry response"); !ok {
				t.Fatalf("a %s reply has no retry action: %v", status, tt.Texts())
			}
			models := a.state.Models
			a.state.Models = nil
			a.publishTranscriptUpdates()
			tt.Frame()
			if retry, ok := tt.AccessByRole(ui.RoleButton, "Retry response"); !ok || !retry.Disabled {
				t.Fatal("retry enabled without a model")
			}
			a.state.Models = models
			a.publishTranscriptUpdates()
			tt.Frame()
			if err := tt.Click("Retry response"); err != nil {
				t.Fatal(err)
			}
			finished := awaitDesktopSnapshot(t, a.service, firstID, func(state contracts.Snapshot) bool { return state.Sessions[0].LastOutcome == "completed" })
			if len(finished.Runs) != 2 || finished.Runs[0].SessionID != firstID || finished.Runs[1].SessionID != firstID {
				t.Fatal("retry must run exactly once in the same session")
			}

		})
	}
}

// A completed reply keeps the footer it always had: copy and the date.
func TestRetryFooterAbsentForCompletedReply(t *testing.T) {
	a, message := settledReply(t, "completed")
	a.palette = design.Palette("gcode-light", false)
	tt := transcriptTester(t, a, &message, 760, 900, false)
	if tt.HasText("Retry response") {
		t.Fatal("a completed reply offers a retry")
	}
	if err := tt.Click("Copy message"); err != nil {
		t.Fatal(err)
	}
	if len(desktopSnapshot(t, a.service, a.sessionID).Runs) != 1 {
		t.Fatal("copying a completed reply started a retry")
	}
}

// A stop request already sent is the button's own label, so the reader sees
// that the run is stopping before it ends.
func TestStoppingLabelReflectsPendingStop(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.palette = design.Palette("gcode-light", false)
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == a.sessionID {
			a.state.Sessions[i].Status = contracts.Working
		}
	}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "live-run", SessionID: a.sessionID, Status: contracts.RunStatusRunning, StartedAt: time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 700)
	if !tt.HasText("Stop response") {
		t.Fatalf("a running turn lost its stop action: %v", tt.Texts())
	}
	snapshot := a.state
	snapshot.Revision++
	snapshot.Runs = slices.Clone(snapshot.Runs)
	snapshot.Runs[len(snapshot.Runs)-1].Status = contracts.RunStatusStopping
	a.apply(snapshot)
	tt.Frame()
	if !tt.HasText("Stopping…") {
		t.Fatalf("the stop action did not report the pending stop: %v", tt.Texts())
	}
	if tt.HasText("Stop response") {
		t.Fatal("the stop action still asks for a stop that was already sent")
	}
	if button, ok := tt.AccessByRole(ui.RoleButton, "Stopping…"); !ok || !button.Disabled {
		t.Fatal("the pending stop control must be disabled")
	}
}
