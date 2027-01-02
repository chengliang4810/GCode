package desktop

import (
	"fmt"
	"gcode/internal/model"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/transcript"
	s "github.com/egoist/mygo/style"
)

func TestTranscriptContinuationJoinsOnlyAdjacentTurn(t *testing.T) {
	first := contracts.Message{ID: "first", TurnID: "turn", Role: "assistant", Blocks: []contracts.Block{{ID: "thought", Kind: "reasoning", Text: "Check geometry"}}, Streaming: true}
	second := contracts.Message{ID: "second", TurnID: "turn", ContinuationOf: "first", Role: "assistant", Blocks: []contracts.Block{{ID: "reply", Kind: "text", Text: "Done"}}, DurationMS: 9200}
	second.FileChanges = []contracts.ReplyFileChange{{Path: "changed.go"}}
	user := contracts.Message{ID: "user", Role: "user"}
	joined := transcriptEntries([]contracts.Message{first, second, user, second})
	if len(joined) != 3 || len(joined[0].Blocks) != 2 || joined[0].ID != first.ID || joined[0].Streaming || joined[0].DurationMS != 9200 {
		t.Fatalf("joined entry lost timeline identity or completion: %+v", joined)
	}
	if !slices.Equal(joined[0].FileChanges, second.FileChanges) {
		t.Fatalf("joined entry lost the final file summary: %+v", joined[0])
	}
	joined[0].Blocks[0].Text = "changed view"
	if first.Blocks[0].Text != "Check geometry" {
		t.Fatal("projection mutated backend blocks")
	}
	chain := transcriptEntries([]contracts.Message{
		{ID: "one", Role: "assistant"},
		{ID: "two", Role: "assistant", ContinuationOf: "one"},
		{ID: "three", Role: "assistant", ContinuationOf: "two"},
	})
	if len(chain) != 1 || chain[0].ID != "one" {
		t.Fatalf("continuation chain split after first join: %+v", chain)
	}
}

func TestTranscriptContinuationSumsRoundUsage(t *testing.T) {
	first := contracts.Message{ID: "one", Role: "assistant", TurnID: "turn",
		Usage: contracts.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 40, Cost: model.Cost{Amount: .25}, ContextTokens: 100, ContextLimit: 1000}}
	second := contracts.Message{ID: "two", Role: "assistant", TurnID: "turn",
		Usage: contracts.Usage{InputTokens: 30, OutputTokens: 10, CachedTokens: 5, Cost: model.Cost{Amount: .5}, ContextTokens: 30, ContextLimit: 2000}}
	joined := transcriptEntries([]contracts.Message{first, second})
	want := contracts.Usage{InputTokens: 130, OutputTokens: 30, CachedTokens: 45, Cost: model.Cost{Amount: .75}, ContextTokens: 30, ContextLimit: 2000}
	if len(joined) != 1 || joined[0].Usage != want {
		t.Fatalf("multi-round usage lost earlier requests or summed context occupancy: %+v", joined)
	}
	if first.Usage.InputTokens != 100 || second.Usage.InputTokens != 30 {
		t.Fatal("projection changed source accounting")
	}
}

func TestTranscriptRowsPreserveActivityAndNarrationOrder(t *testing.T) {
	blocks := []contracts.Block{
		{ID: "thought1", Kind: "reasoning", Text: "Inspect"},
		{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{ID: "read", Kind: contracts.ToolReadFile, Path: "main.go"}},
		{ID: "narration", Kind: "text", Text: "The editor uses this width."},
		{ID: "thought2", Kind: "reasoning", Text: "Check resize"},
		{ID: "run", Kind: "tool", Tool: &contracts.ToolCall{ID: "run", Kind: contracts.ToolExec, Command: "go test ./..."}},
		{ID: "answer", Kind: "text", Text: "Verified the change."},
	}
	for _, test := range []struct {
		name               string
		compact, streaming bool
		want               []string
	}{
		{"normal complete", false, false, []string{"thought1/read", "narration", "thought2/run", "answer"}},
		{"normal streaming text", false, true, []string{"thought1/read", "narration", "thought2/run", "answer"}},
		{"compact complete", true, false, []string{"thought1/read/narration/thought2/run", "answer"}},
		{"compact streaming", true, true, []string{"thought1/read/narration/thought2/run/answer"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			rows := transcriptRows(contracts.Message{ID: "entry", Blocks: blocks, Streaming: test.streaming}, test.compact)
			var got []string
			for _, row := range rows {
				if len(row.Activity) > 0 {
					var ids []string
					for _, block := range row.Activity {
						ids = append(ids, block.ID)
					}
					got = append(got, strings.Join(ids, "/"))
				} else {
					got = append(got, row.Block.ID)
				}
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("order %v, want %v", got, test.want)
			}
		})
	}
}

