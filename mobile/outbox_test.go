package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// 断线只说明事件流还没回来。屏幕上保留最后的状态，输入框仍可写，发送排进队列；
// 重连成功后队列自己出去，不需要用户再按一次发送。
func TestSendDuringAGapIsHeldAndLeavesWhenTheLinkIsBack(t *testing.T) {
	_, phone := phoneOnRelay(t)
	a := newApp()
	a.link = phone
	a.screen = screenTranscript
	a.openSession = "gap"
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "gap", Title: "Gap"}},
	}
	view := a.conversationNavigation(a.openSession)
	view.draftSignal().Set("Held during a gap")

	a.link.mu.Lock()
	a.link.phase = phaseLost
	a.link.mu.Unlock()
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Send")); !ok {
		t.Fatalf("a gap removed the send action: %v", tt.Texts())
	}

	// 屏幕重建会重置正在编辑的草稿字段，所以输入要发生在构建之后，就像用户真的
	// 在这个会话里打字再按发送。
	position := a.composerPosition()
	position.draftSignal().Set("Held during a gap")
	a.send()
	if len(a.deviceNavigation().outbox) == 0 {
		t.Fatal("send returned before holding the message")
	}
	if view.draftSignal().Peek() != "" {
		t.Fatal("the composer kept a message that was queued")
	}
	if label := a.outboxLabel(); label == "" || len(a.deviceNavigation().outbox) != 1 || a.deviceNavigation().outbox[0].send.Text != "Held during a gap" {
		t.Fatalf("message was not held: %q %+v", label, a.deviceNavigation().outbox)
	}
	if a.notice != "" {
		t.Fatalf("a gap reported itself as a failure: %q", a.notice)
	}
}

func TestOutboxFlushesInOrderOnceTheLinkIsLive(t *testing.T) {
	_, phone := phoneOnRelay(t)
	a := newApp()
	a.link = phone
	a.screen = screenTranscript
	a.deviceAddress = "first"
	session, ok := phone.session(phone.sessions()[0].ID)
	if !ok {
		t.Fatal("missing host session")
	}
	a.openSession = session.ID
	if err := phone.watch(session.ID); err != nil {
		t.Fatal(err)
	}
	if err := phone.sendRequest(t.Context(), contracts.SendRequest{
		SessionID: session.ID, RequestID: "mobile:ongoing", Text: "keep working until I stop you",
		ProjectID: session.ProjectID, DeviceID: session.DeviceID, Branch: session.Branch,
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "active task", func() bool { running, _ := phone.runState(session.ID); return running })
	defer phone.stopRun(t.Context(), session.ID)
	first := a.deviceNavigation()
	for _, text := range []string{"first", "second"} {
		a.enqueueOutgoing(first, outgoing{send: contracts.SendRequest{
			SessionID: session.ID, RequestID: "mobile:" + text, Text: text, Delivery: contracts.DeliveryFollowUp,
		}})
	}
	a.deviceAddress = "second"
	a.flushOutbox()
	if len(first.outbox) != 2 || a.outboxLabel() != "" {
		t.Fatal("other host consumed pending messages")
	}
	a.deviceAddress = "first"
	a.flushOutbox()
	if len(first.outbox) != 0 || a.notice != "" {
		t.Fatalf("undelivered messages: %+v, %q", first.outbox, a.notice)
	}
	eventually(t, 10*time.Second, "ordered messages on the host", func() bool {
		queue := phone.conversationQueueRows(session.ID)
		return len(queue) == 2 && queue[0].RequestID == "mobile:first" && queue[1].RequestID == "mobile:second" &&
			queue[0].Text == "first" && queue[1].Text == "second"
	})
}

func TestOutgoingAttachmentsStayOnOriginalDevice(t *testing.T) {
	a := newApp()
	a.deviceAddress = "first"
	first := a.deviceNavigation()
	a.deviceAddress = "second"
	a.enqueueOutgoing(first, outgoing{send: contracts.SendRequest{
		SessionID: "chat", Text: "check file", Attachments: []contracts.Attachment{{ID: "file"}},
	}})
	next := a.conversationNavigation("chat")
	next.draftSignal().Set("other host")
	first.restoreOutgoing(first.outbox[0])
	if next.draftSignal().Peek() != "other host" || len(next.attachments) != 0 {
		t.Fatal("restore changed the active host")
	}
	a.deviceAddress = "first"
	view := a.conversationNavigation("chat")
	if view.draftSignal().Peek() != "check file" || len(view.attachments) != 1 || view.attachments[0].ID != "file" {
		t.Fatal("interrupted delivery lost the original message")
	}
}

// 没有订阅可重试的时候才算“未连接”：仍然持有客户端的中断只说“正在连接”。
func TestLostLinkWithAClientReadsAsConnecting(t *testing.T) {
	a := newApp()
	_, phone := phoneOnRelay(t)
	a.link = phone
	a.link.mu.Lock()
	a.link.phase = phaseLost
	a.link.mu.Unlock()
	if got := a.link.displayPhase(); got != phaseConnecting {
		t.Fatalf("display phase = %v, want %v", got, phaseConnecting)
	}
	if a.linkText() == a.t("Disconnected.") {
		t.Fatalf("a retrying link reads as disconnected: %q", a.linkText())
	}
	a.link = newLink()
	a.link.phase = phaseLost
	if got := a.link.displayPhase(); got != phaseLost {
		t.Fatalf("an ended link display phase = %v, want %v", got, phaseLost)
	}
}
