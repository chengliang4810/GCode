package transcript

import (
	"strings"
	"testing"
	"time"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// 这一包是两端共用的行投影，所以测试逐 kind 断言「动作词 + 对象 + 状态 +
// 展开体」，而不是断言某一端的排版：排版属于调用方。
func TestTitleNamesEveryToolKind(t *testing.T) {
	cases := []struct {
		name          string
		block         contracts.Block
		label, detail string
		zhLabel       string
		glyph         string
	}{
		{
			name:  "preview HTML",
			block: tool(contracts.ToolHTML, func(t *contracts.ToolCall) { t.Name = "html_preview" }),
			label: "Preview HTML", zhLabel: "预览 HTML", glyph: "global",
		},
		{
			name:  "render HTML",
			block: tool(contracts.ToolHTML, func(t *contracts.ToolCall) { t.Name = "html_render"; t.Summary = "周报" }),
			label: "Render HTML", detail: "周报", zhLabel: "展示 HTML", glyph: "global",
		},
		{
			name: "read conversation page",
			block: tool(contracts.ToolUnknown, func(t *contracts.ToolCall) {
				t.Name = "read_session"
				t.SessionReadPage = 2
			}),
			label: "Read conversation", detail: "#2", glyph: "chat-round-line",
		},
		{
			// 命令带描述时，描述就是那一行：命令本身在展开体里。
			name:  "exec with a description",
			block: tool(contracts.ToolExec, func(t *contracts.ToolCall) { t.Summary = "check the working tree"; t.Command = "git status" }),
			label: "", detail: "check the working tree", glyph: "terminal",
		},
		{
			name:  "exec without a description",
			block: tool(contracts.ToolExec, func(t *contracts.ToolCall) { t.Command = "git status" }),
			label: "Run", detail: "git status", glyph: "terminal",
		},
		{
			name: "grep", block: tool(contracts.ToolGrep, func(t *contracts.ToolCall) { t.Summary = "Needle" }),
			label: "Search files", detail: "Needle", glyph: "magnifer",
		},
		{
			name: "glob", block: tool(contracts.ToolGlob, func(t *contracts.ToolCall) { t.Summary = "**/*.go" }),
			label: "Find files", detail: "**/*.go", glyph: "magnifer",
		},
		{
			name:  "read",
			block: tool(contracts.ToolReadFile, func(t *contracts.ToolCall) { t.Path = "docs/plan.md" }),
			label: "Read", detail: "docs/plan.md", glyph: "document",
		},
		{
			name:  "write",
			block: tool(contracts.ToolWriteFile, func(t *contracts.ToolCall) { t.Path = "a.go" }),
			label: "Write", detail: "a.go", glyph: "document-add",
		},
		{
			name:  "edit",
			block: tool(contracts.ToolEditFile, func(t *contracts.ToolCall) { t.Path = "a.go" }),
			label: "Edit", detail: "a.go", glyph: "pen",
		},
		{
			name:  "web fetch",
			block: tool(contracts.ToolWebFetch, func(t *contracts.ToolCall) { t.Summary = "example.com" }),
			label: "Read web page", detail: "example.com", glyph: "global",
		},
		{
			name:  "web search",
			block: tool(contracts.ToolWebSearch, func(t *contracts.ToolCall) { t.Summary = "mygo ui" }),
			label: "Search web", detail: "mygo ui", glyph: "global",
		},
		{
			name:  "todo",
			block: tool(contracts.ToolTodo, func(t *contracts.ToolCall) { t.Summary = "3 of 5" }),
			label: "Update todos", detail: "3 of 5", glyph: "checklist", zhLabel: "更新待办",
		},
		{
			name:  "task output",
			block: tool(contracts.ToolTaskOutput, func(t *contracts.ToolCall) { t.Summary = "build"; t.TaskID = "task_1" }),
			label: "Read task output", detail: "build", glyph: "terminal", zhLabel: "读取任务输出",
		},
		{
			name:  "task stop",
			block: tool(contracts.ToolTaskStop, func(t *contracts.ToolCall) { t.Summary = "build" }),
			label: "Stop task", detail: "build", glyph: "terminal",
		},
		{
			name:  "goal",
			block: tool(contracts.ToolGoalRead, func(t *contracts.ToolCall) { t.Summary = "Ship it" }),
			label: "Read goal", detail: "Ship it", glyph: "checklist",
		},
		{
			name:  "create goal",
			block: tool(contracts.ToolGoalCreate, func(t *contracts.ToolCall) { t.Summary = "Ship it" }),
			label: "Create goal", detail: "Ship it", glyph: "checklist",
		},
		{
			name:  "agent",
			block: tool(contracts.ToolAgent, func(t *contracts.ToolCall) { t.Summary = "audit the relay" }),
			label: "Start agent", detail: "audit the relay", glyph: "bot",
		},
		{
			name:  "mcp",
			block: tool(contracts.ToolMCP, func(t *contracts.ToolCall) { t.Summary = "search" }),
			label: "Call tool", detail: "search", glyph: "widget",
		},
		{
			// 无种类、无名字的工具仍要有可读的一行：名字优先，摘要其次。
			name:  "unknown tool",
			block: tool(contracts.ToolUnknown, func(t *contracts.ToolCall) { t.Name = "Mystery"; t.Summary = "something" }),
			label: "Tool", detail: "Mystery", glyph: "widget",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			label, detail, glyph, ok := Title(tc.block)
			if !ok {
				t.Fatal("the block was not named")
			}
			if label != tc.label || detail != tc.detail || glyph != tc.glyph {
				t.Fatalf("= %q, %q, %q; want %q, %q, %q", label, detail, glyph, tc.label, tc.detail, tc.glyph)
			}
			if got := i18n.In(i18n.Chinese, label); tc.zhLabel != "" && got != tc.zhLabel {
				t.Fatalf("Chinese label = %q, want %q", got, tc.zhLabel)
			}
		})
	}
}

