package hostkit

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func BenchmarkMobileFrameProjection(b *testing.B) {
	for _, tools := range []bool{false, true} {
		b.Run(fmt.Sprintf("tools=%t", tools), func(b *testing.B) {
			const id = "session"
			state := contracts.Snapshot{
				Sessions: []contracts.Session{{ID: id, Status: contracts.Working}},
				Messages: map[string][]contracts.Message{},
			}
			history := make([]contracts.Message, 0, 386)
			for i := range 193 {
				turn := fmt.Sprintf("turn-%04d", i)
				start := time.Unix(1740000000+int64(i)*10, 0).UTC()
				end := start.Add(2300 * time.Millisecond)
				state.Runs = append(state.Runs, contracts.Run{ID: turn, SessionID: id, Status: contracts.RunStatusCompleted, StartedAt: start, FinishedAt: &end})
				user := contracts.Message{ID: turn + "-user", SessionID: id, TurnID: turn, Role: "user", Blocks: []contracts.Block{
					{ID: turn + "-input", Kind: "text", Text: strings.Repeat("检查消息列表中的换行与代码高亮。\n", 3)},
				}}
				reply := contracts.Message{ID: turn + "-reply", SessionID: id, TurnID: turn, Role: "assistant"}
				if tools {
					reply.Blocks = append(reply.Blocks, contracts.Block{ID: turn + "-result", Kind: "tool", Tool: &contracts.ToolCall{
						ID: turn + "-call", Name: "shell", Command: "go version", Status: "completed", StartedAt: start, FinishedAt: &end,
						Output: strings.Repeat("line <12> & 34 \"test\" 读写输出\n", 6),
					}})
				}
				reply.Blocks = append(reply.Blocks, contracts.Block{ID: turn + "-output", Kind: "text", Text: strings.Repeat("验证已完成，输出包含换行。\n", 3)})
				history = append(history, user, reply)
			}
			last := &state.Runs[len(state.Runs)-1]
			last.Status, last.FinishedAt = contracts.RunStatusRunning, nil
			history[len(history)-1].Streaming = true
			state.Messages[id] = history
			frame, _ := project(state, id, hostauth.Control, false, false)
			if frame == "" {
				b.Fatal("empty projection")
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(frame)))
			for b.Loop() {
				project(state, id, hostauth.Control, false, false)
			}
		})
	}
}
