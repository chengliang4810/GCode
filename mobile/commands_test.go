package main

import (
	"context"
	"errors"
	"gcode/internal/i18n"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// 停止一个正在跑的 run 是对话页的入口：手机只发一条 message.stop，宿主把
// run 记成用户停止并结算，正文全部留在原处（polish.md §4 的「停止」行）。
func TestStoppingARunFromThePhoneSettlesItOnTheHost(t *testing.T) {
	phone := phoneOnRelay(t)
	rows := phone.sessions()
	if len(rows) == 0 {
		t.Fatal("the host sent no conversations")
	}
	session, ok := phone.session(rows[0].ID)
	if !ok {
		t.Fatalf("the host's list does not hold %q", rows[0].ID)
	}
	if err := phone.watch(session.ID); err != nil {
		t.Fatalf("open the conversation: %v", err)
	}
	eventually(t, 10*time.Second, "the conversation's transcript", func() bool {
		return len(phone.transcript(session.ID)) > 0
	})
	before := len(phone.transcript(session.ID))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := phone.sendRequest(ctx, contracts.SendMessage{SessionID: session.ID, RequestID: "mobile:stop", Text: "keep working until I stop you", ProjectID: session.ProjectID}); err != nil {
		t.Fatalf("send through the relay: %v", err)
	}
	eventually(t, 10*time.Second, "the host to start the turn", func() bool {
		running, _ := phone.runState(session.ID)
		return running
	})

	if err := phone.stopRun(ctx, session.ID); err != nil {
		t.Fatalf("stop the run: %v", err)
	}
	eventually(t, 10*time.Second, "the host to settle the stopped run", func() bool {
		running, _ := phone.runState(session.ID)
		return !running
	})
	// 停止只结束这一轮：会话与正文都还在，屏幕上不会突然变空。
	if got := phone.transcript(session.ID); len(got) < before {
		t.Fatalf("stopping dropped the transcript: %d rows, was %d", len(got), before)
	}
	if _, problem := phone.state(); problem != nil {
		t.Fatalf("stopping reported a problem: %v", problem)
	}
	// 宿主侧记录确实结算成用户停止，而不是仍在跑或者自然跑完。
	eventually(t, 10*time.Second, "the host's run record to name the user stop", func() bool {
		phone.mu.Lock()
		defer phone.mu.Unlock()
		for _, run := range phone.mirror.state.Runs {
			if run.SessionID != session.ID {
				continue
			}
			if run.Status == contracts.RunStatusInterrupted && run.FinishReason == contracts.FinishReasonUserStop {
				return true
			}
		}
		return false
	})
}

// 停止不存在的会话/未连接时给的是可翻译的失败，而不是英文原文。
func TestStopWithoutAConnectionExplainsItself(t *testing.T) {
	phone := newLink()
	err := phone.stopRun(context.Background(), "s1")
	if err == nil {
		t.Fatal("stopping without a connection succeeded")
	}
	var failure *failure
	if !errors.As(err, &failure) {
		t.Fatalf("the stop error is not a translatable failure: %v", err)
	}
	if !strings.Contains(err.Error(), "Not connected") {
		t.Fatalf("error = %v", err)
	}
}

func TestDraftDoesNotCreateAConversationUntilFirstSend(t *testing.T) {
	phone := phoneOnRelay(t)
	a := newApp()
	a.link = phone
	before := len(phone.sessions())

	a.create()
	if !a.drafting || a.openSession != "" || a.screen != screenTranscript {
		t.Fatal("new conversation did not open a draft")
	}
	a.back()
	a.create()
	if got := len(phone.sessions()); got != before {
		t.Fatalf("opening drafts changed the number of host conversations from %d to %d", before, got)
	}

	const text = "Summarize the workspace"
	a.composerPosition().draftSignal().Set(text)
	a.send("")
	id := a.openSession
	if a.drafting || id == "" || a.notice != "" {
		t.Fatalf("first send left draft=%t, session=%q, notice=%q", a.drafting, id, a.notice)
	}
	if row, ok := phone.session(id); !ok || row.Title != text || row.TitlePlaceholder {
		t.Fatalf("host did not create and name the conversation from the first message: %+v", row)
	}
	if got := len(phone.sessions()); got != before+1 {
		t.Fatalf("the list holds %d conversations, want %d", got, before+1)
	}
}

func TestRepeatedFirstSendResolvesToOneConversation(t *testing.T) {
	phone := phoneOnRelay(t)
	before := len(phone.sessions())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	send := contracts.SendMessage{RequestID: "mobile-test-first-send", Text: "Hello once"}
	first, err := phone.sendFirst(ctx, send)
	if err != nil {
		t.Fatal(err)
	}
	second, err := phone.sendFirst(ctx, send)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || first != second || len(phone.sessions()) != before+1 {
		t.Fatalf("retry resolved to %q and %q with %d conversations, want one new conversation", first, second, len(phone.sessions()))
	}
}

// 连接消失时，正在等新建结果的屏幕上不该干等到租约超时：等待立刻以可翻译的
// 失败结束。
func TestCreateEndsWhenTheConnectionGoesAway(t *testing.T) {
	phone := newLink()
	wait := &createWait{requestID: "create-test", result: make(chan createResult, 1)}
	phone.createWait = wait
	phone.abortCreateLocked()
	result := <-wait.result
	if result.err == nil {
		t.Fatal("the create ended without a failure")
	}
	if _, ok := result.err.(*failure); !ok {
		t.Fatalf("the create failure is not translatable: %v", result.err)
	}
	if phone.createWait != nil {
		t.Fatal("the aborted create is still waiting")
	}
}

// 对话页的停止入口只在宿主真的在跑这一轮时出现，并且把「已经在停」和「还在跑」
// 分开说，第二次点按不再发请求。
func TestTranscriptOffersStopOnlyWhileTheHostRunsATurn(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{
			"s1": {{
				ID: "m1", SessionID: "s1", Role: "assistant",
				Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "I fixed the build."}},
			}},
		},
		Runs: []contracts.Run{{ID: "run-1", SessionID: "s1", Status: contracts.RunStatusRunning, StartedAt: time.Now()}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"

	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Stop")); !ok {
		t.Fatalf("a running conversation has no stop entry: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Send")); ok {
		t.Fatal("the running conversation offers to send an empty draft")
	}
	a.conversationNavigation("s1").draftSignal().Set("Follow up")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Steer the running response")); !ok {
		t.Fatalf("no steering action: %v", tt.Texts())
	}
	a.link.mirror.state.Settings.General.ActiveTurnSendBehavior = contracts.DeliveryFollowUp
	a.hostProjectionChanged()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Queue for the next turn")); !ok {
		t.Fatalf("no queue action: %v", tt.Texts())
	}
	a.send("")
	if len(a.deviceNavigation().outbox) != 1 || a.deviceNavigation().outbox[0].send.Delivery != contracts.DeliveryFollowUp {
		t.Fatalf("wrong pending delivery: %+v", a.deviceNavigation().outbox)
	}
	a.link.mirror.state.Runs[0].Status = contracts.RunStatusStopping
	a.hostProjectionChanged()
	tt.Frame()
	if stop, ok := tt.AccessByRole(ui.RoleButton, a.t("Stopping…")); !ok || !stop.Disabled {
		t.Fatalf("a stopping conversation does not say so: %v", tt.Texts())
	}

	a.link.mirror.state.Runs[0].Status = contracts.RunStatusCompleted
	a.hostProjectionChanged()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Stop")); ok {
		t.Fatalf("a settled conversation still offers to stop: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Stopping…")); ok {
		t.Fatal("a settled conversation still has a stopping button")
	}
}