func TestTranscriptHooksJoinToolsAndReasoningInActivityGroups(t *testing.T) {
	start := contracts.Block{ID: "start", Kind: "hook", Hook: &contracts.HookRecord{
		Name: "startup", Event: contracts.HookSessionStart, Status: "completed",
	}}
	stop := contracts.Block{ID: "stop", Kind: "hook", Hook: &contracts.HookRecord{
		Name: "stop", Event: contracts.HookStop, Status: "completed",
	}}
	blocks := []contracts.Block{
		start,
		{ID: "thought", Kind: "reasoning", Text: "Inspect"},
		{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{ID: "read", Kind: contracts.ToolReadFile}},
		{ID: "reply", Kind: "text", Text: "Done"},
		stop,
	}
	for _, test := range []struct {
		name               string
		compact, streaming bool
		want               []string
	}{
		{"normal", false, false, []string{"start/thought/read", "reply", "stop"}},
		{"compact", true, false, []string{"start/thought/read/stop", "reply"}},
		{"normal streaming", false, true, []string{"start/thought/read", "reply", "stop"}},
		{"compact streaming", true, true, []string{"start/thought/read/reply/stop"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			entries := transcriptEntries([]contracts.Message{
				{ID: "startup-message", Role: "assistant", TurnID: "turn", Blocks: blocks[:1]},
				{ID: "reply-message", Role: "assistant", TurnID: "turn", Blocks: blocks[1:], Streaming: test.streaming},
			})
			if len(entries) != 1 {
				t.Fatal("same-turn hook messages did not join the reply")
			}
			rows := transcriptRows(entries[0], test.compact)
			var got []string
			hooks, tools := 0, 0
			for _, row := range rows {
				if len(row.Activity) == 0 {
					if row.Block.Hook != nil {
						t.Fatal("hook rendered outside an activity group")
					}
					got = append(got, row.Block.ID)
					continue
				}
				var ids []string
				for _, block := range row.Activity {
					ids = append(ids, block.ID)
				}
				got = append(got, strings.Join(ids, "/"))
				hooks += row.Summary.Hooks
				tools += row.Summary.ToolCalls
			}
			if !reflect.DeepEqual(got, test.want) || hooks != 2 || tools != 1 {
				t.Fatalf("hook grouping or tool count incorrect: rows=%v hooks=%d tools=%d", got, hooks, tools)
			}
			if rows[0].ID != "startup-message:activity:start" {
				t.Fatal("hook group lost its identity across continuation messages")
			}
		})
	}
}

func TestTranscriptLiveTailAndCallResultIdentity(t *testing.T) {
	m := contracts.Message{ID: "entry", Streaming: true, Blocks: []contracts.Block{
		{ID: "first", Kind: "toolCall", Tool: &contracts.ToolCall{ID: "cmd", Kind: contracts.ToolExec, Status: "working"}},
		{ID: "result", Kind: "toolResult", Tool: &contracts.ToolCall{ID: "cmd", Kind: contracts.ToolExec, Status: "failed", Output: "exit status 1"}},
		{ID: "tail", Kind: "reasoning", Text: "Inspect failure"},
	}}
	rows := transcriptRows(m, false)
	if len(rows) != 1 || len(rows[0].Activity) != 2 || rows[0].Activity[0].ID != "first" || !rows[0].Activity[0].Tool.Failed() {
		t.Fatalf("call/result did not update in place: %+v", rows)
	}
	if contracts.SummarizeActivity(rows[0].Activity).Failed != 1 {
		t.Fatal("failure summary did not use resolved state")
	}
}

func TestTranscriptCompactKeepsRequestsAndFinalImagesInDocumentOrder(t *testing.T) {
	m := contracts.Message{ID: "entry", Blocks: []contracts.Block{
		{ID: "question", Kind: "question", Question: &contracts.Question{ID: "question"}},
		{ID: "thought", Kind: "reasoning", Text: "Check"},
		{ID: "run", Kind: "tool", Tool: &contracts.ToolCall{ID: "run", Kind: contracts.ToolExec}},
		{ID: "reply", Kind: "text", Text: "Here is the preview."},
		{ID: "image", Kind: "image", Attachment: &contracts.Attachment{ID: "image"}},
	}}
	rows := transcriptRows(m, true)
	if len(rows) != 4 || rows[0].Block.ID != "question" || len(rows[1].Activity) != 2 || rows[2].Block.ID != "reply" || rows[3].Block.ID != "image" {
		t.Fatalf("compact order: %+v", rows)
	}
}

