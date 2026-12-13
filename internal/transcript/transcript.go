// Package transcript projects conversation blocks into the rows both
// interfaces draw: one step of work per row, with the action word, the object
// it touched, the state it ended in, and the body it unfolds into.
//
// The projection is a pure function over contracts.Block. It imports neither
// mygo nor the desktop package, so the desktop shell and the phone can build the
// same row from the same block and neither owns the wording
// (docs/investigations/mobile-baocode-2026-12-01/survey.md §7). Labels are
// English keys: each caller translates them with its own i18n catalog, and the
// Chinese catalog already holds every key.
package transcript

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
)

// Kind is what one row is about. A caller draws the kinds it can; the kind
// never changes what the row says.
type Kind string

const (
	// KindTool is one tool call: a command, a read, an edit, a search.
	KindTool Kind = "tool"
	// KindReasoning is thinking. Its body is the reasoning text and its detail
	// is the first settled line.
	KindReasoning Kind = "reasoning"
	// KindNote is an assistant narration block that is not the reply: the work
	// a reply happened between.
	KindNote Kind = "note"
	// KindQuestion is an ask-the-user tool call.
	KindQuestion Kind = "question"
	// KindTodos is a checklist the host recorded.
	KindTodos Kind = "todos"
	// KindSubagent is a delegated agent session.
	KindSubagent Kind = "subagent"
	// KindHook is a host hook execution.
	KindHook Kind = "hook"
	// KindError is a failed call the host reported as an error block.
	KindError Kind = "error"
	// KindAttachment is a file or image the reply carries.
	KindAttachment Kind = "attachment"
	// KindArtifact is a generated image or rendered formula.
	KindArtifact Kind = "artifact"
	// KindAnnotation is a comment the reader left on the conversation.
	KindAnnotation Kind = "annotation"
)

// Status is where one step stands. A caller paints Failed and Interrupted with
// the theme's danger ink; Running and Done use the row's ordinary ink.
type Status string

const (
	StatusRunning     Status = "running"
	StatusDone        Status = "done"
	StatusFailed      Status = "failed"
	StatusInterrupted Status = "interrupted"
)

// Row is one step as a single line plus the body it unfolds into.
//
// Label and Detail are the line: what happened and what it happened to. They
// are untranslated English keys for Label and raw host data for Detail, because
// a detail is content (a file name, a command) and is never translated.
//
// The rest is what a line can state second: a status, a diff, an exit code, how
// long the step took and how many lines a read returned. A caller decides which
// of those it has room for; the projection only says what is true.
type Row struct {
	ID     string
	Kind   Kind
	Glyph  string
	Label  string
	Detail string
	// File marks Detail as a path, which a caller draws as a file badge
	// instead of plain text.
	File   bool
	Status Status
	Change *contracts.Change
	// ExitCode is the tool's own exit code when the host recorded one.
	ExitCode *int
	// Duration is how long the call took; zero when either end is unknown.
	Duration time.Duration
	// ReadLines is how many text lines a read returned; zero when the call
	// returned no line window.
	ReadLines int
	// HookEvent and HookStatus are the hook's own event and outcome.
	HookEvent  string
	HookStatus string
	// Toggle reports a body worth unfolding. A row without one draws no
	// disclosure.
	Toggle bool
	// Body is the unfolded body as plain text: a command and its output, a
	// read result, a reasoning text, a checklist.
	Body string
}