// 会话列表页的新建入口在每一个形态下都要在：它是手机创建会话的唯一路径。
func TestSessionsScreenOffersANewConversationAtEveryShape(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{
		{"portrait 360x800", 360, 800},
		{"landscape 800x360", 800, 360},
		{"tablet 800x1280", 800, 1280},
	} {
		t.Run(size.name, func(t *testing.T) {
			a := newApp()
			a.busy = true
			a.language = i18n.English
			a.screen = screenSessions
			tt := ui.NewTester(func() { a.view() }, float32(size.w), float32(size.h))
			tt.Frame()
			a.link.phase = phaseLive
			a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
			a.hostProjectionChanged()
			tt.Frame()
			if button, found := tt.AccessByRole(ui.RoleMenuButton, a.t("New")); found && !button.Disabled {
				t.Fatal("device initialization enabled creation too early")
			}
			a.finishDeviceAction()
			tt.Frame()
			if _, ok := tt.Find(a.t("Search conversations")); !ok {
				t.Fatal("missing search after connection")
			}
			homeNewMenuBox(t, tt, a)
			if _, ok := tt.AccessByRole(ui.RoleButton, a.t("New project")); ok {
				t.Fatal("the project heading still has a creation button")
			}
			if err := tt.Click(a.t("New")); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"New conversation", "New project"} {
				if _, ok := tt.AccessByRole(ui.RoleMenuItem, a.t(label)); !ok {
					t.Fatalf("missing creation menu item %q: %v", label, tt.Texts())
				}
			}
			if err := tt.Click(a.t("New conversation")); err != nil {
				t.Fatal(err)
			}
			if !a.drafting {
				t.Fatal("choosing New conversation did not open a draft")
			}
		})
	}
}

