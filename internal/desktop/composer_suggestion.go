package desktop

import (
	"strings"

	"gcode/internal/contracts"
)

// Suggestions are derived only from this turn, never a different project's draft.
func (a *App) nextPrompt(p composerSurfaceProps, s *promptEditor) string {
	if s.scope == "" || p.editing || p.sending || s.doc.Text().Len() != 0 || *p.draft != "" || s.preedit != "" || s.open || p.isRunning() || p.inputDisabled != nil && p.inputDisabled() {
		return ""
	}
	a.transcriptUpdates().Get()
	a.stagedComposerUpdates().Get()
	if !a.draftContent(s.scope, p.controls.side).empty() {
		return ""
	}
	messages := a.state.Messages[s.scope]
	if len(messages) == 0 {
		return ""
	}
	last := messages[len(messages)-1]
	if last.Role != "assistant" || last.Streaming || contracts.RetryableRunID(a.state, s.scope) != "" {
		return ""
	}
	start := len(messages) - 1
	for start > 0 && messages[start-1].Role != "user" {
		start--
	}
	if _, plan := contracts.LatestProgress(messages[start:]); plan != nil {
		if _, i := plan.Counts(); i >= 0 {
			step := strings.Join(strings.Fields(plan.Plan[i].Text), " ")
			if step != "" && len([]rune(step)) <= 100 {
				return tr("Continue with this step: %s", step)
			}
		}
	}
	if len(last.FileChanges) > 0 {
		return tr("Review the changes and run the relevant tests.")
	}
	text := strings.TrimSpace(contracts.MessageText(last))
	if text == "" {
		return ""
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#*- "))
		for _, prefix := range []string{"下一步：", "建议下一步：", "Next step:", "Next steps:"} {
			if task, ok := strings.CutPrefix(line, prefix); ok {
				task = strings.TrimSpace(task)
				if task != "" && len([]rune(task)) <= 100 {
					return tr("Continue with this step: %s", task)
				}
			}
		}
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(text, "失败") || strings.Contains(lower, "failed") || strings.Contains(lower, "error:"):
		return tr("Investigate the failure and propose a fix.")
	case strings.Contains(text, "```"):
		return tr("Add tests for the example and cover edge cases.")
	case strings.HasSuffix(text, "?") || strings.HasSuffix(text, "？"):
		return tr("Which option do you recommend, and why?")
	case strings.Contains(text, "建议") || strings.Contains(lower, "recommend"):
		return tr("Turn the recommendation into a concrete implementation plan.")
	}
	return ""
}