func TestOnlyPublishedHTMLIsInteractive(t *testing.T) {
	for _, change := range []string{"none", "user", "markdown", "raw-kind", "attachment", "path", "mime", "preview", "running", "failed"} {
		t.Run(change, func(t *testing.T) {
			file := contracts.Attachment{StorageRootID: "root", ID: "a.html", Name: "a.html", MIME: "text/html", AssetRef: attachmentio.ManagedRef("root", "a.html")}
			call := contracts.ToolCall{ID: "tool", Name: "html_render", Status: "completed", Summary: "周报"}
			block := contracts.Block{ID: call.ID, Kind: "tool", Tool: &call, Attachment: &file}
			role := "assistant"
			switch change {
			case "user":
				role = "user"
			case "markdown":
				block = contracts.Block{Kind: "text", Text: "<script>test()</script>"}
			case "raw-kind":
				block.Kind, block.Tool = "html-render", nil
			case "attachment":
				block.Kind, block.Tool = "attachment", nil
			case "path":
				file.AssetRef = "file:///example.html"
			case "mime":
				file.MIME = "image/png"
			case "preview":
				call.Name = "html_preview"
			case "running":
				call.Status = "running"
			case "failed":
				call.IsError = true
			}
			msg := contracts.Message{Role: role, Blocks: []contracts.Block{block, {ID: "after", Kind: "text", Text: "结论"}}}
			for _, compact := range []bool{false, true} {
				rows := LayoutRows(msg, compact)
				shown := len(rows) == 2 && rows[0].Block != nil && rows[0].Block.Kind == "html-render"
				if shown != (change == "none") || len(rows) == 0 || rows[len(rows)-1].Block == nil || rows[len(rows)-1].Block.Text != "结论" {
					t.Fatalf("compact=%v: %+v", compact, rows)
				}
			}
		})
	}
}