func TestMobileLongPressChoosesDeliveryOnce(t *testing.T) {
	for _, tc := range []struct {
		preference, button, item, delivery string
	}{
		{contracts.DeliverySteer, "Steer the running response", "Queue for the next turn", contracts.DeliveryFollowUp},
		{contracts.DeliveryFollowUp, "Queue for the next turn", "Steer the running response", contracts.DeliverySteer},
	} {
		t.Run(tc.delivery, func(t *testing.T) {
			a := newApp()
			a.screen, a.openSession = screenTranscript, "one"
			a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "one", Title: "Test"}}, Runs: []contracts.Run{{ID: "run", SessionID: "one", Status: contracts.RunStatusRunning, StartedAt: time.Now()}}}
			a.link.mirror.state.Settings.General.ActiveTurnSendBehavior = tc.preference
			draft := a.conversationNavigation("one").draftSignal()
			draft.Set("Only this message")
			tt := build(t, a)
			bottom := float32(48)
			if tc.delivery == contracts.DeliverySteer {
				bottom = 320
			}
			tt.SetInsets(24, 0, bottom, 0)
			tt.Frame()
			open := func() {
				t.Helper()
				button, ok := tt.AccessByRole(ui.RoleButton, a.t(tc.button))
				if !ok {
					t.Fatalf("send missing: %v", tt.Texts())
				}
				point := ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2}
				tt.FingerDown(point)
				tt.Advance(700 * time.Millisecond)
				tt.FingerUp(point)
				tt.Frame()
				item, ok := tt.AccessByRole(ui.RoleMenuItem, a.t("Queue for the next turn"))
				if !ok || item.Bounds.Y+item.Bounds.H > button.Bounds.Y {
					t.Fatalf("menu must open above send: found=%t item=%+v button=%+v", ok, item.Bounds, button.Bounds)
				}
				if len(a.deviceNavigation().outbox) != 0 || draft.Peek() != "Only this message" {
					t.Fatal("long press triggered a send")
				}
			}
			open()
			tt.ClickAt(ui.Point{X: 30, Y: 210})
			tt.Frame()
			open()
			if err := tt.Click(a.t(tc.item)); err != nil {
				t.Fatalf("%v: %v", err, tt.Texts())
			}
			tt.Frame()
			out := a.deviceNavigation().outbox
			if len(out) != 1 || out[0].send.Delivery != tc.delivery || out[0].send.Text != "Only this message" || a.link.mirror.state.Settings.General.ActiveTurnSendBehavior != tc.preference {
				t.Fatalf("pending=%+v", out)
			}
		})
	}
}
