package transcript

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"
)

func StorageWaitCaption(status contracts.SessionStatus, translate func(string) string) string {
	translate = phaseTranslator(translate)
	if status == contracts.Working || status == contracts.AwaitingInput {
		return translate("Host disk full. Free space to resume.")
	}
	return translate("Host disk full. Waiting to save.")
}

// PhaseCaption formats the latest activity of a run. The caller supplies the
// current UI translation, or nil to keep the source language.
func PhaseCaption(run contracts.Run, messages []contracts.Message, root string, translate func(string) string) string {
	translate = phaseTranslator(translate)
	if run.Status == contracts.RunStatusStopping {
		return translate("Stopping…")
	}
	if run.Status == contracts.RunStatusRunning && run.Compacting {
		return translate("Compressing context")
	}
	if run == (contracts.Run{}) {
		return translate("Waiting for the model")
	}
	// Prefer a blocking child in this turn, then fall back to its latest activity.
	last, edited, found := turnPhaseActivity(messages, run.ID)
	if !found {
		return translate("Waiting for the model")
	}
	switch {
	case foregroundSubagentRunning(last.Subagent):
		return translate("Waiting for the subagent")
	case last.Tool != nil:
		return toolPhaseText(last.Tool, edited, root, translate)
	case last.Kind == "reasoning":
		return translate("Thinking")
	default:
		return translate("Waiting for the model")
	}
}

// ToolPhaseCaption formats one tool and the number of distinct edited files in
// its turn. translate may be nil to keep the source language.
func ToolPhaseCaption(tool *contracts.ToolCall, turn []contracts.Block, root string, translate func(string) string) string {
	return toolPhaseText(tool, editedFileCount(turn), root, phaseTranslator(translate))
}

func phaseTranslator(translate func(string) string) func(string) string {
	if translate == nil {
		return func(label string) string { return label }
	}
	return translate
}

func foregroundSubagentRunning(child *contracts.Subagent) bool {
	return child != nil && !child.Background && child.Status == "running"
}

func turnPhaseActivity(messages []contracts.Message, turnID string) (contracts.Block, int, bool) {
	var last contracts.Block
	paths := map[string]bool{}
	edited, found := 0, false
	for _, message := range messages {
		if message.Role != "assistant" || message.TurnID != turnID {
			continue
		}
		for _, block := range message.Blocks {
			if foregroundSubagentRunning(block.Subagent) {
				return block, 0, true
			}
			if block.Subagent != nil && block.Subagent.Background {
				continue
			}
			if block.Tool.CompletedPlan() != nil {
				if last.Tool == nil || last.Tool.Status != "running" {
					last = contracts.Block{}
					found = false
				}
				continue
			}
			if block.Tool != nil {
				switch block.Tool.Category() {
				case contracts.ToolEditFile, contracts.ToolWriteFile:
					if block.Tool.Path != "" {
						paths[block.Tool.Path] = true
					}
				}
			}
			switch block.Kind {
			case "reasoning", "tool", "toolCall", "toolResult", "subagent", "question":
				last, edited, found = block, max(1, len(paths)), true
			}
		}
	}
	return last, edited, found
}

func toolPhaseText(tool *contracts.ToolCall, edited int, root string, translate func(string) string) string {
	switch category := tool.Category(); category {
	case contracts.ToolExec:
		// The run's own description says what the command is for, which reads
		// better than the whole command line. The core already publishes it as
		// the call's summary; the command is the fallback, and the tool name is
		// the last one so the label is never empty.
		target := firstNonempty(CommandDescription(tool), tool.Command, tool.Name)
		return phaseTarget(target)
	case contracts.ToolReadFile:
		target := tool.Path
		if target == "" {
			target = tool.Summary
		} else if relative := RelativeActivityPath(target, root); relative != "" {
			target = relative
		}
		return fmt.Sprintf(translate("Reading %s"), phaseTarget(target))
	case contracts.ToolEditFile, contracts.ToolWriteFile:
		return fmt.Sprintf(translate("Editing %d files"), edited)
	default:
		label, detail, _, known := Title(contracts.Block{Tool: tool})
		if !known {
			label = "Tool"
		}
		if category == contracts.ToolTodo {
			detail = tool.Summary
		}
		caption := translate(label)
		if detail = phaseTarget(detail); detail != "" {
			return caption + " " + detail
		}
		return caption
	}
}

// phaseTarget keeps a phase caption on one line and within a readable width:
// a shell command is often multi-line and a description can be long, and the
// trailer is a single status row rather than a log.
func phaseTarget(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	const limit = 60
	if len([]rune(text)) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// editedFileCount is how many distinct files the turn has changed.
func editedFileCount(turn []contracts.Block) int {
	paths := map[string]bool{}
	for _, block := range turn {
		if block.Tool == nil {
			continue
		}
		switch block.Tool.Category() {
		case contracts.ToolEditFile, contracts.ToolWriteFile:
			if block.Tool.Path != "" {
				paths[block.Tool.Path] = true
			}
		}
	}
	return max(len(paths), 1)
}

// RelativeActivityPath resolves a tool path inside the project using the
// host's path syntax. Invalid or outside paths yield no candidate.
func RelativeActivityPath(path, projectPath string) string {
	if projectPath == "" {
		return ""
	}
	_, relative, inside, err := linktarget.ResolveFile(path, projectPath)
	if err != nil || !inside {
		return ""
	}
	return relative
}
