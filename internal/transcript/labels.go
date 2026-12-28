package transcript

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TaskStatusLabel(status string) string {
	switch status {
	case "running":
		return "Running"
	case "awaiting_input":
		return "Awaiting input"
	case "completed":
		return "Completed"
	case "failed":
		return "Failed"
	case "killed", "interrupted":
		return "Stopped"
	case "stopping":
		return "Stop requested"
	}
	return status
}

func browserAction(name string) string {
	switch name {
	case "browser_open":
		return "Open web page"
	case "browser_read":
		return "Read web page"
	case "browser_read_dom":
		return "Inspect page elements"
	case "browser_click":
		return "Click page element"
	case "browser_type":
		return "Fill page field"
	case "browser_press":
		return "Press page key"
	case "browser_scroll":
		return "Scroll page"
	case "browser_screenshot":
		return "Capture web page"
	case "browser_console":
		return "Read browser console"
	case "browser_eval":
		return "Run local page script"
	case "browser_back":
		return "Navigate back"
	case "browser_forward":
		return "Navigate forward"
	case "browser_reload":
		return "Reload page"
	case "browser_close":
		return "Close tab"
	}
	return "Browser"
}

func activityStatus(language string, tool *contracts.ToolCall) string {
	switch toolStatus(tool) {
	case StatusRunning:
		return i18n.In(language, "Running")
	case StatusInterrupted:
		return i18n.In(language, "Interrupted")
	case StatusFailed:
		return i18n.In(language, "Failed")
	}
	return i18n.In(language, "Completed")
}

func taskActivityBody(language string, activity contracts.TaskActivity) string {
	lines := []string{
		i18n.In(language, "Task status: %s", i18n.In(language, TaskStatusLabel(activity.Status))),
		i18n.In(language, "Elapsed time: %s", i18n.Duration(language, activity.ElapsedSeconds*1000)),
		i18n.In(language, "Last activity: %s ago", i18n.Duration(language, activity.LastActivitySecondsAgo*1000)),
	}
	if activity.CurrentTool != "" {
		lines = append(lines, i18n.In(language, "Current tool: %s", activity.CurrentTool))
	} else if activity.LastTool != "" {
		lines = append(lines, i18n.In(language, "Last tool: %s", activity.LastTool))
	}
	if activity.LastReport != "" {
		lines = append(lines, i18n.In(language, "Latest update: %s", activity.LastReport))
	}
	return strings.Join(lines, "\n")
}

// SummaryLabel formats the counts shown in an activity group's title.
func SummaryLabel(language string, summary contracts.ActivitySummary) string {
	if i18n.Normalize(language) == i18n.English {
		return summary.Label()
	}
	var parts []string
	for _, item := range []struct {
		count int
		key   string
	}{
		{summary.Thoughts, "Thought %d times"}, {summary.Notes, "%d progress updates"},
		{summary.Hooks, "Ran %d hooks"},
		{summary.Commands, "Ran %d commands"}, {summary.EditedFiles, "Edited %d files"},
		{summary.Reads, "Read %d files"}, {summary.Searches, "Searched %d times"},
		{summary.Fetches, "Fetched %d pages"}, {summary.BrowserActions, "%d browser actions"},
		{summary.Todos, "Updated %d todos"},
		{summary.Other, "Called %d tools"}, {summary.Failed, "%d failed"},
	} {
		if item.count > 0 {
			parts = append(parts, i18n.In(language, item.key, item.count))
		}
	}
	return strings.Join(parts, ", ")
}
