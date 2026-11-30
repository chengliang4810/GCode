package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

type activityDetailSource struct {
	kind, text, command, args, path, output string
	live                                    bool
	todo                                    bool
}

type activityDetailState struct {
	entry  *activityDetailEntry
	list   ui.ListState
	scroll ui.ScrollState
}

func detailSource(block contracts.Block, live bool) activityDetailSource {
	source := activityDetailSource{kind: block.Kind, text: block.Text, live: live}
	if block.Hook != nil {
		source.output = block.Hook.Details
	}
	if t := block.Tool; t != nil {
		source.command, source.args, source.path, source.output = t.Command, t.Args, t.Path, t.Output
		if t.Kind == contracts.ToolTodo && t.Status == "completed" && !t.IsError {
			source.todo, source.args = true, ""
			var lines []string
			for _, item := range block.Todos {
				mark := "[ ]"
				switch item.Status {
				case "completed":
					mark = "[x]"
				case "in_progress":
					mark = "[~]"
				}
				lines = append(lines, mark+" "+item.Text)
			}
			source.command, source.path = strings.Join(lines, "\n"), ""
		}
	}
	return source
}

func detailLines(source activityDetailSource) []thoughtLine {
	if source.kind == "error" {
		var lines []thoughtLine
		for _, line := range strings.Split(source.text, "\n") {
			lines = append(lines, thoughtLine{{text: line}})
		}
		return lines
	}
	if source.kind == "reasoning" || source.kind == "text" {
		return thoughtLines(source.text, source.live)
	}
	invocation := source.args
	if invocation != "" && !source.todo {
		var pretty bytes.Buffer
		if json.Indent(&pretty, []byte(invocation), "", "  ") == nil {
			invocation = pretty.String()
		}
	} else {
		invocation = firstNonempty(source.command, source.path)
	}
	// TodoWrite's result already contains this checklist followed by counts.
	// Keep it once, while retaining distinct result text and failed inputs.
	if source.todo && invocation != "" && strings.HasPrefix(source.output, invocation+"\n\n") {
		invocation = ""
	}
	lines := []thoughtLine{}
	appendText := func(text string) {
		// Existing logical wrapping retains every character.
		for _, line := range activityInvocation(strings.TrimRight(text, "\r\n")) {
			lines = append(lines, thoughtLine{{text: line, style: thoughtStyle{code: true}}})
		}
	}
	if invocation != "" {
		appendText(invocation)
	}
	if source.output != "" {
		if len(lines) > 0 {
			lines = append(lines, nil)
		}
		appendText(source.output)
	}
	return lines
}

func readableDetailSource(c *ui.Context, block contracts.Block, live bool) activityDetailSource {
	source := detailSource(block, live)
	if block.Hook != nil && block.Hook.ExitCode != nil {
		source.command = fmt.Sprintf(tr(c, "Exit code: %d"), *block.Hook.ExitCode)
	}
	tool := block.Tool
	if tool != nil && tool.Category() == contracts.ToolExec && tool.Command != "" {
		// The collapsed row explains the intent; its detail shows the exact
		// command and output, including for failed or interrupted commands.
		source.args, source.path = "", ""
		return source
	}
	if tool == nil || tool.IsError {
		return source
	}
	switch tool.Category() {
	case contracts.ToolTaskOutput, contracts.ToolTaskStop:
		source.args, source.path = "", ""
		// 任务的显示名与命令行由核心投影给出；任务编号留在原始参数里。
		source.command = firstNonempty(tool.Command, tool.Summary)
		status := tool.TaskStatus
		switch tool.TaskStatus {
		case "running":
			status = "Running"
		case "completed":
			status = "Completed"
		case "failed":
			status = "Failed"
		case "killed", "interrupted":
			status = "Stopped"
		case "stopping":
			status = "Stop requested"
		}
		if status != "" {
			source.command = strings.TrimSpace(fmt.Sprintf(tr(c, "Task status: %s"), tr(c, status)) + "\n" + source.command)
		}
		if tool.ExitCode != nil {
			source.command = strings.TrimSpace(source.command + "\n" + fmt.Sprintf(tr(c, "Exit code: %d"), *tool.ExitCode))
		}
	case contracts.ToolSkill, contracts.ToolAgent, contracts.ToolDirectory, contracts.ToolWebFetch, contracts.ToolWebSearch:
		source.args, source.path = "", ""
		source.command = firstNonempty(tool.Command, tool.Summary, tool.Path)
	case contracts.ToolWorkflow:
		// 工作流工具的参数里是整段脚本。工具行只留结论与名字，
		// 脚本正文由确认弹窗和详情承担。
		source.args, source.path = "", ""
		source.command = firstNonempty(tool.Summary, tool.Command)
	case contracts.ToolGoalRead:
		if goal := tool.GoalSnapshot; goal != nil {
			lines := []string{
				fmt.Sprintf(tr(c, "Goal: %s"), goal.Objective),
				fmt.Sprintf(tr(c, "Status: %s"), tr(c, goalStatusLabel(goal.Status))),
				fmt.Sprintf(tr(c, "Token used: %d"), goal.TokensUsed),
			}
			if goal.TokenBudget != nil {
				lines = append(lines, fmt.Sprintf(tr(c, "Token budget: %d"), *goal.TokenBudget))
			}
			if goal.NextAction != "" {
				lines = append(lines, fmt.Sprintf(tr(c, "Next action: %s"), goal.NextAction))
			}
			if goal.Reason != "" {
				lines = append(lines, fmt.Sprintf(tr(c, "Reason: %s"), goal.Reason))
			}
			source.args, source.path = "", ""
			source.command = strings.Join(lines, "\n")
		} else if tool.Status == "completed" && tool.Output == "" {
			source.args, source.path = "", ""
			source.command = tr(c, "No active goal")
		} else if tool.Status == "running" {
			source.args = ""
		}
	}
	return source
}