func TestMemoryActivityOnlyShowsActionAndStatus(t *testing.T) {
	for _, tc := range []struct {
		action, label, glyph, status, body, zhBody string
		want                                       Status
	}{
		{"search", "Search memories", "magnifer", "running", "Running", "运行中", StatusRunning},
		{"remember", "Add memory", "document-add", "completed", "Completed", "已完成", StatusDone},
		{"update", "Update memory", "pen", "failed", "Failed", "失败", StatusFailed},
		{"forget", "Forget memory", "trash-bin-minimalistic", "interrupted", "Interrupted", "已中断", StatusInterrupted},
		{"private-action", "Memory", "brain", "completed", "Completed", "已完成", StatusDone},
	} {
		t.Run(tc.action, func(t *testing.T) {
			block := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{
				Name: "memory", Summary: tc.action, Status: tc.status, Path: "private-path", Command: "private-command",
				Args: `{"query":"private-query","id":"private-id"}`, Output: `[{"id":"private-id","content":"private-content"}]`,
			}}
			if tc.action == "private-action" {
				block.Tool.Kind = contracts.ToolUnknown
			}
			row, ok := RowOf(block, tc.status == "running", i18n.English)
			if !ok || row.Label != tc.label || row.Glyph != tc.glyph || row.Detail != "" || row.File ||
				row.Status != tc.want || row.Body != tc.body || !row.Toggle {
				t.Fatalf("unexpected memory activity: %+v", row)
			}
			if got := ToolBody(block, i18n.Chinese); got != tc.zhBody {
				t.Fatalf("memory status = %q", got)
			}
			if got := ToolPhaseCaption(block.Tool, nil, "", nil); got != tc.label {
				t.Fatalf("memory phase = %q", got)
			}
		})
	}
}

func TestSubagentCommunicationRows(t *testing.T) {
	for _, c := range []struct {
		to, label string
	}{
		{"private-id", "Message agent"},
		{"", "Report progress"},
	} {
		block := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{
			Name: "send_message", TaskID: c.to, Summary: "Review", Command: "First line\nSecond line", Status: "completed",
		}}
		row, ok := RowOf(block, false, "en")
		if !ok || row.Label != c.label || row.Detail != "Review" || row.Body != "First line\nSecond line" {
			t.Errorf("message projection %+v", row)
		}
	}
	block := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{
		Kind: contracts.ToolTaskStatus, Summary: "Review", Args: `{"task_id":"private-id"}`, Status: "completed",
		TaskActivity: &contracts.TaskActivity{Status: "running", ElapsedSeconds: 61, LastActivitySecondsAgo: 3, LastTool: "read", LastReport: "Checking tests"},
	}}
	for _, language := range []string{"en", "zh-CN"} {
		row, ok := RowOf(block, false, language)
		if !ok || row.Label != "Check task status" || row.Detail != "Review" || !strings.Contains(row.Body, "Checking tests") ||
			!strings.Contains(row.Body, "read") || strings.Contains(row.Body, "private-id") || !strings.Contains(row.Body, i18n.Duration(language, 61_000)) {
			t.Errorf("status projection %+v", row)
		}
	}
}

func TestTitleLeavesTheReplyToTheCaller(t *testing.T) {
	if _, _, _, ok := Title(contracts.Block{Kind: "text", Text: "done"}); ok {
		t.Fatal("a text block is the reply, not a step of work")
	}
	if _, _, _, ok := Title(contracts.Block{Kind: "mystery"}); ok {
		t.Fatal("a block with nothing to name must not be named")
	}
}

func TestRowOfNarrationAndFailedCommand(t *testing.T) {
	note, ok := RowOf(textBlock("n", "I'll read the file first.\nA second sentence."), false, "en")
	if !ok || note.Kind != KindNote || note.Detail != "I'll read the file first." ||
		note.Body != "I'll read the file first.\nA second sentence." {
		t.Fatalf("narration row = %+v", note)
	}
	exit := 1
	block := toolBlock("c", contracts.ToolExec, func(t *contracts.ToolCall) {
		t.Command = "go build ./..."
		t.ExitCode = &exit
	})
	command, ok := RowOf(block, false, "en")
	if !ok || command.Kind != KindTool || !command.Toggle || command.Body != "$ go build ./..." {
		t.Fatalf("command row = %+v", command)
	}
	if command.Status != StatusFailed || command.ExitCode == nil || *command.ExitCode != 1 {
		t.Fatalf("a command that exited 1 must be failed with its code: %+v", command)
	}
}

func TestLayoutRowsKeepSubagentsOutsideActivityGroups(t *testing.T) {
	message := contracts.Message{ID: "entry", Blocks: []contracts.Block{
		toolBlock("read", contracts.ToolReadFile, nil),
		{ID: "agent", Subagent: &contracts.Subagent{ID: "agent", Name: "Explore", Task: "Inspect the implementation", Status: "running"}},
		toolBlock("write", contracts.ToolWriteFile, nil),
	}}
	for _, compact := range []bool{false, true} {
		rows := LayoutRows(message, compact)
		if len(rows) != 3 || len(rows[0].Activity) != 1 || rows[1].Block == nil || rows[1].Block.Subagent == nil || len(rows[2].Activity) != 1 {
			t.Fatalf("compact=%t grouped subagent with tools: %+v", compact, rows)
		}
	}
}

