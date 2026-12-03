package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// 停止一个正在跑的 run 是对话页的入口：手机只发一条 message.stop，宿主把
// run 记成用户停止并结算，正文全部留在原处（polish.md §4 的「停止」行）。
func TestStoppingARunFromThePhoneSettlesItOnTheHost(t *testing.T) {
	_, phone := phoneOnRelay(t)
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
	if err := phone.send(ctx, session.ID, "keep working until I stop you", session); err != nil {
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
	if _, problem, _ := phone.state(); problem != nil {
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

// 新建会话由宿主创建：手机只报一个请求，宿主把新行连同请求号发回来，手机据此
// 进入这条会话（polish.md §4 的「新建会话」行）。
func TestCreatingAConversationFromThePhoneOpensIt(t *testing.T) {
	_, phone := phoneOnRelay(t)
	before := len(phone.sessions())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := phone.createConversation(ctx, "")
	if err != nil {
		t.Fatalf("create a conversation: %v", err)
	}
	if id == "" {
		t.Fatal("the host named no conversation")
	}
	rows := phone.sessions()
	if len(rows) != before+1 {
		t.Fatalf("the list holds %d conversations, want %d: %+v", len(rows), before+1, rows)
	}
	found := false
	for _, row := range rows {
		if row.ID == id {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the new conversation %q is not in the list: %+v", id, rows)
	}

	// 进入新会话和进入任何一条一样：一条空正文，不报问题。
	if err := phone.watch(id); err != nil {
		t.Fatalf("open the new conversation: %v", err)
	}
	if _, problem, _ := phone.state(); problem != nil {
		t.Fatalf("opening the new conversation reported a problem: %v", problem)
	}
	if got := phone.transcript(id); len(got) != 0 {
		t.Fatalf("a new conversation shows %d messages", len(got))
	}
	session, ok := phone.session(id)
	if !ok || !session.TitlePlaceholder {
		t.Fatalf("the projected conversation should still have a placeholder: %+v", session)
	}
	const title = "Summarize the workspace"
	if err := phone.send(ctx, id, title, session); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "the host's first-message title", func() bool {
		row, ok := phone.session(id)
		return ok && row.Title == title && !row.TitlePlaceholder
	})
}

// 两次新建不是同一条：手机的入口每次给一个新的请求号，宿主建两条会话。
func TestCreatingTwiceMakesTwoConversations(t *testing.T) {
	_, phone := phoneOnRelay(t)
	before := len(phone.sessions())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, err := phone.createConversation(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := phone.createConversation(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("two creates named one conversation %q", first)
	}
	if got := len(phone.sessions()); got != before+2 {
		t.Fatalf("the list holds %d conversations, want %d", got, before+2)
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
	a.conversationNavigation("s1").draft = "Follow up"
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Send")); !ok {
		t.Fatalf("the composer cannot queue a nonempty draft: %v", tt.Texts())
	}

	a.link.mirror.state.Runs[0].Status = contracts.RunStatusStopping
	tt.Frame()
	if stop, ok := tt.AccessByRole(ui.RoleButton, a.t("Stopping…")); !ok || !stop.Disabled {
		t.Fatalf("a stopping conversation does not say so: %v", tt.Texts())
	}

	a.link.mirror.state.Runs[0].Status = contracts.RunStatusCompleted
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
			a.link.phase = phaseLive
			a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
			a.screen = screenSessions
			tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, size.w, size.h)
			tt.Frame()
			buttonBox(t, tt, a.t("New conversation"))
		})
	}
}