// One viewport policy for thoughts, folded notes, invocation and output:
// preserve all lines, grow up to 24 rows, and build only the visible rows.
func (a *App) activityTextDetail(c *ui.Context, block contracts.Block, live bool) {
	container := ui.Column(c.Key("activity-detail:"+block.ID)).FillWidth().MinWidth(0).Padding(6, 0)
	state := ui.Local(container, "detail", func() activityDetailState { return activityDetailState{} })
	source := readableDetailSource(c, block, live)
	size := design.TextSize(c, design.TextBase)
	if block.Tool != nil {
		size = float32(a.state.Settings.Appearance.CodeFontSize)
	}
	codeFont := design.MonoFont(a.state.Settings.Appearance.CodeFont)
	color := a.palette.Faint
	if block.Kind == "error" {
		color = a.palette.Danger
	}
	sessionID := firstNonempty(a.linkSource, a.sessionID)
	bodyFont := design.Font(a.state.Settings.Appearance.Font)
	if bodyFont == "" {
		bodyFont = c.Theme().Font
	}
	font := activityDetailFont{body: bodyFont, code: codeFont, size: size}
	// Oversized details stay with their mounted widget only; they must not
	// reparse every frame or evict the entire bounded reopen cache.
	if state.entry == nil || state.entry.source != source || state.entry.font != font || state.entry.bytes <= activityDetailsMaxBytes {
		state.entry = a.activityDetails.get(activityDetailKey{session: sessionID, block: block.ID}, source, font)
	}
	entry := state.entry
	spans := func(line thoughtLine) []ui.Span {
		result := detailSpans(line, codeFont, size, color)
		for i := range result {
			if result[i].Font == "" {
				result[i].Font = font.body
			}
		}
		return result
	}
	measure := func(i int) {
		if _, found := entry.measured[i]; found {
			return
		}
		width, _ := c.MeasureText(0, spans(entry.lines[i])...)
		entry.measured[i] = width
		if width+16 > entry.width {
			entry.width = width + 16
			c.Invalidate()
		}
	}
	if len(entry.lines) > 0 {
		measure(entry.representative)
	}
	height := float32(min(len(entry.lines), activityDetailLines)) * size * 1.5
	container.Children(func() {
		ui.ScrollHorizontal(c.Key("activity-detail-horizontal:" + block.ID)).TrackScroll(&state.scroll).
			FillWidth().Height(height).Children(func() {
			ui.List(c.Key("activity-detail-viewport:"+block.ID), &state.list, len(entry.lines), func(i int) {
				measure(i)
				ui.RichText(c, spans(entry.lines[i])...).
					SingleLine().FillWidth().Height(size * 1.5).FontSize(size).LineHeight(1.5).
					TextColor(color).Selectable()
			}).Width(max(entry.width, 1)).Height(height).Focusable().Selectable().Label(tr(c, "Activity detail"))
		})
	})
}

func detailSpans(line thoughtLine, codeFont string, size float32, color ui.Color) []ui.Span {
	spans := make([]ui.Span, 0, max(len(line), 1))
	for _, run := range line {
		span := ui.Span{
			Text: run.text, Size: size, Color: color,
			Italic: run.style.italic, Strikethrough: run.style.strike, Underline: run.style.link,
		}
		if run.style.bold {
			span.Weight = 600
		}
		if run.style.code {
			span.Font = codeFont
		}
		spans = append(spans, span)
	}
	if len(spans) == 0 {
		spans = append(spans, ui.Span{Text: " ", Size: size})
	}
	return spans
}