func TestActivityTypedLabelsAndPaths(t *testing.T) {
	for _, test := range []struct {
		name         string
		kind         contracts.ToolKind
		label, glyph string
		file         bool
	}{
		{"run", contracts.ToolExec, "Run", "terminal", false},
		{"read", contracts.ToolReadFile, "Read", "document", true},
		{"write", contracts.ToolWriteFile, "Write", "document-add", true},
		{"edit", contracts.ToolEditFile, "Edit", "pen", true},
		{"fetch", contracts.ToolWebFetch, "Read web page", "global", false},
		{"web", contracts.ToolWebSearch, "Search web", "global", false},
		{"todo", contracts.ToolTodo, "Update todos", "checklist", false},
		{"task output", contracts.ToolTaskOutput, "Read task output", "terminal", false},
		{"stop", contracts.ToolTaskStop, "Stop task", "terminal", false},
		{"goal", contracts.ToolGoalRead, "Read goal", "checklist", false},
		{"agent", contracts.ToolAgent, "Start agent", "bot", false},
		{"mcp", contracts.ToolMCP, "Call tool", "widget", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Kind: test.kind, Path: "src/main.go", Command: "go test ./...", Name: "server.query"}}
			label, _, glyph := activityTitle(b)
			if label != test.label || glyph != test.glyph || activityFile(b) != test.file {
				t.Fatalf("label=%s icon=%s file=%v", label, glyph, activityFile(b))
			}
		})
	}
	_, detail, _ := activityTitle(contracts.Block{Kind: "reasoning", Text: "Full reasoning stays inside the disclosure"})
	if detail != "" {
		t.Fatal("pinned .128 Thought header has no preview")
	}
	if activityBasename(`C:\work\src\main.go`) != "main.go" || activityBasename("src/main.go") != "main.go" {
		t.Fatal("cross-platform basename mismatch")
	}
}

func TestActivityCommandTitleFallback(t *testing.T) {
	for _, test := range []struct {
		name, summary, command, label, detail string
	}{
		{name: "description", summary: "Check callers", command: "git grep flush", detail: "Check callers"},
		{name: "empty description", command: "git grep flush", label: "Run", detail: "git grep flush"},
		{name: "blank description", summary: "  ", command: "git grep flush", label: "Run", detail: "git grep flush"},
		{name: "tool name summary", summary: "Bash", command: "git grep flush", label: "Run", detail: "git grep flush"},
		{name: "name only", label: "Run", detail: "Bash"},
	} {
		t.Run(test.name, func(t *testing.T) {
			block := contracts.Block{Tool: &contracts.ToolCall{Kind: contracts.ToolExec, Name: "Bash",
				Summary: test.summary, Command: test.command, Args: `{"description":""}`}}
			label, detail, _ := activityTitle(block)
			if label != test.label || detail != test.detail {
				t.Fatalf("title = %q %q, want %q %q", label, detail, test.label, test.detail)
			}
		})
	}
}

// 任务行的名字是任务名或命令行，任务编号只留在参数里。
func TestTaskRowsNeverNameThemselvesWithTheTaskID(t *testing.T) {
	const taskID = "task-151080446adf002f0ee65942"
	for _, kind := range []contracts.ToolKind{contracts.ToolTaskOutput, contracts.ToolTaskStop} {
		bare := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Kind: kind, TaskID: taskID}}
		if _, detail, _ := activityTitle(bare); detail != "" {
			t.Fatalf("%v row fell back to the task id: %q", kind, detail)
		}
		named := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{Kind: kind, TaskID: taskID, Summary: "后台校验"}}
		if _, detail, _ := activityTitle(named); detail != "后台校验" {
			t.Fatalf("%v row lost the task name: %q", kind, detail)
		}
	}
}

func TestTranscriptToolDetailsRefreshForEqualLengthInputChanges(t *testing.T) {
	for _, field := range []string{"summary", "command", "path"} {
		t.Run(field, func(t *testing.T) {
			first := contracts.ToolCall{ID: "call", Kind: contracts.ToolAgent, Status: "running",
				Summary: "first", Command: "src/a", Path: "src/a", Args: `{"args":"src/a"}`}
			message := contracts.Message{ID: "message", Role: "assistant",
				Blocks: []contracts.Block{{ID: "block", Kind: "tool", Tool: &first}}}
			var cache transcriptCache
			cache.rowsFor(message, false)
			second := first
			switch field {
			case "summary":
				second.Summary = "other"
			case "command":
				second.Command = "src/b"
			case "path":
				second.Path = "src/b"
			}
			message.Blocks = []contracts.Block{{ID: "block", Kind: "tool", Tool: &second}}
			rows := cache.rowsFor(message, false)
			if got := rows[0].Activity[0].Tool; got.Summary != second.Summary ||
				got.Command != second.Command || got.Path != second.Path {
				t.Fatalf("same-length tool update retained stale presentation: %+v", got)
			}
		})
	}
}

func TestWorkedDurationUsesSharedFormat(t *testing.T) {
	a := testApp(t)
	a.state.Settings.General.Language = "en"
	for _, test := range []struct {
		name string
		ms   int64
		want string
	}{
		{"seconds", 59000, "Worked for 59s"}, {"minutes", 61000, "Worked for 1m 01s"}, {"hours", 3661000, "Worked for 1h 01m 01s"}, {"days", 90000000, "Worked for 1d 01h"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := a.workedFor(test.ms); got != test.want {
				t.Fatalf("%s", got)
			}
		})
	}
}