// Title returns the action word, the object it touched and the icon name of one
// block. The bool reports whether the block is a row this package names; a text
// block, which is the reply itself, is the caller's to place.
func Title(block contracts.Block) (label, detail, glyph string, ok bool) {
	if block.Hook != nil {
		return "Hook", block.Hook.Name, "widget", true
	}
	if block.Kind == "reasoning" {
		return "Thought process", "", "chat-round-line", true
	}
	if block.Subagent != nil {
		return "Agent", block.Subagent.Name, "bot", true
	}
	if block.Tool == nil {
		return "", "", "", false
	}
	t := block.Tool
	switch t.Category() {
	case contracts.ToolExec:
		if description := CommandDescription(t); description != "" {
			return "", description, "terminal", true
		}
		return "Run", firstNonempty(t.Command, t.Name), "terminal", true
	case contracts.ToolReadFile:
		return "Read", t.Path, "document", true
	case contracts.ToolWriteFile:
		return "Write", t.Path, "document-add", true
	case contracts.ToolEditFile:
		return "Edit", t.Path, "pen", true
	case contracts.ToolApplyPatch:
		return "Patch", firstNonempty(t.Path, "workspace"), "document", true
	case contracts.ToolSearch:
		return "Search file contents", firstNonempty(t.Summary, t.Path), "magnifer", true
	case contracts.ToolGlob:
		return "Find files", firstNonempty(t.Summary, t.Path), "folder-with-files", true
	case contracts.ToolDirectory:
		return "List directory", firstNonempty(t.Summary, t.Path), "folder-with-files", true
	case contracts.ToolWebFetch:
		return "Read web page", firstNonempty(t.Summary, t.Path), "global", true
	case contracts.ToolWebSearch:
		return "Search web", t.Summary, "global", true
	case contracts.ToolTodo:
		return "Update todos", firstNonempty(t.Summary, t.Args), "checklist", true
	case contracts.ToolTaskOutput:
		// 行里读给用户看的是任务名或命令行；任务编号是数据，不是描述。
		return "Read task output", firstNonempty(t.Summary, t.Command), "terminal", true
	case contracts.ToolTaskStop:
		return "Stop task", t.Summary, "terminal", true
	case contracts.ToolSkill:
		return "Use skill", t.Summary, "widget", true
	case contracts.ToolGoalRead:
		return "Read goal", t.Summary, "checklist", true
	case contracts.ToolGoalCreate:
		return "Create goal", t.Summary, "checklist", true
	case contracts.ToolWorkflow:
		return workflowToolTitle(t), t.Summary, "git-branch", true
	case contracts.ToolAgent:
		var args struct {
			TeamID string `json:"team_id"`
		}
		if json.Unmarshal([]byte(t.Args), &args) == nil && strings.TrimSpace(args.TeamID) != "" {
			return "Add team member", t.Summary, "bot", true
		}
		return "Start agent", t.Summary, "bot", true
	case contracts.ToolMCP:
		return "Call tool", t.Summary, "widget", true
	default:
		switch t.Name {
		case "ReadSession":
			detail := ""
			if t.SessionReadPage > 0 {
				detail = fmt.Sprintf("#%d", t.SessionReadPage)
			}
			return "Read conversation", detail, "chat-round-line", true
		case "TeamCreate":
			return "Create team", CommandDescription(t), "bot", true
		case "TeamAddMember":
			return "Add team member", CommandDescription(t), "bot", true
		case "TeamTask":
			return teamTaskTitle(t.Args), CommandDescription(t), "checklist", true
		case "SendMessage":
			var args struct {
				To string `json:"to"`
			}
			if json.Unmarshal([]byte(t.Args), &args) == nil && strings.TrimSpace(args.To) == "*" {
				return "Broadcast team message", "", "chat-round-line", true
			}
			return "Send team message", "", "chat-round-line", true
		case "TeamFinish":
			return "Finish team", "", "bot", true
		case "ContextStatus":
			return "View context status", "", "widget", true
		case "CompressContext":
			return "Compress context", "", "widget", true
		case "SearchContext":
			return "Search context history", "", "widget", true
		case "DecompressContext":
			return "Read archived context", "", "widget", true
		}
		return "Tool", firstNonempty(t.Name, t.Summary), "widget", true
	}
}

