package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func TestMobileConversationFindJumpsBeyondHistoryWindowAndKeepsDraft(t *testing.T) {
	for _, tc := range []struct {
		name, language string
		width, height  int
		dark           bool
	}{
		{name: "narrow dark", language: i18n.Chinese, width: 320, height: 700, dark: true},
		{name: "wide light", language: i18n.English, width: 800, height: 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.language, a.compactMode = tc.language, true
			a.openSession, a.screen = "gate", screenTranscript
			a.link.client, a.link.historyReceived = &remote.Client{}, a.openSession
			a.link.mirror = syntheticMirror(320)
			messages := a.link.mirror.state.Messages[a.openSession]
			for i, message := range messages {
				message.Blocks[0].Text = fmt.Sprintf("History item %d", i)
			}
			const oldest = "Old NEEDLE 正文"
			const newest = "New Needle 正文"
			messages[1].TurnID = "original-turn"
			messages[1].Blocks = append(messages[1].Blocks, contracts.Block{ID: "older-work", Kind: "reasoning", Text: "Excluded needle 正文"})
			messages[2].Role, messages[2].ContinuationOf = "assistant", messages[1].ID
			messages[2].Blocks[0].Text = oldest
			messages[2].Blocks = append(messages[2].Blocks,
				contracts.Block{ID: "intervening-work", Kind: "reasoning", Text: "Other reasoning"},
				contracts.Block{ID: "old-final", Kind: "text", Text: "Final reply in the old turn"})
			messages[319].Blocks[0].Text = newest
			tt := ui.NewTester(a.view, float32(tc.width), float32(tc.height))
			tt.SetDark(tc.dark)
			tt.Frame()
			if !tt.HasText(newest) || tt.HasText(oldest) {
				t.Fatalf("initial transcript did not start at the recent window: %v", tt.Texts())
			}
			composer := a.t("Message the host")
			if err := tt.Click(composer); err != nil {
				t.Fatal(err)
			}
			const draft = "Keep this unsent draft"
			tt.Type(draft)
			position := a.conversationNavigation(a.openSession)
			position.attachments = []contracts.Attachment{{Name: "keep.txt"}}
			label := a.t("Find in conversation")
			if err := tt.Click(a.t("Conversation actions")); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			if input, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || !input.Focused {
				t.Fatalf("search field did not take focus: %+v", input)
			}
			tt.Type("NeEdLe 正文")
			checkFindStatus(t, tt, a.t("%d matches", 2))
			findButtonTap(t, tt, a.t("Next match"))
			checkFindStatus(t, tt, a.t("%d of %d matches", 1, 2))
			if match, ok := tt.AccessNamed(oldest); !ok || match.Offscreen {
				t.Fatalf("matched continuation did not scroll into view: %v", tt.Texts())
			}
			if got := a.link.history.first[a.openSession]; got != messages[1].ID {
				t.Fatalf("history window begins at %q, want the joined entry %q", got, messages[1].ID)
			}
			findButtonTap(t, tt, a.t("Previous match"))
			checkFindStatus(t, tt, a.t("%d of %d matches", 2, 2))
			if _, ok := tt.AccessNamed(newest); !ok {
				t.Fatalf("newest result did not scroll into view: %v", tt.Texts())
			}
			findButtonTap(t, tt, a.t("Next match"))
			checkFindStatus(t, tt, a.t("%d of %d matches", 1, 2))
			tt.Key(0, ui.KeyBack)
			if _, ok := tt.AccessByRole(ui.RoleTextField, label); ok || a.screen != screenTranscript {
				t.Fatal("Back did not close only the find bar")
			}
			if input, ok := tt.AccessByRole(ui.RoleTextField, composer); !ok || input.Value != draft ||
				len(position.attachments) != 1 || position.attachments[0].Name != "keep.txt" || !a.compactMode {
				t.Fatalf("closing find changed the composer or compact preference: %+v, attachments=%+v", input, position.attachments)
			}
		})
	}
}

func TestMobileConversationFindWaitsForHistoryAndRefreshesOnStream(t *testing.T) {
	a := newApp()
	a.language, a.openSession, a.screen = i18n.English, "gate", screenTranscript
	a.link.client = &remote.Client{}
	a.link.mirror = syntheticMirror(2)
	a.openConversationFind()
	tt := build(t, a)
	checkFindStatus(t, tt, a.t("Loading conversation…"))
	tt.Type("needle")
	checkFindStatus(t, tt, a.t("Loading conversation…"))
	a.link.history.watchFailed = true
	a.hostProjectionChanged()
	tt.Frame()
	checkFindStatus(t, tt, a.t("Loading conversation…"))
	a.link.historyReceived = a.openSession
	a.hostProjectionChanged()
	tt.Frame()
	checkFindStatus(t, tt, a.t("%d matches", 0))
	message := reply("live", a.openSession, "live nee")
	a.link.mirror.upsertMessage(contracts.Event{SessionID: a.openSession, Message: &message})
	a.hostProjectionChanged()
	tt.Frame()
	checkFindStatus(t, tt, a.t("%d matches", 0))
	if !a.link.mirror.appendText(contracts.Event{SessionID: a.openSession, MessageID: message.ID, BlockKind: "text", Text: "dle"}) {
		t.Fatal("fixture did not update the live reply")
	}
	a.hostProjectionChanged()
	tt.Frame()
	checkFindStatus(t, tt, a.t("%d matches", 1))
	tt.Key(0, ui.KeyEnter)
	checkFindStatus(t, tt, a.t("%d of %d matches", 1, 1))
	if match, ok := tt.AccessNamed("live needle"); !ok || match.Offscreen {
		t.Fatalf("live match is outside the viewport: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if _, ok := tt.AccessByRole(ui.RoleTextField, a.t("Find in conversation")); ok {
		t.Fatal("Escape left the find bar open")
	}
	a.openConversationFind()
	tt.Frame()
	if field, ok := tt.AccessByRole(ui.RoleTextField, a.t("Find in conversation")); !ok || field.Value != "" {
		t.Fatalf("reopening find kept the previous query: %+v", field)
	}
	a.openSession = "different-session"
	a.repaint()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, a.t("Find in conversation")); ok {
		t.Fatal("find remained open on a different conversation")
	}
}

func checkFindStatus(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if _, ok := tt.AccessByRole(ui.RoleStatus, name); !ok {
		t.Fatalf("missing search status %q: %v", name, tt.Texts())
	}
}

func findButtonTap(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	button, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok || button.Disabled || button.Bounds.W < 44 || button.Bounds.H < 44 {
		t.Fatalf("find button %q is not tappable: %+v", name, button)
	}
	x, y := button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2
	tt.FingerDown(ui.Point{X: x, Y: y})
	tt.FingerUp(ui.Point{X: x, Y: y})
}
