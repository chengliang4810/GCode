package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestGoalWaitingDetailsUseTheHostProjection(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	now := time.Now()
	recent, retry := now.Add(-time.Minute), now.Add(time.Minute)
	goal := &contracts.SessionGoal{ID: "go-1", Objective: "完成宿主检查", Status: contracts.GoalActive,
		Phase: contracts.GoalWaiting, Wait: &contracts.GoalWait{Kind: contracts.GoalWaitRetry, RetryAt: &retry},
		LastProgressAt: &recent, LastProgress: "写入检查记录", Reason: "HTTP 504", NextAction: "核对记录"}
	tt := ui.NewTesterWith(func() {
		a.composerProgress(a.phoneTokens(), conversationStatus{Goal: goal})
	}, 320, 700, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1.5}})
	if err := tt.Click("等待自动重试: 完成宿主检查"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	progress, next := i18n.GoalTiming(i18n.Chinese, goal, now)
	for _, want := range []string{progress, next, goal.LastProgress, goal.Reason, goal.NextAction} {
		if !slices.ContainsFunc(tt.Texts(), func(text string) bool { return strings.Contains(text, want) }) {
			t.Fatalf("expanded goal omitted %q: %v", want, tt.Texts())
		}
	}
}

func TestComposerMetadataUsesTheOpenConversationAndHostUsage(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "open", ModelID: "provider/model"}},
		Models: []contracts.Model{
			{ID: "provider/unselected", Label: "Another Model"},
			{ID: "provider/model", Label: "Selected Model"},
		},
	}
	if err := a.link.mirror.adoptDomain(contracts.DomainContextUsage, []byte(`{
		"open":{"tokens":387000,"window":500000},
		"another":{"tokens":42000,"window":42000}
	}`)); err != nil {
		t.Fatal(err)
	}
	a.screen = screenTranscript
	a.openSession = "open"
	tt := build(t, a)
	for _, label := range []string{"Selected Model", "387K / 500K"} {
		if !tt.HasText(label) {
			t.Fatalf("composer missing %q: %v", label, tt.Texts())
		}
	}
	usageLabel := a.t("Context usage") + " 387K / 500K"
	if _, ok := tt.AccessByRole(ui.RoleButton, usageLabel); !ok {
		t.Fatalf("composer context is not accessible as %q", usageLabel)
	}
	if tt.HasText("Another Model") || tt.HasText("42K / 42K") {
		t.Fatalf("composer included another conversation's metadata: %v", tt.Texts())
	}
	if err := tt.Click(usageLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"Used tokens", "387000", "Context window", "500000"} {
		if !tt.HasText(label) {
			t.Fatalf("context panel missing %q: %v", label, tt.Texts())
		}
	}
	a.chatPanelOpen.Set(false)
	a.link.mirror.state.ContextUsage = nil
	a.hostProjectionChanged()
	tt.Frame()
	if tt.HasText(a.t("Context usage")) {
		t.Fatalf("the host did not supply usage: %v", tt.Texts())
	}
}

func TestComposerModelPickerUsesTheHostSelection(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen, a.openSession = screenTranscript, "s1"
	a.link.phase = phaseLive
	state := &a.link.mirror.state
	state.Sessions = []contracts.Session{{ID: "s1", Title: "Conversation", ModelID: "provider/first"}}
	state.Models = []contracts.Model{{ID: "provider/first", Label: "First model"}, {ID: "provider/next", Label: "Next model"}}
	tt := build(t, a)
	if err := tt.Click("First model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	first, found := tt.AccessByRole(ui.RoleRadio, "First model")
	if !found || !first.Checked {
		t.Fatalf("the picker did not mark the model selected by the host: %+v", first)
	}
	next, found := tt.AccessByRole(ui.RoleRadio, "Next model")
	if !found || next.Checked || next.Disabled {
		t.Fatalf("the picker did not offer the other configured model: %+v", next)
	}
	tt.ClickAt(ui.Point{X: next.Bounds.X + next.Bounds.W/2, Y: next.Bounds.Y + next.Bounds.H/2})
	tt.Frame()
	tt.Advance(time.Second)
	if a.chatPanelOpen.Get() {
		t.Fatal("tapping the configured model did not close the sheet")
	}
	if state.Sessions[0].ModelID != "provider/first" {
		t.Fatal("the client changed its projection before the host answered")
	}
	// A real host settles selection by sending a new session projection.
	state.Sessions[0].ModelID = "provider/next"
	a.hostProjectionChanged()
	tt.Frame()
	if _, found := tt.AccessByRole(ui.RoleButton, "Next model"); !found {
		t.Fatal("footer did not follow the host's updated selection")
	}
}

func TestComposerOffersSendForAnAttachmentWithoutDraftText(t *testing.T) {
	a, _, _ := wideTranscript(t)
	view := a.conversationNavigation(a.openSession)
	view.attachments = []contracts.Attachment{{ID: "upload-1", Name: "notes.txt"}}
	tt := build(t, a)
	send, found := tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !found || send.Disabled || !tt.HasText("notes.txt") {
		t.Fatalf("the attachment-only message cannot be sent: %v", tt.Texts())
	}
	view.pickingAttachments = true
	view.composerChanged()
	tt.Frame()
	send, found = tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !found || !send.Disabled {
		t.Fatal("send is active before the attachment picker finishes")
	}
}

func TestComposerKeepsLineBreaksAndSendAboveTheKeyboard(t *testing.T) {
	a, _, _ := wideTranscript(t)
	position := a.conversationNavigation(a.openSession)
	tt := ui.NewTester(a.view, 360, 800)
	const keyboardTop = 536
	tt.SetInsets(38, 0, 800-keyboardTop, 0)
	label := a.t("Message the host")
	first, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || first.Bounds.H <= 0 {
		t.Fatal("missing composer input")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Type("Read the file")
	tt.Key(0, ui.KeyEnter)
	tt.Type("Check the result")
	if position.draftSignal().Peek() != "Read the file\nCheck the result" {
		t.Fatalf("Enter did not keep a newline in the draft: %q", position.draftSignal().Peek())
	}
	second, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || second.Bounds.H <= first.Bounds.H {
		t.Fatal("the second line did not gain any room")
	}
	for range 9 {
		tt.Key(0, ui.KeyEnter)
		tt.Type("More context")
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	send, sendVisible := tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !ok || !sendVisible || send.Disabled || field.Bounds.H <= 0 || field.Bounds.H > 132.5 ||
		field.Bounds.Y+field.Bounds.H > keyboardTop || send.Bounds.Y+send.Bounds.H > keyboardTop {
		t.Fatalf("a long draft should scroll with Send above the keyboard: input=%+v send=%+v", field, send)
	}
}
