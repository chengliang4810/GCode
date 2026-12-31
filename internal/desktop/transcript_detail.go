package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gcode/internal/transcript"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/design"
	localize "gcode/internal/i18n/view"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type activityDetailSource struct {
	kind, text, command, args, path, output string
	live                                    bool
	todo                                    bool
}

func detailSource(block contracts.Block, live bool) activityDetailSource {
	source := activityDetailSource{kind: block.Kind, text: block.Text, live: live}
	if block.Hook != nil {
		source.output = block.Hook.Details
	}
	if t := block.Tool; t != nil {
		if t.Category() == contracts.ToolMemory || t.Category() == contracts.ToolBrowser {
			return activityDetailSource{kind: block.Kind, live: live}
		}
		source.command, source.args, source.path, source.output = t.Command, t.Args, t.Path, t.Output
		if plan := t.CompletedPlan(); plan != nil {
			source.todo, source.args = true, ""
			source.command, source.path = transcript.TodoBody(plan.Plan), ""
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
	if source.todo && invocation != "" && strings.HasPrefix(source.output, invocation+"\n\n") {
		invocation = ""
	}
	command := strings.TrimRight(invocation, "\r\n")
	output := strings.TrimRight(source.output, "\r\n")
	runs := make([]thoughtRun, 0, strings.Count(command, "\n")+strings.Count(output, "\n")+2)
	if invocation != "" {
		runs = appendDetailCode(runs, command)
	}
	separator := len(runs)
	if source.output != "" {
		runs = appendDetailCode(runs, output)
	}
	lines := make([]thoughtLine, 0, len(runs)+1)
	for i := range runs {
		if i == separator && i > 0 {
			lines = append(lines, nil)
		}
		lines = append(lines, runs[i:i+1:i+1])
	}
	return lines
}

func appendDetailCode(runs []thoughtRun, text string) []thoughtRun {
	const columns = 80
	for raw := range strings.SplitSeq(text, "\n") {
		if !utf8.ValidString(raw) {
			raw = string([]rune(raw))
		}
		start := 0
		if len(raw) > columns {
			count := 0
			for i := range raw {
				if count == columns {
					runs = append(runs, thoughtRun{text: raw[start:i], style: thoughtStyle{code: true}})
					start, count = i, 0
				}
				count++
			}
		}
		runs = append(runs, thoughtRun{text: raw[start:], style: thoughtStyle{code: true}})
	}
	return runs
}

func readableDetailSource(block contracts.Block, live bool) activityDetailSource {
	source := detailSource(block, live)
	if block.Hook != nil && block.Hook.ExitCode != nil {
		source.command = fmt.Sprintf(tr("Exit code: %d"), *block.Hook.ExitCode)
	}
	tool := block.Tool
	if tool != nil {
		switch tool.Category() {
		case contracts.ToolMemory, contracts.ToolBrowser, contracts.ToolTaskStatus, contracts.ToolSendMessage:
			source.args, source.command, source.path = "", "", ""
			source.output = transcript.ToolBody(block, localize.Language())
			return source
		}
	}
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
		status := transcript.TaskStatusLabel(tool.TaskStatus)
		if status != "" {
			source.command = strings.TrimSpace(fmt.Sprintf(tr("Task status: %s"), tr(status)) + "\n" + source.command)
		}
		if tool.ExitCode != nil {
			source.command = strings.TrimSpace(source.command + "\n" + fmt.Sprintf(tr("Exit code: %d"), *tool.ExitCode))
		}
	case contracts.ToolAgent, contracts.ToolWebFetch, contracts.ToolWebSearch:
		source.args, source.path = "", ""
		source.command = firstNonempty(tool.Command, tool.Summary, tool.Path)
	case contracts.ToolGoalRead, contracts.ToolGoalCreate, contracts.ToolGoalUpdate:
		if goal := tool.GoalSnapshot; goal != nil {
			lines := []string{
				fmt.Sprintf(tr("Goal: %s"), goal.Objective),
				fmt.Sprintf(tr("Status: %s"), tr(goalStatusLabel(goal))),
				fmt.Sprintf(tr("Token used: %d"), goal.TokensUsed),
			}
			if goal.Reason != "" {
				lines = append(lines, fmt.Sprintf(tr("Reason: %s"), goal.Reason))
			}
			source.args, source.path = "", ""
			source.command = strings.Join(lines, "\n")
		} else if tool.Status == "completed" && tool.Output == "" {
			source.args, source.path = "", ""
			source.command = tr("No active goal")
		} else if tool.Status == "running" {
			source.args = ""
		}
	}
	return source
}

// One viewport policy for thoughts, folded notes, invocation and output:
// preserve all lines, grow up to 24 rows, and build only the visible rows.
func (a *App) activityTextDetail(block contracts.Block, live bool) {
	if block.Tool != nil && block.Tool.Name == "browser_screenshot" && block.Attachment != nil && !block.Tool.Failed() {
		a.imageAttachment(*block.Attachment)
		return
	}
	c := ui.Current()
	container := ui.Column().Key("activity-detail:"+block.ID).Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(6, 0))

	source := readableDetailSource(block, live)
	size := design.TextSize(design.TextBase)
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
		bodyFont = ui.Untrack(c.Theme).Font
	}
	font := activityDetailFont{body: bodyFont, code: codeFont, size: size}
	// The mounted list owns the entry, including details too large for the cache.
	entry := a.activityDetails.get(activityDetailKey{session: sessionID, block: block.ID}, source, font)
	baseStyle := s.Of(s.Font(font.body), s.FontSize(size), s.LineHeight(1.5), s.TextColor(color))
	measure := func(i int) {
		if _, found := entry.measured[i]; found {
			return
		}
		width := c.ShapeRichText(detailSpans(entry.lines[i], codeFont, size, color), baseStyle, 0).Width
		entry.measured[i] = width
		entry.width = max(entry.width, width+16)
	}
	if len(entry.lines) > 0 {
		measure(entry.representative)
	}
	width := ui.NewSignal(max(entry.width, 1))
	indices := make([]int, len(entry.lines))
	for i := range indices {
		indices[i] = i
	}
	height := float32(min(len(entry.lines), activityDetailLines)) * size * 1.5
	container.Children(func() {
		ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(height)).
			Key("activity-detail-horizontal:" + block.ID).Label(tr("Activity detail")).Children(func() {
			list := ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				measure(i)
				if entry.width > width.Peek() {
					cancel := c.After(0, func() { width.Set(max(width.Peek(), entry.width)) })
					ui.OnCleanup(cancel)
				}
				ui.Spans(detailSpans(entry.lines[i], codeFont, size, color)).
					Style(baseStyle, s.SingleLine(true), s.Width(s.Fill), s.Height(size*1.5))
			}).EstimatedRowHeight(size * 1.5)
			list.Key("activity-detail-viewport:"+block.ID).
				Style(s.Width(width.Get), s.Height(height)).Focusable().Selectable()
		})
	})
}

func detailSpans(line thoughtLine, codeFont string, size float32, color s.Color) []ui.Span {
	spans := make([]ui.Span, 0, max(len(line), 1))
	for _, run := range line {
		span := ui.Span{
			Text: run.text, Style: s.Of(s.FontSize(size), s.TextColor(color),
				s.Italic(run.style.italic), s.Strikethrough(run.style.strike), s.Underline(run.style.link)),
		}
		if run.style.bold {
			span.Style = s.Of(span.Style, s.FontWeight(600))
		}
		if run.style.code {
			span.Style = s.Of(span.Style, s.Font(codeFont))
		}
		spans = append(spans, span)
	}
	if len(spans) == 0 {
		spans = append(spans, ui.Span{Text: " ", Style: s.FontSize(size)})
	}
	return spans
}