func TestLayoutRowsWithoutAReplyKeepsOnlyActivity(t *testing.T) {
	for _, mode := range []struct {
		name    string
		compact bool
	}{{"normal", false}, {"compact", true}} {
		t.Run(mode.name, func(t *testing.T) {
			message := contracts.Message{ID: "entry", Blocks: []contracts.Block{
				textBlock("blank", "  "),
				toolBlock("a", contracts.ToolReadFile, nil),
				{ID: "r", Kind: "reasoning", Text: "thinking"},
				toolBlock("b", contracts.ToolExec, nil),
			}}
			rows := LayoutRows(message, mode.compact)
			if len(rows) != 1 || rows[0].Block != nil || len(rows[0].Activity) != 3 {
				t.Fatalf("want one activity group without a reply: %+v", rows)
			}
			for index, id := range []string{"a", "r", "b"} {
				if row := rows[0].Activity[index]; row.ID != id {
					t.Fatalf("activity at %d is %q, want %q", index, row.ID, id)
				}
			}
		})
	}
}

// 流式思考的预览跟着末尾走，收起的行名用已定稿的首段：名字不能每个 token 都变。
func TestReasoningPreviewFollowsTheTailWhileItStreams(t *testing.T) {
	text := "The build fails.\nThe import"
	if got := Preview(text, true); got != "The import" {
		t.Fatalf("live preview = %q", got)
	}
	if got := Preview(text, false); got != "The build fails." {
		t.Fatalf("settled preview = %q", got)
	}
	if got := Lead("The build fails.\nThe import"); got != "The build fails." {
		t.Fatalf("lead = %q", got)
	}
	if got := Lead("The import"); got != "" {
		t.Fatalf("a paragraph that is not finished has no lead, got %q", got)
	}
}

func TestRowOfAReadNamesTheFileAndItsWindow(t *testing.T) {
	block := toolBlock("r", contracts.ToolReadFile, func(t *contracts.ToolCall) {
		t.Path = "internal/desktop/transcript.go"
		t.ReadLines = 40
		t.Output = "package desktop"
	})
	row, ok := RowOf(block, false, "en")
	if !ok {
		t.Fatal("the read was not projected")
	}
	if !row.File || row.Detail != "internal/desktop/transcript.go" {
		t.Fatalf("row = %+v", row)
	}
	if row.ReadLines != 40 || row.Body != "package desktop" {
		t.Fatalf("row = %+v", row)
	}
	if got := Basename(row.Detail); got != "transcript.go" {
		t.Fatalf("basename = %q", got)
	}
}

func TestRowOfAnEditCarriesItsDiffOnceItFinished(t *testing.T) {
	block := toolBlock("e", contracts.ToolEditFile, func(t *contracts.ToolCall) {
		t.Path = "a.go"
		t.Status = "completed"
		t.Diff = &contracts.Change{Path: "a.go", Additions: 12, Deletions: 3}
	})
	row, _ := RowOf(block, false, "en")
	if row.Change == nil || row.Change.Additions != 12 || row.Change.Deletions != 3 {
		t.Fatalf("row = %+v", row)
	}
	// 运行中的编辑还没有差值可报。
	running := toolBlock("e2", contracts.ToolEditFile, func(t *contracts.ToolCall) {
		t.Path = "a.go"
		t.Status = "running"
		t.Diff = &contracts.Change{Path: "a.go", Additions: 12}
	})
	if row, _ := RowOf(running, false, "en"); row.Change != nil {
		t.Fatalf("a running edit reported its diff: %+v", row)
	}
}

func TestRowOfAnInterruptedCallIsNotAFailure(t *testing.T) {
	block := toolBlock("c", contracts.ToolExec, func(t *contracts.ToolCall) {
		t.Status = "interrupted"
		t.Output = "cancelled"
	})
	row, _ := RowOf(block, false, "en")
	if row.Status != StatusInterrupted {
		t.Fatalf("status = %q", row.Status)
	}
	if row.Body != "cancelled" {
		t.Fatalf("body = %q", row.Body)
	}
}