func TestThoughtFlattenUsesSourceRecordLayout(t *testing.T) {
	lines := thoughtLines("# Check **the panel**\n\n- Read `main.go`\n- Keep *focus*\n\n> Avoid a [new control](https://example.com).\n\n| File | Result |\n|---|---|\n| main.go | pass |", false)
	var text []string
	bold, code, italic, link := false, false, false, false
	for _, line := range lines {
		text = append(text, thoughtPlain(line))
		for _, run := range line {
			bold = bold || run.style.bold
			code = code || run.style.code
			italic = italic || run.style.italic
			link = link || run.style.link
		}
	}
	got := strings.Join(text, "\n")
	for _, want := range []string{"Check the panel", "• Read main.go", "• Keep focus", "│ Avoid a new control.", "File │ Result", "main.go │ pass"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if !bold || !code || !italic || !link {
		t.Fatal("flatten discarded inline styles")
	}
	if strings.Contains(got, "**") || strings.Contains(got, "https://") {
		t.Fatal("markdown syntax leaked into record")
	}
	long := strings.Repeat("word ", 1000)
	wrapped := thoughtLines(long, false)
	for _, line := range wrapped {
		if len([]rune(thoughtPlain(line))) > 96 {
			t.Fatal("thought exceeds 96-column source budget")
		}
	}
	var log strings.Builder
	for i := 0; i < 31; i++ {
		fmt.Fprintf(&log, "line %d  \n", i)
	}
	for _, live := range []bool{false, true} {
		lines := thoughtLines(log.String(), live)
		if len(lines) != 31 || thoughtPlain(lines[0]) != "line 0" || thoughtPlain(lines[len(lines)-1]) != "line 30" {
			t.Fatalf("thought lost content: live=%t lines=%v", live, lines)
		}
	}
}

func TestTranscriptEntriesJoinsLongTurnInOnePass(t *testing.T) {
	messages := []contracts.Message{{ID: "user", Role: "user"}}
	for i := 1; i < 190; i++ {
		messages = append(messages, contracts.Message{
			ID: fmt.Sprintf("m%d", i), TurnID: "turn", Role: "assistant",
			Blocks: []contracts.Block{{ID: fmt.Sprintf("b%d", i), Kind: "tool"}, {ID: fmt.Sprintf("c%d", i), Kind: "reasoning"}},
		})
	}
	joined := transcriptEntries(messages)
	if len(joined) != 2 || len(joined[1].Blocks) != 2*(len(messages)-1) {
		t.Fatalf("long turn joined into %d entries with %d blocks", len(joined), len(joined[1].Blocks))
	}
	// The turn owns one growing block slice: a join per message must not copy
	// every block accumulated so far, or a long turn costs O(n²) each frame.
	if allocs := testing.AllocsPerRun(5, func() { transcriptEntries(messages) }); allocs > 16 {
		t.Fatalf("joining a long turn allocates %v times per call", allocs)
	}
}

func TestTranscriptCacheReusesRowsUntilContentChanges(t *testing.T) {
	cache := transcriptCache{}
	tool := contracts.Block{ID: "t", Kind: "tool", Tool: &contracts.ToolCall{ID: "read", Name: "Read"}}
	messages := []contracts.Message{
		{ID: "user", Role: "user", Blocks: []contracts.Block{{ID: "u", Kind: "text", Text: "hello"}}},
		{ID: "reply", Role: "assistant", Blocks: []contracts.Block{tool, {ID: "answer", Kind: "text", Text: "done"}}},
	}
	entries := cache.entriesFor(7, "chat", messages, false)
	if len(entries) != 2 {
		t.Fatalf("entries = %d", len(entries))
	}
	rows := cache.rowsFor(entries[1], false)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	// The same snapshot reuses both the entries and their rows.
	if again := cache.entriesFor(7, "chat", messages, false); len(again) != 2 || !sameRows(cache.rowsFor(again[1], false), rows) {
		t.Fatal("unchanged snapshot re-projected the conversation")
	}
	// A streamed delta clones the message it changes: that revision must show
	// the new text, and must not reuse the old rows.
	streamed := []contracts.Message{messages[0], {ID: "reply", Role: "assistant", Streaming: true, Blocks: []contracts.Block{tool, {ID: "answer", Kind: "text", Text: "done, and more"}}}}
	entries = cache.entriesFor(8, "chat", streamed, false)
	if changed := cache.rowsFor(entries[1], false); len(changed) != 2 || changed[1].Block.Text != "done, and more" {
		t.Fatalf("changed message kept its old text: %+v", changed)
	} else if changed[1].Block.Text == rows[1].Block.Text {
		t.Fatal("changed message served the cached rows")
	}
	// Compact mode reshapes the rows.
	entries = cache.entriesFor(8, "chat", streamed, true)
	if rows := cache.rowsFor(entries[1], true); len(rows) != 1 || !rows[0].Compact {
		t.Fatalf("compact projection did not reshape: %+v", rows)
	}
}

func TestTranscriptTailUpdateMatchesFullProjection(t *testing.T) {
	for _, prefix := range []string{"", "side:chat:"} {
		for _, compact := range []bool{false, true} {
			t.Run(fmt.Sprintf("prefix=%q/compact=%t", prefix, compact), func(t *testing.T) {
				messages := transcriptTurns("chat", 600)
				last := &messages[len(messages)-1]
				last.TurnID = "active"
				messages = append(messages, contracts.Message{
					ID: "continued", Role: "assistant", TurnID: "active", Streaming: true,
					Blocks: []contracts.Block{{ID: "partial", Kind: "text", Text: "Partial"}},
				})
				cache := transcriptCache{prefix: prefix}
				entries := cache.entriesFor(1, "chat", messages, compact)
				rows := cache.conversationFor(entries, compact)
				firstTick := &cache.rail[0]

				after := slices.Clone(messages)
				after[len(after)-1].Blocks = []contracts.Block{{ID: "partial", Kind: "text", Text: "Partial extended"}}
				cache.updateTail(2, messages, after, messages[len(messages)-1])
				entries = cache.entriesFor(2, "chat", after, compact)
				gotRows := cache.conversationFor(entries, compact)
				if &gotRows[0] != &rows[0] || &cache.rail[0] != firstTick {
					t.Fatal("text append rebuilt history or outline")
				}
				full := transcriptCache{prefix: prefix}
				want := full.entriesFor(2, "chat", after, compact)
				wantRows := full.conversationFor(want, compact)
				if !reflect.DeepEqual(entries, want) || !reflect.DeepEqual(gotRows, wantRows) ||
					!reflect.DeepEqual(cache.tail.rows, full.tail.rows) || !reflect.DeepEqual(cache.rail, full.rail) ||
					cache.streamingText != full.streamingText {
					t.Fatal("incremental projection differed from a clean build")
				}
				if messages[len(messages)-1].Blocks[0].Text != "Partial" {
					t.Fatal("append mutated the previous snapshot")
				}
			})
		}
	}
}

func TestTranscriptTailUpdateInvalidatesWhenRowsChange(t *testing.T) {
	messages := []contracts.Message{
		{ID: "prompt", Role: "user"},
		{ID: "reply", Role: "assistant", Streaming: true, Blocks: []contracts.Block{{ID: "first", Kind: "text", Text: " "}}},
	}
	cache := transcriptCache{}
	old := cache.conversationFor(cache.entriesFor(1, "chat", messages, false), false)
	if len(old) != 1 || !old[0].User {
		t.Fatalf("the empty reply occupied a row: %+v", old)
	}
	after := slices.Clone(messages)
	after[1].Blocks = []contracts.Block{{ID: "first", Kind: "text", Text: " First visible text"}}
	cache.updateTail(2, messages, after, messages[1])
	if cache.revision != 1 {
		t.Fatal("the first visible content reused old row geometry")
	}
	rows := cache.conversationFor(cache.entriesFor(2, "chat", after, false), false)
	if len(rows) != 2 || rows[1].Bare || rows[1].TopGap != transcriptTurnGap || cache.rail[0].Reply != "First visible text" {
		t.Fatalf("fallback did not refresh the row and preview: %+v %+v", rows, cache.rail)
	}
	afterAgain := slices.Clone(after)
	afterAgain[1].Blocks = []contracts.Block{{ID: "first", Kind: "text", Text: " First visible text continued"}}
	cache.updateTail(3, after, afterAgain, after[1])
	if cache.revision != 3 || cache.rail[0].Reply != "First visible text continued" {
		t.Fatal("optimized append did not refresh the preview")
	}
}

func TestResolveActivityCopiesOnlyWhenResultsReplaceCalls(t *testing.T) {
	call := contracts.Block{ID: "first", Tool: &contracts.ToolCall{ID: "tool"}}
	text := contracts.Block{ID: "text", Kind: "text", Text: "Next"}
	second := contracts.Block{ID: "second", Tool: &contracts.ToolCall{ID: "second"}}
	unique := []contracts.Block{call, text, second}
	if got := resolvedActivity(unique); &got[0] != &unique[0] {
		t.Fatal("a unique block list was copied")
	}
	result := contracts.Block{ID: "result", Tool: &contracts.ToolCall{ID: "tool", Output: "Done"}}
	secondResult := contracts.Block{ID: "second-result", Tool: &contracts.ToolCall{ID: "second", Output: "Second done"}}
	input := []contracts.Block{call, result, text, second, secondResult}
	got := resolvedActivity(input)
	if len(got) != 3 || got[0].ID != "first" || got[0].Tool.Output != "Done" || got[1].ID != "text" ||
		got[2].ID != "second" || got[2].Tool.Output != "Second done" || input[0].Tool.Output != "" {
		t.Fatalf("tool replacement changed order, identity or source: %+v", got)
	}
}

func sameRows(a, b []transcriptRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Compact != b[i].Compact {
			return false
		}
	}
	return true
}

