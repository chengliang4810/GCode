package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/htmlrender"
	"gcode/internal/model"
	"gcode/internal/session/delegation"
	"gcode/internal/session/progress"
)

// NewToolCall projects model input once, before local or remote publication.
func NewToolCall(call model.Call, started time.Time) *contracts.ToolCall {
	tool := contracts.ToolCall{
		ID: call.ID, Kind: contracts.ToolKindFor(call.Name), Name: call.Name,
		Status: "running", StartedAt: started,
	}
	if tool.Kind == contracts.ToolHTML {
		var input struct{ Title string }
		if call.Name == "html_render" && json.Unmarshal([]byte(call.Arguments), &input) == nil {
			tool.Summary = htmlrender.Title(input.Title)
		}
		return &tool
	}
	if tool.Kind == contracts.ToolBrowser {
		var input struct{ Action, Mode, URL string }
		if json.Unmarshal([]byte(call.Arguments), &input) != nil {
			return &tool
		}
		switch call.Name {
		case "browser_navigate":
			switch input.Action {
			case "open":
				tool.Command = input.Action
				if u, err := url.Parse(input.URL); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
					tool.Summary = u.Host
				}
			case "back", "forward", "reload", "close":
				tool.Command = input.Action
			}
		case "browser_read":
			switch input.Mode {
			case "text", "dom", "console":
				tool.Command = input.Mode
			}
		case "browser_interact":
			switch input.Action {
			case "click", "type", "press", "scroll":
				tool.Command = input.Action
			}
		}
		return &tool
	}
	// Memory arguments and results belong only to the model transcript.
	if tool.Kind == contracts.ToolMemory {
		var input struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(call.Arguments), &input) == nil {
			switch input.Action {
			case "search", "remember", "update", "forget":
				tool.Summary = input.Action
			}
		}
		return &tool
	}
	tool.Args = call.Arguments
	var args struct {
		Skill       string                  `json:"skill"`
		Command     string                  `json:"command"`
		TaskID      string                  `json:"task_id"`
		To          string                  `json:"to"`
		Summary     string                  `json:"summary"`
		Message     string                  `json:"message"`
		Path        string                  `json:"path"`
		Description string                  `json:"description"`
		Pattern     string                  `json:"pattern"`
		Query       string                  `json:"query"`
		URL         string                  `json:"url"`
		Task        string                  `json:"task"`
		AgentType   string                  `json:"agent"`
		Tasks       []delegation.Assignment `json:"tasks"`
		Status      string                  `json:"status"`
		Objective   string                  `json:"objective"`
		Cursor      string                  `json:"cursor"`
	}
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		if tool.Kind != contracts.ToolGoalCreate {
			tool.Summary = call.Name
		}
		return &tool
	}
	tool.Command = args.Command
	tool.Path = args.Path
	switch tool.Kind {
	case contracts.ToolTaskOutput, contracts.ToolTaskStop, contracts.ToolTaskStatus:
		// 参数里只有任务编号。这一行读给用户看的是任务名，由引擎按任务
		// 注册表补；补不到就留空，界面不拿编号顶替名字。
		tool.TaskID = args.TaskID
	case contracts.ToolSendMessage:
		tool.TaskID, tool.Command = args.To, strings.TrimSpace(args.Message)
		tool.Summary = strings.Join(strings.Fields(args.Summary), " ")
	case contracts.ToolAgent:
		tool.Summary, tool.Command = args.AgentType, args.Task
		if len(args.Tasks) > 0 {
			agents := make([]string, 0, len(args.Tasks))
			for _, task := range args.Tasks {
				agents = append(agents, task.Agent)
			}
			tool.Summary = strings.Join(agents, ", ")
		}
	case contracts.ToolGoalRead:
		tool.Summary = ""
	case contracts.ToolGoalCreate:
		tool.Summary = strings.Join(strings.Fields(args.Objective), " ")
	case contracts.ToolGoalUpdate:
		tool.Summary = args.Status
	case contracts.ToolMCP:
		service, operation, _ := strings.Cut(strings.TrimPrefix(call.Name, "mcp__"), "__")
		tool.Summary = service + ": " + operation
	case contracts.ToolTodo:
		if update, err := progress.Parse(json.RawMessage(call.Arguments)); err == nil {
			tool.Summary = update.Summary()
		} else {
			tool.Summary = call.Name
		}
	case contracts.ToolWebFetch:
		tool.Summary = args.URL
	case contracts.ToolGrep, contracts.ToolGlob:
		tool.Summary = args.Pattern
	case contracts.ToolWebSearch:
		tool.Summary = args.Query
	default:
		switch call.Name {
		case "skill":
			tool.Summary = strings.TrimSpace(args.Skill + " " + args.Query)
		case "read_session":
			tool.SessionReadPage, _ = sessionReadCursor(args.Cursor)
		default:
			tool.Summary = strings.TrimSpace(call.Name)
			if tool.Kind == contracts.ToolExec && args.Description != "" {
				tool.Summary = args.Description
			}
		}
	}
	return &tool
}

func taskStopPresentation(tool *contracts.ToolCall, data any) {
	result, ok := data.(map[string]any)
	if !ok {
		return
	}
	status, ok := result["status"].(string)
	if !ok {
		return
	}
	tool.TaskStatus = status
	tool.Command, _ = result["command"].(string)
	description, _ := result["description"].(string)
	if description != "" {
		tool.Summary = description
	}
	tool.Output = ""
}