func TestRowOfACommandCarriesHowLongItTook(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	finish := start.Add(1500 * time.Millisecond)
	block := toolBlock("c", contracts.ToolExec, func(t *contracts.ToolCall) {
		t.Command = "go test ./..."
		t.StartedAt = start
		t.FinishedAt = &finish
	})
	row, _ := RowOf(block, false, "en")
	if row.Duration != 1500*time.Millisecond {
		t.Fatalf("duration = %s", row.Duration)
	}
}

func TestRowOfATodoListReadsBackAsAChecklist(t *testing.T) {
	block := contracts.Block{ID: "t", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolTodo, Name: "update_plan", Status: "completed", Summary: "1/3", Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{
		{Text: "read the code", Status: "completed"},
		{Text: "write the test", Status: "in_progress"},
		{Text: "ship it", Status: "pending"},
	}}}}
	row, _ := RowOf(block, false, "en")
	if row.Detail != "1/3" {
		t.Fatalf("detail = %q", row.Detail)
	}
	if row.Body != "[x] read the code\n[~] write the test\n[ ] ship it" {
		t.Fatalf("body = %q", row.Body)
	}
}

func TestRowOfAQuestionNamesWhatWasAsked(t *testing.T) {
	block := contracts.Block{ID: "q", Kind: "tool", Tool: &contracts.ToolCall{Name: "request_user_input"}, Question: &contracts.Question{
		Pages:    []contracts.QuestionPage{{Header: "Language", Question: "Which language?"}},
		Answers:  []contracts.QuestionAnswer{{Options: []string{"English"}}},
		Resolved: true,
	}}
	row, _ := RowOf(block, false, "en")
	if row.Kind != KindQuestion || row.Detail != "Language" {
		t.Fatalf("row = %+v", row)
	}
	if row.Status != StatusDone {
		t.Fatalf("status = %q", row.Status)
	}
	if !strings.Contains(row.Body, "Which language?") || !strings.Contains(row.Body, "English") {
		t.Fatalf("body = %q", row.Body)
	}
}

func TestQuestionRecordAndSettledToolReportCompletion(t *testing.T) {
	blocks := []contracts.Block{
		{Kind: "question", Question: &contracts.Question{Resolved: true}},
		{Kind: "tool", Tool: &contracts.ToolCall{Name: "request_user_input", Status: "completed"}},
	}
	for _, block := range blocks {
		row, ok := RowOf(block, false, "en")
		if !ok || row.Kind != KindQuestion || row.Status != StatusDone {
			t.Fatalf("settled %s projected as %+v", block.Kind, row)
		}
	}
}

func TestRowOfAnErrorKeepsItsFirstLineOnTheRow(t *testing.T) {
	block := contracts.Block{ID: "e", Kind: "error", Text: "The provider refused.\nTry again later."}
	row, _ := RowOf(block, false, "en")
	if row.Status != StatusFailed || row.Detail != "The provider refused." {
		t.Fatalf("row = %+v", row)
	}
	if row.Body != "The provider refused.\nTry again later." {
		t.Fatalf("body = %q", row.Body)
	}
}

func TestRowOfAHookSaysWhichEventAndHowItEnded(t *testing.T) {
	block := contracts.Block{ID: "h", Kind: "hook", Hook: &contracts.HookRecord{
		Name: "format", Event: contracts.HookEvent("Stop"), Status: "failed", Details: "gofmt found 2 files",
	}}
	row, _ := RowOf(block, false, "en")
	if row.Kind != KindHook || row.Detail != "format" {
		t.Fatalf("row = %+v", row)
	}
	if row.HookEvent != "Stop" || row.Status != StatusFailed {
		t.Fatalf("row = %+v", row)
	}
	if row.Body != "gofmt found 2 files" {
		t.Fatalf("body = %q", row.Body)
	}
}

func textBlock(id, text string) contracts.Block {
	return contracts.Block{ID: id, Kind: "text", Text: text}
}

func tool(kind contracts.ToolKind, edit func(*contracts.ToolCall)) contracts.Block {
	return toolBlock("b", kind, edit)
}

func toolBlock(id string, kind contracts.ToolKind, edit func(*contracts.ToolCall)) contracts.Block {
	tool := &contracts.ToolCall{ID: id, Kind: kind}
	if edit != nil {
		edit(tool)
	}
	return contracts.Block{ID: id, Kind: "tool", Tool: tool}
}