func TestActivitySummaryProjectionRefreshesOnlyWithItsContent(t *testing.T) {
	cache := transcriptCache{}
	message := contracts.Message{ID: "summary-message", Role: "assistant", Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: &contracts.ToolCall{ID: "tool", Kind: contracts.ToolExec, Status: "completed"}}}}
	rows := cache.rowsFor(message, false)
	if len(rows) != 1 || rows[0].Summary.Commands != 1 {
		t.Fatal("activity summary not projected")
	}
	if allocs := testing.AllocsPerRun(20, func() { cache.rowsFor(message, false) }); allocs != 0 {
		t.Fatalf("unchanged projection rebuilt summary: %v", allocs)
	}
	updated := message
	updated.Blocks = contracts.CloneBlocks(message.Blocks)
	updated.Blocks[0].Tool.Kind = contracts.ToolReadFile
	updated.Blocks[0].Tool.Status = "failed"
	rows = cache.rowsFor(updated, false)
	if rows[0].Summary.Reads != 1 || rows[0].Summary.Commands != 0 || rows[0].Summary.Failed != 1 {
		t.Fatal("changed tool kind/status retained old summary")
	}
}

func TestTranscriptCacheIgnoresUnrelatedRevision(t *testing.T) {
	cache := transcriptCache{}
	messages := []contracts.Message{{ID: "u", Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "hello"}}}}
	first := cache.entriesFor(1, "s", messages, false)
	second := cache.entriesFor(2, "s", messages, false)
	if &first[0] != &second[0] {
		t.Fatal("unrelated session revision rebuilt entries")
	}
	for i := range transcriptCacheLimit + 10 {
		cache.rowsFor(contracts.Message{ID: fmt.Sprint(i), Role: "assistant", Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: "answer"}}}, false)
	}
	if len(cache.rows) > transcriptCacheLimit || len(cache.rowsOf(fmt.Sprint(transcriptCacheLimit+9))) == 0 {
		t.Fatal("bounded cache stopped admitting new entries")
	}
}

