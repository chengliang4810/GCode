package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func setSessionStatus(a *App, status contracts.SessionStatus) {
	if status == contracts.Working {
		a.state.Runs = append(a.state.Runs, contracts.Run{ID: "active", SessionID: a.sessionID, Status: contracts.RunStatusRunning})
	}
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == a.sessionID {
			a.state.Sessions[i].Status = status
		}
	}
}

// A send during a live response follows General.ActiveTurnSendBehavior: steer
// by default, queue when the user asks for it. An idle session sends directly
// whatever the setting says.
func TestActiveTurnSendFollowsTheSetting(t *testing.T) {
	core := projectCore(t, t.TempDir(), completeChat)
	for _, tc := range []struct {
		name, behavior string
		working        bool
		delivery       string
	}{
		{name: "steer by default", behavior: "", working: true, delivery: "steer"},
		{name: "queue when chosen", behavior: "follow-up", working: true, delivery: "follow-up"},
		{name: "idle sends directly", behavior: "steer", working: false, delivery: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := openTestWindow(t, core)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.General.ActiveTurnSendBehavior = tc.behavior
			if tc.working {
				setSessionStatus(a, contracts.Working)
			}
			holdDesktopJobs(t, a)
			if !a.send("A correction for the run", "") {
				t.Fatal("the send was refused")
			}
			if len(queuedOperations[contracts.SendMessage](a)) != 1 {
				t.Fatalf("dispatched %d sends, want 1", len(queuedOperations[contracts.SendMessage](a)))
			}
			command := queuedOperations[contracts.SendMessage](a)[0]
			if (tc.working && command.RunID != "active") || (!tc.working && command.RunID != "") {
				t.Fatalf("delivery=%s, target=%s", tc.delivery, command.RunID)
			}
			if got := command.Delivery; got != tc.delivery {
				t.Fatalf("delivery = %q, want %q", got, tc.delivery)
			}
		})
	}
}

func TestPendingFollowupKeepsExistingWorkingStatus(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	setSessionStatus(a, contracts.Working)
	want := a.workingDisplayFor(firstID)
	a.pendingSends = map[string]primaryPendingSend{firstID: {Queued: true}}
	if got := a.workingDisplayFor(firstID); !got.visible || got != want {
		t.Fatalf("pending followup replaced working status: %+v", got)
	}
}

// The action button names what the key will do: Stop only with an empty
// composer, and the busy send reads as the selected behavior.
func TestComposerButtonReflectsTheActiveTurnSetting(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	setSessionStatus(a, contracts.Working)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if _, ok := tt.Find("Stop response"); !ok {
		t.Fatal("an empty composer during a run must offer Stop")
	}
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("A correction")
	tt.Frame()
	if _, ok := tt.Find("Steer the running response"); !ok {
		t.Fatal("the default busy send must offer Steer")
	}
	a.state.Settings.General.ActiveTurnSendBehavior = "follow-up"
	a.syncComposerSendPreference()
	tt.Frame()
	if _, ok := tt.Find("Queue for the next turn"); !ok {
		t.Fatal("the queue setting must offer Queue")
	}
}

func TestComposerSendMenuOverridesOnlyThisMessage(t *testing.T) {
	for _, tc := range []struct {
		preference, button, item, delivery string
	}{
		{contracts.DeliverySteer, "Steer the running response", "Queue for the next turn", contracts.DeliveryFollowUp},
		{contracts.DeliveryFollowUp, "Queue for the next turn", "Steer the running response", contracts.DeliverySteer},
	} {
		t.Run(tc.delivery, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			setSessionStatus(a, contracts.Working)
			a.state.Settings.General.ActiveTurnSendBehavior = tc.preference
			a.syncComposerSendPreference()
			holdDesktopJobs(t, a)
			tt := ui.NewTester(a.View, 1320, 880)
			tt.Frame()
			if err := tt.Click("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Type("Only this message")
			tt.Frame()
			if err := tt.RightClick(tc.button); err != nil {
				t.Fatal(err)
			}
			tt.CloseMenu()
			tt.Frame()
			if len(queuedOperations[contracts.SendMessage](a)) != 0 || a.draft != "Only this message" {
				t.Fatalf("cancel changed the draft: %q", a.draft)
			}
			if err := tt.RightClick(tc.button); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem(tc.item); err != nil {
				t.Fatalf("menu %v: %v", tt.Menu(), err)
			}
			tt.Frame()
			sends := queuedOperations[contracts.SendMessage](a)
			if len(sends) != 1 || sends[0].Text != "Only this message" || sends[0].Delivery != tc.delivery || a.state.Settings.General.ActiveTurnSendBehavior != tc.preference {
				t.Fatalf("sent=%+v preference=%q", sends, a.state.Settings.General.ActiveTurnSendBehavior)
			}
		})
	}
}