func goalReadPresentation(tool *contracts.ToolCall, data any) {
	goal, ok := data.(*contracts.SessionGoal)
	if !ok {
		return
	}
	tool.GoalSnapshot = goal.Clone()
	if goal != nil {
		tool.Summary = goal.Objective
	}
	tool.Output = ""
}

// TaskOutput has two current result shapes: an owned command wraps its task,
// while a subagent returns the task fields directly. Project either at the
// event boundary so clients display the result instead of a protocol envelope.
func taskOutputPresentation(tool *contracts.ToolCall, data any) {
	result, ok := data.(map[string]any)
	if !ok {
		return
	}
	if task, ok := result["task"].(map[string]any); ok {
		result = task
	}
	output, ok := result["output"].(string)
	if !ok {
		return
	}
	tool.Output = output
	if id, ok := result["task_id"].(string); ok && id != "" {
		tool.TaskID = id
	}
	tool.TaskStatus, _ = result["status"].(string)
	tool.Command, _ = result["command"].(string)
	description, _ := result["description"].(string)
	// 结果里的任务名优先；其次是工具行已有的名字，最后才是命令行，始终
	// 不拿编号顶替名字。
	switch {
	case strings.TrimSpace(description) != "":
		tool.Summary = description
	case strings.TrimSpace(tool.Summary) == "" && strings.TrimSpace(tool.Command) != "":
		tool.Summary = tool.Command
	}
	switch code := result["exit_code"].(type) {
	case int:
		tool.ExitCode = &code
	case float64:
		value := int(code)
		tool.ExitCode = &value
	}
}

// readLineCount reads the text window a Read actually returned. Image reads
// and rewrites that replaced the typed result report none.
func readLineCount(data any) int {
	result, ok := data.(map[string]any)
	if !ok || result["type"] != "text" {
		return 0
	}
	file, ok := result["file"].(map[string]any)
	if !ok {
		return 0
	}
	// A hook rewrite arrives as decoded JSON, where every number is float64.
	switch lines := file["numLines"].(type) {
	case int:
		return max(lines, 0)
	case float64:
		return max(int(lines), 0)
	}
	return 0
}

func completePlan(tool *contracts.ToolCall, data any) {
	update, ok := data.(contracts.PlanProgress)
	if !ok {
		var err error
		update, err = progress.Parse(json.RawMessage(tool.Args))
		if err != nil {
			return
		}
	}
	tool.Progress = &update
	tool.Summary = update.Summary()
}

func ShowTool(message *contracts.Message, next *contracts.ToolCall, changed bool) {
	for i := range message.Blocks {
		prev := message.Blocks[i].Tool
		if prev == nil || prev.ID != next.ID {
			continue
		}
		if changed {
			next.StartedAt = prev.StartedAt
			if next.Kind == contracts.ToolMCP {
				next.Summary = prev.Summary
			}
		}
		message.Blocks[i].Tool = next
		return
	}
	if !changed {
		message.Blocks = append(message.Blocks, contracts.Block{ID: next.ID, Kind: "tool", Tool: next})
	}
}

func FinishTool(message *contracts.Message, event agent.ToolEnded, at time.Time, changes []contracts.Change) bool {
	for i := range message.Blocks {
		tool := message.Blocks[i].Tool
		if tool == nil || tool.ID != event.Call.ID {
			continue
		}
		switch tool.Category() {
		case contracts.ToolMemory:
		case contracts.ToolHTML:
			if event.Err != nil {
				tool.Output = event.Err.Error()
			} else if file, ok := event.Data.(contracts.Attachment); ok && tool.Name == "html_render" {
				message.Blocks[i].Attachment = &file
			}
		case contracts.ToolBrowser:
			tool.Args, tool.Output = "", ""
			if preview, ok := event.Data.(contracts.Attachment); ok && tool.Name == "browser_screenshot" && event.Err == nil {
				message.Blocks[i].Attachment = &preview
			}
		default:
			tool.Output = event.Output
		}
		tool.FinishedAt = &at
		if tool.IsQuestion() && errors.Is(event.Err, context.Canceled) {
			tool.Status = "interrupted"
			tool.IsError = false
			return true
		}
		tool.IsError = event.Err != nil
		tool.Status = "completed"
		if len(changes) > 0 && (tool.Kind == contracts.ToolWriteFile || tool.Kind == contracts.ToolEditFile) {
			tool.Diff = &changes[0]
		}
		if event.Err != nil {
			tool.Status = "failed"
			return true
		}
		switch tool.Kind {
		case contracts.ToolTodo:
			completePlan(tool, event.Data)
		case contracts.ToolReadFile:
			tool.ReadLines = readLineCount(event.Data)
		case contracts.ToolTaskOutput:
			taskOutputPresentation(tool, event.Data)
		case contracts.ToolTaskStatus:
			if activity, ok := event.Data.(contracts.TaskActivity); ok {
				tool.TaskActivity = &activity
				tool.TaskID, tool.TaskStatus, tool.Output = activity.TaskID, activity.Status, ""
			}
		case contracts.ToolSendMessage:
			tool.Output = ""
		case contracts.ToolTaskStop:
			taskStopPresentation(tool, event.Data)
		case contracts.ToolGoalRead, contracts.ToolGoalCreate, contracts.ToolGoalUpdate:
			goalReadPresentation(tool, event.Data)
		}
		return true
	}
	return false
}