func TestConversationWorkingGroupStaysAboveSteering(t *testing.T) {
	entries := []contracts.Message{
		{ID: "reply", Role: "assistant", TurnID: "active", Streaming: true, Blocks: []contracts.Block{
			{ID: "work", Kind: "reasoning", Text: "Checking"},
			{ID: "child", Kind: "subagent", Subagent: &contracts.Subagent{ID: "child"}},
			{ID: "image", Kind: "image"},
			{ID: "error", Kind: "error", Text: "Tool failed"},
		}},
		{ID: "steer", Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: "Keep checking"}}},
	}
	project := func() []conversationRow {
		return conversationRows(entries, false, func(m contracts.Message) []transcriptRow { return transcriptRows(m, false) })
	}
	for _, next := range []bool{false, true} {
		if next {
			entries = append(entries, contracts.Message{ID: "next", Role: "assistant", TurnID: "active", Streaming: true})
		}
		rows := project()
		if rows[3].Key != "reply:activity:work" || !rows[3].Working ||
			rows[0].Key != "reply:child" || rows[1].Key != "reply:image" || rows[2].Key != "reply:error" ||
			rows[4].Key != "steer" || rows[len(rows)-1].Trailer {
			t.Fatalf("working row moved or changed identity after next response=%t: %+v", next, rows)
		}
	}
	entries[len(entries)-1].Streaming = false
	rows := project()
	if rows[0].Key != "reply:activity:work" || rows[0].Working {
		t.Fatalf("settled history order was not restored: %+v", rows)
	}
}

func TestActivityRowsAreTheSharedProjection(t *testing.T) {
	blocks := []contracts.Block{
		{ID: "hook", Kind: "hook", Hook: &contracts.HookRecord{Name: "format", Event: contracts.HookEvent("Stop"), Status: "passed"}},
		{ID: "reason", Kind: "reasoning", Text: "The import is missing."},
		{ID: "agent", Kind: "subagent", Subagent: &contracts.Subagent{Name: "audit"}},
		{ID: "exec", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolExec, Command: "go build ./..."}},
		{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolReadFile, Path: "src/main.go"}},
		{ID: "edit", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolEditFile, Path: "src/main.go"}},
		{ID: "mcp", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolMCP, Summary: "server.query"}},
	}
	for _, block := range blocks {
		row, ok := transcript.RowOf(block, false, "en")
		if !ok {
			t.Fatalf("%s: the phone draws no row for a block this shell names", block.ID)
		}
		label, detail, glyph := activityTitle(block)
		if row.Label != label || row.Detail != detail || row.Glyph != glyph {
			t.Fatalf("%s: the phone says %q %q %q, this shell says %q %q %q",
				block.ID, row.Label, row.Detail, row.Glyph, label, detail, glyph)
		}
	}
}

