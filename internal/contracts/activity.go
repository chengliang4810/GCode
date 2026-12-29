package contracts

import (
	"fmt"
	"slices"
	"strings"
)

type ToolKind string

const (
	ToolExec                 ToolKind = "exec"
	ToolGrep                 ToolKind = "grep"
	ToolGlob                 ToolKind = "glob"
	ToolReadFile             ToolKind = "readFile"
	ToolWriteFile            ToolKind = "writeFile"
	ToolEditFile             ToolKind = "editFile"
	ToolWebFetch             ToolKind = "webFetch"
	ToolWebSearch            ToolKind = "webSearch"
	ToolHTML                 ToolKind = "html"
	ToolBrowser              ToolKind = "browser"
	ToolMemory               ToolKind = "memory"
	ToolTodo                 ToolKind = "todo"
	ToolTaskOutput           ToolKind = "taskOutput"
	ToolTaskStatus           ToolKind = "taskStatus"
	ToolSendMessage          ToolKind = "sendMessage"
	ToolRespondToCoordinator ToolKind = "respondToCoordinator"
	ToolTaskStop             ToolKind = "taskStop"
	ToolGoalUpdate           ToolKind = "goalUpdate"
	ToolGoalRead             ToolKind = "goalRead"
	ToolGoalCreate           ToolKind = "goalCreate"
	ToolAgent                ToolKind = "agent"
	ToolMCP                  ToolKind = "mcp"
	ToolUnknown              ToolKind = "unknown"
)

func BrowserToolNames() []string {
	return []string{
		"browser_open", "browser_read", "browser_read_dom", "browser_click", "browser_type",
		"browser_press", "browser_scroll", "browser_screenshot", "browser_console", "browser_eval",
		"browser_back", "browser_forward", "browser_reload", "browser_close",
	}
}

func (t ToolCall) Category() ToolKind {
	// Private tools must never use a generic renderer that reveals their payload.
	if t.Kind != "" && t.Name != "memory" && t.Name != "html_preview" && t.Name != "html_render" && !strings.HasPrefix(t.Name, "browser_") {
		return t.Kind
	}
	return ToolKindFor(t.Name)
}

func ToolKindFor(name string) ToolKind {
	switch name {
	case "shell":
		return ToolExec
	case "grep":
		return ToolGrep
	case "glob":
		return ToolGlob
	case "read":
		return ToolReadFile
	case "write":
		return ToolWriteFile
	case "edit":
		return ToolEditFile
	case "web_search":
		return ToolWebSearch
	case "web_fetch":
		return ToolWebFetch
	case "html_preview", "html_render":
		return ToolHTML
	case "memory":
		return ToolMemory
	case "update_plan":
		return ToolTodo
	case "subagent":
		return ToolAgent
	case "bash_output", "task_output":
		return ToolTaskOutput
	case "task_status":
		return ToolTaskStatus
	case "send_message":
		return ToolSendMessage
	case "respond_to_coordinator":
		return ToolRespondToCoordinator
	case "kill_shell", "task_stop":
		return ToolTaskStop
	case "get_goal":
		return ToolGoalRead
	case "create_goal":
		return ToolGoalCreate
	case "update_goal":
		return ToolGoalUpdate
	}
	if strings.HasPrefix(name, "mcp__") {
		return ToolMCP
	}
	if strings.HasPrefix(name, "browser_") && slices.Contains(BrowserToolNames(), name) {
		return ToolBrowser
	}
	return ToolUnknown
}

// TaskActivity is a point-in-time observation. It never includes tool arguments,
// model reasoning, command output, or the child's transcript.
type TaskActivity struct {
	TaskID                 string `json:"task_id"`
	Type                   string `json:"task_type"`
	Status                 string `json:"status"`
	ElapsedSeconds         int64  `json:"elapsed_seconds"`
	LastActivitySecondsAgo int64  `json:"last_activity_seconds_ago"`
	CurrentTool            string `json:"current_tool,omitempty"`
	LastTool               string `json:"last_tool,omitempty"`
	LastReport             string `json:"last_report,omitempty"`
}

func (t ToolCall) Failed() bool {
	return t.IsError || t.Status == "failed" || t.Status == "error" || (t.ExitCode != nil && *t.ExitCode != 0)
}

func (t ToolCall) IsQuestion() bool {
	return t.Name == "request_user_input"
}