func teamTaskTitle(arguments string) string {
	var args *struct {
		Action  string `json:"action"`
		OwnerID string `json:"owner_id"`
		Title   string `json:"title"`
		TaskID  string `json:"task_id"`
		Status  string `json:"status"`
		Result  string `json:"result"`
	}
	if json.Unmarshal([]byte(arguments), &args) != nil || args == nil {
		return "Team task"
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		// TeamTask accepts an omitted action and infers it from the supplied fields.
		switch {
		case strings.TrimSpace(args.Title) != "":
			action = "add"
		case args.TaskID != "" || args.Status != "" || args.Result != "":
			action = "update"
		default:
			action = "list"
		}
	}
	if strings.TrimSpace(args.OwnerID) != "" && (action == "add" || action == "create" || action == "update") {
		return "Assign team task"
	}
	switch action {
	case "add", "create":
		return "Create team task"
	case "update":
		return "Update team task"
	case "list":
		return "View team tasks"
	case "claim":
		return "Claim team task"
	case "complete":
		return "Mark team task complete"
	case "block":
		return "Mark team task blocked"
	case "retry":
		return "Retry team task"
	case "cancel":
		return "Cancel team task"
	case "set_member_model":
		return "Adjust team member model settings"
	default:
		return "Team task"
	}
}

// RowOf projects one block into a row. The bool is false for a block this
// package does not name, which a caller draws itself or not at all.
func RowOf(block contracts.Block, live bool) (Row, bool) {
	row := Row{ID: block.ID, Toggle: true}
	switch {
	case block.Hook != nil:
		row.Kind, row.Glyph, row.Label = KindHook, "widget", "Hook"
		row.Detail = block.Hook.Name
		row.HookEvent, row.HookStatus = string(block.Hook.Event), block.Hook.Status
		row.ExitCode = block.Hook.ExitCode
		row.Body = block.Hook.Details
		row.Status = hookStatus(block.Hook.Status)
	case block.Kind == "reasoning":
		row.Kind, row.Glyph, row.Label = KindReasoning, "chat-round-line", "Thought process"
		row.Detail = Preview(block.Text, live)
		row.Body = strings.TrimSpace(block.Text)
		if live {
			row.Status = StatusRunning
		} else {
			row.Status = StatusDone
		}
	case block.Kind == "text":
		// LayoutRows includes progress narration in a compact activity group.
		row.Kind, row.Glyph, row.Label = KindNote, "pen", "Progress update"
		row.Detail = Preview(block.Text, live)
		row.Body = strings.TrimSpace(block.Text)
		if live {
			row.Status = StatusRunning
		} else {
			row.Status = StatusDone
		}
	case block.Subagent != nil:
		row.Kind, row.Glyph, row.Label = KindSubagent, "bot", "Agent"
		row.Detail = firstNonempty(block.Subagent.Name, block.Subagent.Task)
		row.Body = strings.TrimSpace(block.Subagent.Task)
		row.Status = subagentStatus(block.Subagent.Status)
	case block.Question != nil || block.Tool != nil && block.Tool.IsQuestion():
		row.Kind, row.Glyph, row.Label = KindQuestion, "widget", "Question"
		row.Detail = questionDetail(block.Question)
		row.Body = questionBody(block.Question)
		if block.Question != nil && block.Question.Resolved {
			row.Status = StatusDone
		} else if block.Tool != nil {
			row.Status = toolStatus(block.Tool)
		} else {
			row.Status = StatusRunning
		}
	case block.Tool != nil:
		label, detail, glyph, known := Title(block)
		if !known {
			return Row{}, false
		}
		row.Kind, row.Label, row.Detail, row.Glyph = KindTool, label, detail, glyph
		row.File = IsFile(block)
		row.Status = toolStatus(block.Tool)
		row.ExitCode = block.Tool.ExitCode
		row.ReadLines = block.Tool.ReadLines
		row.Duration = toolDuration(block.Tool)
		if block.Tool.Status == "completed" && !block.Tool.Failed() {
			row.Change = block.Tool.Diff
		}
		row.Body = ToolBody(block)
	case block.Kind == "todos" || block.Kind == "todo":
		row.Kind, row.Glyph, row.Label = KindTodos, "checklist", "Todo"
		row.Detail = todoProgress(block.Todos)
		row.Body = TodoBody(block.Todos)
		row.Status = StatusDone
	case block.Kind == "error":
		row.Kind, row.Glyph, row.Label = KindError, "widget", "Error"
		row.Detail = firstLine(block.Text)
		row.Body = strings.TrimSpace(block.Text)
		row.Status = StatusFailed
	case block.Kind == "attachment":
		row.Kind, row.Glyph, row.Label = KindAttachment, "document", "Attachment"
		if block.Attachment != nil {
			row.Detail = block.Attachment.Name
		}
	case block.Kind == "artifact":
		row.Kind, row.Glyph, row.Label = KindArtifact, "image", "Artifact"
	case block.Kind == "annotation":
		row.Kind, row.Glyph, row.Label = KindAnnotation, "pen", "Note"
		row.Detail = firstLine(block.Text)
		row.Body = strings.TrimSpace(block.Text)
	default:
		return Row{}, false
	}
	if row.Body == "" {
		row.Toggle = false
	}
	return row, true
}