func TestConversationWorkingGroupAcrossToolRounds(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%t", compact), func(t *testing.T) {
			entry := contracts.Message{ID: "reply", Role: "assistant", TurnID: "turn", Streaming: true}
			first := contracts.Block{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{Status: "running"}}
			second := contracts.Block{ID: "write", Kind: "tool", Tool: &contracts.ToolCall{Status: "running"}}
			assertActive := func(want bool) {
				t.Helper()
				rows := conversationRows([]contracts.Message{entry}, compact, func(m contracts.Message) []transcriptRow {
					return transcriptRows(m, compact)
				})
				count := 0
				for _, row := range rows {
					if row.Trailer {
						t.Fatalf("unexpected separate status: %+v", rows)
					}
					if row.Working {
						count++
					}
				}
				if count > 1 || (count == 1) != want {
					t.Fatalf("working group present=%t, want %t: %+v", count == 1, want, rows)
				}
			}
			entry.Blocks = append(entry.Blocks, first, second)
			assertActive(true)
			first.Tool.Status = "completed"
			assertActive(true)
			second.Tool.Status = "failed"
			assertActive(true)
			entry.Blocks = append(entry.Blocks, contracts.Block{ID: "thinking", Kind: "reasoning", Text: "Check the failure"})
			assertActive(true)
			entry.Blocks = append(entry.Blocks, contracts.Block{ID: "retry", Kind: "tool", Tool: &contracts.ToolCall{Status: "completed"}})
			assertActive(true)
			entry.Blocks = append(entry.Blocks, contracts.Block{ID: "answer", Kind: "text", Text: " "})
			assertActive(true)
			entry.Blocks[len(entry.Blocks)-1].Text = "The retry succeeded."
			assertActive(compact)
			entry.Blocks = append(entry.Blocks, contracts.Block{ID: "check", Kind: "tool", Tool: &contracts.ToolCall{Status: "running"}})
			assertActive(true)
		})
	}
}

func TestTranscriptMessageChangedReusesOnlyMatchingTail(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%t", compact), func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			id := a.sessionID
			a.state.Settings.General.CompactMode = compact
			before := transcriptTurns(id, 3)
			last := &before[len(before)-1]
			last.TurnID = "turn"
			tail := contracts.Message{ID: "tail", SessionID: id, Role: "assistant", TurnID: "turn", Streaming: true,
				Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: &contracts.ToolCall{ID: "shell", Kind: contracts.ToolExec, Status: "running"}}}}
			before = append(before, tail)
			a.state.Messages[id] = before
			main, other, side := a.activePaneTranscript(), a.paneTranscript("second"), a.sideTranscriptCache(id)
			caches := []*transcriptCache{main, other, side}
			for _, cache := range caches {
				cache.conversationFor(cache.entriesFor(a.state.Revision, id, before, compact), compact)
			}
			stale := a.paneTranscript("stale")
			stale.conversationFor(stale.entriesFor(a.state.Revision, id, slices.Clone(before), compact), compact)
			unrelated := a.paneTranscript("unrelated")
			unrelated.conversationFor(unrelated.entriesFor(a.state.Revision, "elsewhere", before, compact), compact)
			apply := func(m contracts.Message, reuse bool) {
				t.Helper()
				old := main.flat
				a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, Revision: a.state.Revision + 1, SessionID: id, Message: &m})
				messages := a.state.Messages[id]
				for _, cache := range caches {
					if sameTranscriptSource(cache.source, messages) != reuse {
						t.Fatalf("unexpected cache reuse for %q, want %t", cache.prefix, reuse)
					}
					cache.conversationFor(cache.entriesFor(a.state.Revision, id, messages, compact), compact)
					full := transcriptCache{prefix: cache.prefix}
					full.conversationFor(full.entriesFor(a.state.Revision, id, messages, compact), compact)
					if !reflect.DeepEqual(cache.entries, full.entries) || !slices.Equal(cache.flat, full.flat) ||
						!reflect.DeepEqual(cache.tail, full.tail) || !slices.Equal(cache.rail, full.rail) || cache.streamingText != full.streamingText {
						t.Fatalf("projection for %q differs from a fresh build", cache.prefix)
					}
				}
				if reuse != (&old[0] == &main.flat[0]) {
					t.Fatalf("history reuse mismatch, want %t", reuse)
				}
			}
			changed := tail.Clone()
			changed.Blocks[0].Tool.Status = "completed"
			changed.Blocks[0].Tool.Output = "done"
			apply(changed, true)
			if tail.Blocks[0].Tool.Status != "running" || !sameTranscriptSource(unrelated.source, before) || stale.source[len(before)-1].Blocks[0].Tool.Status != "running" {
				t.Fatal("changed the snapshot or an unrelated projection")
			}
			changed.Blocks = append(changed.Blocks, contracts.Block{ID: "answer", Kind: "text", Text: "done"})
			apply(changed, compact)
			changed.Blocks[1].Text = "more"
			apply(changed, true)
			changed.Streaming = false
			changed.DurationMS = 1000
			apply(changed, false)
			changed.TurnID = "separate"
			apply(changed, false)
			changed.ContinuationOf = last.ID
			apply(changed, false)
			middle := before[1].Clone()
			middle.Blocks[0].Text += " edit"
			apply(middle, false)
			changed.ID = "new"
			changed.ContinuationOf = ""
			apply(changed, false)
		})
	}
}

