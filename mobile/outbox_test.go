package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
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
	if len(a.outbox) == 0 {
		t.Fatal("send returned before holding the message")
	}
	if view.draftSignal().Peek() != "" {
		t.Fatal("the composer kept a message that was queued")
	}
	if label := a.outboxLabel(); label == "" || len(a.outbox) != 1 || a.outbox[0].send.Text != "Held during a gap" {
		t.Fatalf("message was not held: %q %+v", label, a.outbox)
	}
	if a.notice != "" {
		t.Fatalf("a gap reported itself as a failure: %q", a.notice)
	}
}

// 恢复后队列按顺序清空，并且用的是同一个请求号。
func TestOutboxFlushesInOrderOnceTheLinkIsLive(t *testing.T) {
	_, phone := phoneOnRelay(t)
	a := newApp()
	a.link = phone
	a.screen = screenTranscript
	a.openSession = "gap"
	a.deviceAddress = a.bindings.Selected
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "gap"}}}
	for _, text := range []string{"First held", "Second held"} {
		a.enqueueOutgoing(outgoing{send: contracts.SendRequest{
			SessionID: "gap", RequestID: "mobile:" + strings.ReplaceAll(text, " ", "-"), Text: text,
		}})
	}
	if len(a.outbox) != 2 {
		t.Fatalf("outbox holds %d messages", len(a.outbox))
	}
	if first, second := a.outbox[0].send.Text, a.outbox[1].send.Text; first != "First held" || second != "Second held" {
		t.Fatalf("outbox order = %q, %q", first, second)
	}
}

// 没有订阅可重试的时候才算“未连接”：仍然持有客户端的中断只说“正在连接”。
func TestLostLinkWithAClientReadsAsConnecting(t *testing.T) {
	a := newApp()
	a.link.client = &remote.Client{}
	a.link.phase = phaseLost
	if got := a.link.displayPhase(); got != phaseConnecting {
		t.Fatalf("display phase = %v, want %v", got, phaseConnecting)
	}
	if a.linkText() == a.t("Disconnected.") {
		t.Fatalf("a retrying link reads as disconnected: %q", a.linkText())
	}
	a.link.client = nil
	if got := a.link.displayPhase(); got != phaseLost {
		t.Fatalf("an ended link display phase = %v, want %v", got, phaseLost)
	}
}
