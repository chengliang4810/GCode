package transcript

import (
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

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
		{summary.Fetches, "Fetched %d pages"}, {summary.Todos, "Updated %d todos"},
		{summary.Other, "Called %d tools"}, {summary.Failed, "%d failed"},
	} {
		if item.count > 0 {
			parts = append(parts, i18n.In(language, item.key, item.count))
		}
	}
	return strings.Join(parts, ", ")
}