func TestTranscriptMessageChangedPreservesScrollAndInterveningEdit(t *testing.T) {
	messages := transcriptTurns("", 30)
	last := &messages[len(messages)-1]
	last.Streaming = true
	last.Blocks = last.Blocks[:1]
	a, tt := longTranscriptTester(t, messages)
	defer tt.Close()
	cache, scroll := a.activePaneTranscript(), a.activePaneScroll()
	replace := func(index int, text string) {
		m := a.state.Messages[a.sessionID][index].Clone()
		m.Blocks[0].Text = text
		a.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: a.sessionID,
			Revision: a.state.Revision + 1, Message: &m})
	}
	scroll.jump(len(cache.flat)/2, s.Start, false)
	tt.Frame()
	tt.Frame()
	first := scroll.viewport().first
	replace(len(messages)-1, "partial")
	tt.Frame()
	tt.Frame()
	if first <= 0 || scroll.viewport().atEnd || scroll.viewport().first != first || cache.tail.rows[0].Block.Text != "partial" {
		t.Fatal("replacement moved the reader or failed to project")
	}
	scroll.jump(len(cache.flat)-1, s.End, true)
	tt.Frame()
	tt.Frame()
	replace(len(messages)-1, "continued")
	tt.Frame()
	tt.Frame()
	if !scroll.viewport().atEnd || cache.tail.rows[0].Block.Text != "continued" {
		t.Fatal("lost the live tail")
	}
	// A second event can arrive before the edited history has been rendered.
	replace(1, "earlier edit")
	replace(len(messages)-1, "final text")
	tt.Frame()
	if cache.entries[1].Blocks[0].Text != "earlier edit" || cache.tail.rows[0].Block.Text != "final text" {
		t.Fatal("tail update masked an earlier edit")
	}
}

func TestTranscriptHiddenThinking(t *testing.T) {
	a := testApp(t)
	session := a.state.Sessions[0]
	thought := contracts.Block{ID: "thought", Kind: "reasoning", Text: "private"}
	m := contracts.Message{ID: "reply", Role: "assistant", TurnID: "run", Streaming: true, Blocks: []contracts.Block{
		{ID: "first", Kind: "tool", Tool: &contracts.ToolCall{ID: "first", Kind: contracts.ToolExec}}, thought,
		{ID: "second", Kind: "tool", Tool: &contracts.ToolCall{ID: "second", Kind: contracts.ToolExec}}, {ID: "tail", Kind: "reasoning", Text: "latest"},
	}}
	a.state.Messages[session.ID] = []contracts.Message{m}
	for _, compact := range []bool{false, true} {
		var cache transcriptCache
		entries := cache.entriesFor(1, session.ID, a.state.Messages[session.ID], compact)
		for _, mode := range []string{"hidden", "collapsed", "auto", "hidden"} {
			cache.setThinkingDisplay(mode)
			rows := cache.conversationFor(entries, compact)
			if len(rows) != 1 || !rows[0].Working {
				t.Fatalf("%s compact=%v rows: %+v", mode, compact, rows)
			}
			group := cache.rowsOf(m.ID)[0]
			want := 2
			if mode == "hidden" {
				want = 0
			}
			if group.Summary.Thoughts != want || group.Summary.Commands != 2 || len(group.Activity) != 2+want {
				t.Fatalf("%s compact=%v summary: %+v", mode, compact, group.Summary)
			}
			if got := a.phaseLabel(session, contracts.Run{ID: m.TurnID, Status: contracts.RunStatusRunning}); got != a.t("Thinking") {
				t.Fatalf("phase: %s", got)
			}
		}
		for _, live := range []bool{true, false} {
			only := []contracts.Message{{ID: "user", Role: "user"}, {ID: "thought-only", Role: "assistant", Streaming: live, Blocks: []contracts.Block{thought}}}
			rows := cache.conversationFor(cache.entriesFor(2, session.ID, only, compact), compact)
			if len(rows) != 1 || !rows[0].User || !rows[0].Trailer {
				t.Fatalf("live=%v: %+v", live, rows)
			}
		}
	}
}