// Preview is the one line a shut row shows for a body that has many: the first
// non-empty line with its markdown emphasis removed. A live reasoning row keeps
// the last line it has, so the preview reads as the thought arriving rather than
// as one that moved on.
func Preview(text string, live bool) string {
	preview := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		preview = strings.Join(strings.Fields(strings.ReplaceAll(line, "**", "")), " ")
		if !live {
			break
		}
	}
	return preview
}

// Lead is the name a still-streaming reasoning row can be called by: its first
// settled paragraph, which ends in a newline. Until that paragraph is done the
// lead is empty, and the row is named by its action word alone.
func Lead(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if i == len(lines)-1 && !strings.HasSuffix(text, "\n") {
			return ""
		}
		return strings.Join(strings.Fields(strings.ReplaceAll(line, "**", "")), " ")
	}
	return ""
}

// Basename is a path's last part. Both interfaces show a file's name on the row
// and keep the whole path for the accessibility label: at 360 DIP a path takes
// the line the file name needs.
func Basename(path string) string {
	parts := strings.FieldsFunc(strings.TrimRight(path, "/\\"), func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return path
}

// IsFile reports whether Detail is a path the row shows as a file: a read, a
// write, an edit or a patch names a file; a command names itself.
func IsFile(block contracts.Block) bool {
	if block.Tool == nil || block.Tool.Path == "" {
		return false
	}
	switch block.Tool.Category() {
	case contracts.ToolReadFile, contracts.ToolWriteFile, contracts.ToolEditFile, contracts.ToolApplyPatch:
		return true
	}
	return false
}

// ToolBody is the text a tool row unfolds into: the command it ran with its
// output, or the result the host recorded. It is what a caller shows under a
// height cap, not the rich detail the desktop renders.
func ToolBody(block contracts.Block) string {
	tool := block.Tool
	if tool == nil {
		return ""
	}
	if tool.Category() == contracts.ToolTodo && len(block.Todos) > 0 {
		return TodoBody(block.Todos)
	}
	parts := make([]string, 0, 2)
	if tool.Command != "" {
		parts = append(parts, "$ "+tool.Command)
	}
	if output := strings.TrimSpace(tool.Output); output != "" {
		parts = append(parts, output)
	} else if args := strings.TrimSpace(tool.Args); args != "" {
		parts = append(parts, args)
	}
	return strings.Join(parts, "\n")
}

// TodoBody renders a checklist the way both interfaces read it back: one line
// per item, with the prerequisite on the following line when present.
func TodoBody(todos []contracts.Todo) string {
	lines := make([]string, 0, len(todos))
	for _, item := range todos {
		mark := "[ ]"
		switch item.Status {
		case "completed":
			mark = "[x]"
		case "in_progress":
			mark = "[~]"
		case "waiting":
			mark = "[…]"
		}
		line := mark + " " + item.Text
		if item.WaitReason != "" {
			line += "\n  " + item.WaitReason
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func todoProgress(todos []contracts.Todo) string {
	if len(todos) == 0 {
		return ""
	}
	done := 0
	for _, item := range todos {
		if item.Status == "completed" {
			done++
		}
	}
	return fmt.Sprintf("%d/%d", done, len(todos))
}

func questionDetail(question *contracts.Question) string {
	if question == nil || len(question.Pages) == 0 {
		return ""
	}
	page := question.Pages[0]
	return firstNonempty(page.Header, page.Question)
}

func questionBody(question *contracts.Question) string {
	if question == nil {
		return ""
	}
	lines := make([]string, 0, len(question.Pages)+len(question.Answers))
	for _, page := range question.Pages {
		if page.Question != "" {
			lines = append(lines, page.Question)
		}
	}
	for _, answer := range question.Answers {
		switch {
		case answer.Text != "":
			lines = append(lines, answer.Text)
		case len(answer.Options) > 0:
			lines = append(lines, strings.Join(answer.Options, ", "))
		}
	}
	return strings.Join(lines, "\n")
}

// toolStatus is the state a tool row reports. A call that ended in failure says
// so before its exit code does; a call the host interrupted is not a failure.
func toolStatus(tool *contracts.ToolCall) Status {
	switch {
	case tool == nil:
		return StatusDone
	case tool.Status == "interrupted":
		return StatusInterrupted
	case tool.Failed():
		return StatusFailed
	case tool.Status == "running" && tool.FinishedAt == nil:
		return StatusRunning
	}
	return StatusDone
}

func hookStatus(status string) Status {
	switch status {
	case "failed", "blocked":
		return StatusFailed
	}
	return StatusDone
}

func subagentStatus(status string) Status {
	switch status {
	case "running":
		return StatusRunning
	case "failed":
		return StatusFailed
	case "stopped", "interrupted":
		return StatusInterrupted
	}
	return StatusDone
}

func toolDuration(tool *contracts.ToolCall) time.Duration {
	if tool == nil || tool.FinishedAt == nil || tool.StartedAt.IsZero() {
		return 0
	}
	if tool.FinishedAt.Before(tool.StartedAt) {
		return 0
	}
	return tool.FinishedAt.Sub(tool.StartedAt)
}

// CommandDescription is what a command call is for, as the host published it.
// The core already names the command's purpose in the call's summary; a summary
// that only repeats the tool's own name describes nothing and is dropped.
func CommandDescription(tool *contracts.ToolCall) string {
	description := strings.TrimSpace(tool.Summary)
	if description == strings.TrimSpace(tool.Name) {
		return ""
	}
	return description
}

// workflowToolTitle 给工作流工具行一个短标题。工具行说明这一次工具动作，
// 不复制运行图：阶段线与状态属于运行卡和详情。
func workflowToolTitle(tool *contracts.ToolCall) string {
	switch tool.Name {
	case "CreateWorkflow":
		return "Start workflow"
	case "AmendWorkflow":
		return "Amend workflow"
	case "SaveWorkflow":
		return "Save workflow"
	case "ListSavedWorkflows":
		return "List saved workflows"
	case "EvalWorkflowSnippet":
		return "Check workflow script"
	case "ListWorkflowRuns":
		return "List workflow runs"
	case "GetWorkflowRun":
		return "Read workflow run"
	case "ResumeWorkflowRun":
		return "Resume workflow run"
	case "ResolveWorkflowQuestion":
		return "Answer workflow question"
	default:
		return "Fill workflow hole"
	}
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
