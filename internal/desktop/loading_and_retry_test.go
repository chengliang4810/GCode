package desktop

import (
	"context"
	"slices"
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
		a.now = c.Now
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 700)
	// The panes read the app clock for the delay, so it has to be the frame's
	// clock for Advance to mean anything.
	delete(a.state.Messages, firstID)
	delete(a.sessionDetailsLoading, firstID)
	delete(a.sessionDetailsLoadingSince, firstID)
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

// recordingService keeps the commands the UI dispatches while delegating every
// call to the fixture backend.
type recordingService struct {
	contracts.Service
	executed []contracts.Command
}

func (s *recordingService) Execute(ctx context.Context, cmd contracts.Command) error {
	s.executed = append(s.executed, cmd)
	return s.Service.Execute(ctx, cmd)
}

func retryFixture(t *testing.T, status string) (*App, *recordingService, contracts.Message) {
	t.Helper()
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	recorder := &recordingService{Service: a.service}
	a.service = recorder
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == firstID {
			a.state.Sessions[i].LastOutcome = status
		}
	}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "audit-run", SessionID: firstID, Status: status, StartedAt: time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)})
	return a, recorder, activityMessage(a)
}

// The footer offers a retry only for the reply whose own turn failed or was
// interrupted, and the click dispatches the engine's idempotent retry.
func TestRetryFooterDispatchesRetryForFailedReply(t *testing.T) {
	for _, status := range []string{runStatusFailed, runStatusInterrupted} {
		t.Run(status, func(t *testing.T) {
			a, recorder, message := retryFixture(t, status)
			firstID := a.state.Sessions[0].ID
			a.palette = design.Palette("gcode-light", false)
			tt := transcriptTester(t, a, &message, 760, 900, false)
			if _, ok := tt.Find("Retry response"); !ok {
				t.Fatalf("a %s reply has no retry action: %v", status, tt.Texts())
			}
			if err := tt.Click("Retry response"); err != nil {
				t.Fatal(err)
			}
			if len(recorder.executed) != 1 {
				t.Fatalf("retry dispatched %d commands", len(recorder.executed))
			}
			if got := recorder.executed[0]; got.Kind != "message.retry" || got.SessionID != firstID {
				t.Fatalf("retry dispatched %+v", got)
			}
		})
	}
}

// A completed reply keeps the footer it always had: copy and the date.
func TestRetryFooterAbsentForCompletedReply(t *testing.T) {
	a, recorder, message := retryFixture(t, "completed")
	a.palette = design.Palette("gcode-light", false)
	tt := transcriptTester(t, a, &message, 760, 900, false)
	if tt.HasText("Retry response") {
		t.Fatal("a completed reply offers a retry")
	}
	if err := tt.Click("Copy message"); err != nil {
		t.Fatal(err)
	}
	if len(recorder.executed) != 0 {
		t.Fatalf("the completed footer dispatched %+v", recorder.executed)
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
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "live-run", SessionID: a.sessionID, Status: runStatusRunning, StartedAt: time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)})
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
	snapshot.Runs[len(snapshot.Runs)-1].Status = runStatusStopping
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
