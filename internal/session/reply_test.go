package session

import (
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
)

func TestReplyRetryKeepsLiveActivityAndPriorThinking(t *testing.T) {
	started := time.Unix(100, 0)
	message := contracts.Message{ID: "assistant", Role: "assistant", Blocks: []contracts.Block{
		{Kind: "reasoning", Text: "earlier", StartedAt: started},
		{Kind: "subagent", Subagent: &contracts.Subagent{Status: "running"}},
	}}
	var reply Reply
	reply.Start(message.ID, 0)
	reply.Continue(&message)
	for range 2 {
		reply.Append(&message, agent.MessageDelta{Reasoning: " temporary", Text: "partial"}, func(contracts.Event) {})
		message.Blocks[1].Subagent.Status = "completed"
		reply.Retry(&message)
		if len(message.Blocks) != 2 || message.Blocks[0].Text != "earlier" || message.Blocks[0].StartedAt != started ||
			!message.Blocks[0].FinishedAt.IsZero() || message.Blocks[1].Subagent.Status != "completed" {
			t.Fatal("retry changed a subagent update or prior reasoning")
		}
	}
	reply.Start("another", 1)
	next := contracts.Message{ID: "another", Role: "assistant"}
	reply.Append(&next, agent.MessageDelta{Text: "next"}, func(contracts.Event) {})
	reply.Retry(&next)
	if len(next.Blocks) != 0 {
		t.Fatal("a new reply reused another reply's retry boundary")
	}
}

func TestReplyRetryRestoresCurrentRoundBoundary(t *testing.T) {
	message := contracts.Message{ID: "assistant", Role: "assistant", Blocks: []contracts.Block{
		{ID: "tool", Kind: "tool", Tool: &contracts.ToolCall{ID: "tool", Name: "read", Status: "completed"}},
		{ID: "text", Kind: "text", Text: "previous round"},
	}}
	var reply Reply
	reply.Start(message.ID, 0)
	reply.Continue(&message)
	reply.Append(&message, agent.MessageDelta{Text: " partial"}, func(contracts.Event) {})
	if got := message.Blocks[1].Text; got != "previous round partial" {
		t.Fatalf("current round was not appended: %q", got)
	}
	reply.Retry(&message)
	if len(message.Blocks) != 2 || message.Blocks[0].Tool == nil || message.Blocks[1].Text != "previous round" {
		t.Fatalf("retry discarded or leaked blocks: %+v", message.Blocks)
	}
	if !message.Streaming {
		t.Fatal("retry did not resume streaming")
	}
	reply.Append(&message, agent.MessageDelta{Text: " recovered", Reasoning: "thinking"}, func(contracts.Event) {})
	if len(message.Blocks) != 3 || message.Blocks[1].Text != "previous round recovered" || message.Blocks[2].Kind != "reasoning" || message.Blocks[2].Text != "thinking" {
		t.Fatalf("retry stream did not continue from the boundary: %+v", message.Blocks)
	}
}