// ActivitySummary is derived from actual ordered activity, never fixture labels.
// EditedFiles deduplicates paths across write/edit operations.
type ActivitySummary struct {
	ToolCalls      int `json:"toolCalls"`
	Commands       int `json:"commands"`
	EditedFiles    int `json:"editedFiles"`
	Reads          int `json:"reads"`
	Searches       int `json:"searches"`
	Fetches        int `json:"fetches"`
	BrowserActions int `json:"browserActions,omitempty"`
	Todos          int `json:"todos"`
	Other          int `json:"other"`
	Failed         int `json:"failed"`
	Thoughts       int `json:"thoughts"`
	Notes          int `json:"notes"`
	Subagents      int `json:"subagents"`
	Hooks          int `json:"hooks"`
}

func SummarizeActivity(blocks []Block) ActivitySummary {
	var summary ActivitySummary
	tools := make(map[string]ToolCall)
	order := []string{}
	seen := make(map[string]bool)
	for i, block := range blocks {
		if block.Tool != nil {
			if block.Tool.IsQuestion() {
				continue
			}
			id := block.Tool.ID
			if id == "" {
				id = fmt.Sprintf("block:%s:%d", block.ID, i)
			}
			previous, exists := tools[id]
			if !exists {
				order = append(order, id)
			}
			current := *block.Tool
			if exists {
				if current.Kind == "" {
					current.Kind = previous.Kind
				}
				if current.Name == "" {
					current.Name = previous.Name
				}
				if current.Path == "" {
					current.Path = previous.Path
				}
				if current.Diff == nil {
					current.Diff = previous.Diff
				}
			}
			tools[id] = current
			continue
		}
		if block.ID != "" && seen[block.ID] {
			continue
		}
		seen[block.ID] = true
		switch block.Kind {
		case "hook":
			if block.Hook != nil {
				summary.Hooks++
			}
		case "reasoning":
			if strings.TrimSpace(block.Text) != "" {
				summary.Thoughts++
			}
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				summary.Notes++
			}
		case "subagent":
			if block.Subagent != nil {
				summary.Subagents++
				summary.ToolCalls++
				summary.Other++
			}
		}
	}
	edited := make(map[string]bool)
	for _, id := range order {
		tool := tools[id]
		summary.ToolCalls++
		if tool.Failed() {
			summary.Failed++
		}
		switch tool.Category() {
		case ToolExec:
			summary.Commands++
		case ToolWriteFile, ToolEditFile:
			path := tool.Path
			if path == "" && tool.Diff != nil {
				path = tool.Diff.Path
			}
			if path == "" {
				path = "patch"
			}
			edited[path] = true
		case ToolReadFile:
			summary.Reads++
		case ToolWebSearch, ToolGrep, ToolGlob:
			summary.Searches++
		case ToolWebFetch:
			summary.Fetches++
		case ToolBrowser:
			summary.BrowserActions++
		case ToolTodo:
			summary.Todos++
		default:
			summary.Other++
		}
	}
	summary.EditedFiles = len(edited)
	return summary
}

func (s ActivitySummary) Label() string {
	segments := []string{}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	if s.Thoughts == 1 {
		segments = append(segments, "thought process")
	} else if s.Thoughts > 1 {
		segments = append(segments, fmt.Sprintf("thought %d times", s.Thoughts))
	}
	if s.Notes == 1 {
		segments = append(segments, "1 progress update")
	} else if s.Notes > 1 {
		segments = append(segments, fmt.Sprintf("%d progress updates", s.Notes))
	}
	baseStart := len(segments)
	if s.Hooks > 0 {
		segments = append(segments, "ran "+plural(s.Hooks, "hook", "hooks"))
	}
	if s.Commands > 0 {
		segments = append(segments, "ran "+plural(s.Commands, "command", "commands"))
	}
	if s.EditedFiles > 0 {
		segments = append(segments, "edited "+plural(s.EditedFiles, "file", "files"))
	}
	if s.Reads > 0 {
		segments = append(segments, "read "+plural(s.Reads, "file", "files"))
	}
	if s.Searches > 0 {
		segments = append(segments, "searched "+plural(s.Searches, "time", "times"))
	}
	if s.Fetches > 0 {
		segments = append(segments, "fetched "+plural(s.Fetches, "page", "pages"))
	}
	if s.BrowserActions > 0 {
		segments = append(segments, plural(s.BrowserActions, "browser action", "browser actions"))
	}
	if s.Todos > 0 {
		segments = append(segments, "updated todos")
	}
	if s.Other > 0 {
		segments = append(segments, "called "+plural(s.Other, "tool", "tools"))
	}
	if s.Failed > 0 {
		segments = append(segments, fmt.Sprintf("%d failed", s.Failed))
	}
	if baseStart < len(segments) && segments[baseStart] != "" {
		segments[baseStart] = strings.ToUpper(segments[baseStart][:1]) + segments[baseStart][1:]
	}
	label := strings.Join(segments, ", ")
	if label != "" {
		label = strings.ToUpper(label[:1]) + label[1:]
	}
	return label
}
