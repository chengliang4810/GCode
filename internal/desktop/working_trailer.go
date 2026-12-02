package desktop

import (
	"fmt"
	"math"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/transcript"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/ui"
)

type primaryPendingSend struct {
	RequestID  string
	DraftEpoch uint64
	StartedAt  time.Time
	Queued     bool
}

// A run's status is a plain string in the shared contract: the engine marks a
// run that is stopping before it finishes, and the UI reads it to say so.
const (
	runStatusRunning     = "running"
	runStatusStopping    = "stopping"
	runStatusFailed      = "failed"
	runStatusInterrupted = "interrupted"
)

// phaseText localizes an activity caption. A nil context keeps the source text
// for the callers that read the state without a frame (the trailer always has
// one).
func phaseText(c *ui.Context, key string) string {
	if c == nil {
		return key
	}
	return tr(c, key)
}

// latestRun is the session's most recent run, whose turn the trailer describes.
func (a *App) latestRun(sessionID string) (contracts.Run, bool) {
	var run contracts.Run
	found := false
	for _, candidate := range a.state.Runs {
		if candidate.SessionID != sessionID {
			continue
		}
		if !found || !candidate.StartedAt.Before(run.StartedAt) {
			run = candidate
			found = true
		}
	}
	return run, found
}

// sessionRunStopping reports whether the session's run is already being
// stopped, so the controls say so instead of asking again.
func (a *App) sessionRunStopping(sessionID string) bool {
	run, ok := a.latestRun(sessionID)
	return ok && run.Status == runStatusStopping
}

// sessionRunInFlight reports whether the session has a run executing or
// stopping, which is when a retry would be refused.
func (a *App) sessionRunInFlight(sessionID string) bool {
	run, ok := a.latestRun(sessionID)
	return ok && (run.Status == runStatusRunning || run.Status == runStatusStopping)
}

// phaseLabel names the step the session's latest run is on, from the activity
// that run actually produced instead of a decorative word.
func (a *App) phaseLabel(c *ui.Context, session contracts.Session) string {
	run, ok := a.latestRun(session.ID)
	if !ok {
		return phaseText(c, "Waiting for the model")
	}
	if run.Status == runStatusStopping {
		return phaseText(c, "Stopping…")
	}
	if run.Status == runStatusRunning && run.Compacting {
		return phaseText(c, "Compressing context")
	}
	// Prefer a blocking child in this turn, then fall back to its latest activity.
	last, edited, found := turnPhaseActivity(a.state.Messages[session.ID], run.ID)
	if !found {
		return phaseText(c, "Waiting for the model")
	}
	switch {
	case foregroundSubagentRunning(last.Subagent):
		return phaseText(c, "Waiting for the subagent")
	case last.Tool != nil:
		root := session.CWD
		if root == "" {
			for _, project := range a.state.Projects {
				if project.ID == session.ProjectID {
					root = project.Path
					break
				}
			}
		}
		return toolPhaseText(c, last.Tool, edited, root)
	case last.Kind == "reasoning":
		return phaseText(c, "Thinking")
	default:
		return phaseText(c, "Waiting for the model")
	}
}

// toolPhaseLabel names a tool call from what it does and what it touches.
func toolPhaseLabel(c *ui.Context, tool *contracts.ToolCall, turn []contracts.Block, root string) string {
	return toolPhaseText(c, tool, editedFileCount(turn), root)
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
			if block.Tool != nil {
				switch block.Tool.Category() {
				case contracts.ToolEditFile, contracts.ToolWriteFile, contracts.ToolApplyPatch:
					if block.Tool.Path != "" {
						paths[block.Tool.Path] = true
					}
				}
			}
			switch block.Kind {
			case "reasoning", "tool", "toolCall", "toolResult", "todo", "todos", "subagent", "question":
				last, edited, found = block, max(1, len(paths)), true
			}
		}
	}
	return last, edited, found
}

func toolPhaseText(c *ui.Context, tool *contracts.ToolCall, edited int, root string) string {
	switch category := tool.Category(); category {
	case contracts.ToolExec:
		// The run's own description says what the command is for, which reads
		// better than the whole command line. The core already publishes it as
		// the call's summary; the command is the fallback, and the tool name is
		// the last one so the label is never empty.
		target := firstNonempty(transcript.CommandDescription(tool), tool.Command, tool.Name)
		return phaseTarget(target)
	case contracts.ToolReadFile:
		target := tool.Path
		if target == "" {
			target = tool.Summary
		} else if relative := activityRelativePath(target, root); relative != "" {
			target = relative
		}
		return fmt.Sprintf(phaseText(c, "Reading %s"), phaseTarget(target))
	case contracts.ToolEditFile, contracts.ToolWriteFile, contracts.ToolApplyPatch:
		return fmt.Sprintf(phaseText(c, "Editing %d files"), edited)
	case contracts.ToolSearch, contracts.ToolGlob:
		target := tool.Summary
		if target == "" {
			target = tool.Path
		}
		return fmt.Sprintf(phaseText(c, "Searching %s"), phaseTarget(target))
	default:
		label, detail, _ := activityTitle(contracts.Block{Tool: tool})
		if category == contracts.ToolTodo {
			detail = tool.Summary
		}
		caption := phaseText(c, label)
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
		case contracts.ToolEditFile, contracts.ToolWriteFile, contracts.ToolApplyPatch:
			if block.Tool.Path != "" {
				paths[block.Tool.Path] = true
			}
		}
	}
	return max(len(paths), 1)
}

// workingState reports the session's activity for callers without a frame, in
// the source language, so the trailer is their only localized reader.
func (a *App) workingState(sessionID string) (word, elapsed string, visible bool) {
	return a.workingStateFor(nil, sessionID)
}

func (a *App) workingStateFor(c *ui.Context, sessionID string) (word, elapsed string, visible bool) {
	if pending, ok := a.pendingSends[sessionID]; ok && !pending.Queued {
		return "", "", false
	}
	if side := a.sideComposers[sessionID]; side != nil && side.Pending != nil && !side.Pending.Queued {
		return "", "", false
	}
	var session contracts.Session
	for _, candidate := range a.state.Sessions {
		if candidate.ID == sessionID {
			session = candidate
			break
		}
	}
	if session.Status != contracts.Working {
		return "", "", false
	}
	word = a.phaseLabel(c, session)
	run, ok := a.latestRun(sessionID)
	if !(ok && run.Status == runStatusRunning && run.Compacting) && !strings.HasSuffix(word, "…") {
		word += "…"
	}
	if !ok || run.StartedAt.IsZero() {
		// Without a real run there is no elapsed work to report.
		return word, "", true
	}
	milliseconds := max(a.now().UTC().Sub(run.StartedAt).Milliseconds(), run.DurationMS, 0)
	return word, i18n.Duration(a.state.Settings.General.Language, milliseconds), true
}

// activityStatusLabel 是活动状态行的读屏名字：会话标题告诉用户这是哪一段
// 对话，会话编号不能。没有标题时只报状态，不念编号。
func (a *App) activityStatusLabel(c *ui.Context, sessionID string) string {
	label := tr(c, "Activity status")
	for _, session := range a.state.Sessions {
		if session.ID == sessionID && session.Title != "" {
			return label + ": " + session.Title
		}
	}
	return label
}

type workingDisplay struct {
	caption, elapsed, tooltip string
	retry                     bool
}

// Both the initial trailer and the active tool group read the same status.
func (a *App) workingDisplayFor(c *ui.Context, sessionID string) (workingDisplay, bool) {
	if sessionID == "" {
		return workingDisplay{}, false
	}
	word, elapsed, visible := a.workingStateFor(c, sessionID)
	if !visible {
		return workingDisplay{}, false
	}
	// ZCode's turn loading slot keeps the first two retries as ordinary
	// loading. From retry three it shows a stable counter, never a countdown.
	for _, session := range a.state.Sessions {
		if session.ID != sessionID || session.Status != contracts.Working || session.ModelRetry == nil {
			continue
		}
		retry := session.ModelRetry
		waiting := retry.Reason == model.RetryWaitingForNetwork
		if !waiting && retry.Attempt < 3 {
			continue
		}
		caption := fmt.Sprintf(tr(c, "Reconnecting... %d/%d"), retry.Attempt, retry.MaxRetries)
		if waiting {
			caption = tr(c, "Waiting for network")
		}
		var tooltip string
		if retry.HTTPStatus > 0 {
			tooltip = fmt.Sprintf("%s, HTTP %d", caption, retry.HTTPStatus)
		}
		return workingDisplay{caption: caption, tooltip: tooltip, retry: true}, true
	}
	caption := tr(c, word)
	if strings.HasSuffix(word, "…") {
		caption = tr(c, strings.TrimSuffix(word, "…")) + "…"
	}
	return workingDisplay{caption: caption, elapsed: elapsed}, true
}

func (a *App) workingTrailer(c *ui.Context, sessionID string) {
	status, visible := a.workingDisplayFor(c, sessionID)
	if !visible {
		return
	}
	ui.Row(c).Label(a.activityStatusLabel(c, sessionID)).FillWidth().Padding(8, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
		a.workingDisplayContent(c, sessionID, status)
	})
}

func (a *App) workingDisplayContent(c *ui.Context, sessionID string, status workingDisplay) {
	if status.retry {
		label := ui.Text(c.Key("model-retry:"+sessionID), status.caption).
			FontSize(design.TextSize(c, design.TextBase)).FontWeight(500).TextColor(a.palette.Muted).
			SingleLine().MinWidth(0).Shrink(1)
		if status.tooltip != "" {
			label.Tooltip(status.tooltip)
		} else {
			ui.TooltipWhenTruncated(label, label, status.caption)
		}
		if !a.reduceMotion(c) {
			now := c.Now()
			started := ui.Local(label, "retry-shimmer-start", func() time.Time { return now })
			a.activityShimmerInk(c, label, status.caption, activityShimmerPhase(*started, now), 500, a.palette.Faint, a.palette.Muted)
			c.After(time.Second / 30)
		}
		return
	}
	a.activityIndicator(c, a.state.Settings.Appearance.ActivityIndicator, tr(c, "Working"), a.palette.Muted)
	ui.Text(c.Key("activity-caption:"+sessionID), status.caption).FontSize(design.TextSize(c, design.TextBase)).
		TextColor(a.palette.Muted).SingleLine().MinWidth(0).Shrink(1)
	if status.elapsed != "" {
		ui.Text(c.Key("activity-elapsed:"+sessionID), status.elapsed).FontSize(design.TextSize(c, design.TextSmall)).
			TextColor(a.palette.Muted).Margin(1, 0, 0, 0).FontFeatures("tnum").SingleLine().Shrink(0)
	}
	// Elapsed time is meaningful state even when animation is disabled.
	c.After(time.Second)
}

// activityGlyphSize is the square slot of the indicator in front of a working
// row. It is the shared control size, so the settings preview draws the same
// indicators at it, and the trunk under a running group starts at its center
// whichever indicator is chosen.
var activityGlyphSize = design.Controls().IndicatorSize

// activityIndicators are the loading plugin's indicators, by name, as the
// appearance setting names them.
var activityIndicators = loading.All()

// activityIndicatorOptions lists the appearance setting's choices: the
// built-in dots first, then the loading plugin's indicators.
func activityIndicatorOptions() []settingOption {
	options := []settingOption{{"", activityIndicatorLabel("")}}
	for _, s := range activityIndicators {
		options = append(options, settingOption{s.Name, activityIndicatorLabel(s.Name)})
	}
	return options
}

// activityIndicatorLabel is the text of a setting value: the dots' name, or
// the indicator's own.
func activityIndicatorLabel(name string) string {
	if name == "" {
		return "Dots"
	}
	return name
}

// activityIndicator draws the indicator name in a slot of activityGlyphSize:
// the built-in dots for "", else the loading plugin's indicator of that name,
// and the dots again for a name the plugin does not have. The slot keeps the
// row's geometry, as the plugin's rows of dots are wider than they are tall.
// The plugin holds still under the system's reduced motion, as the dots do
// under the app's. A label names the indicator for assistive technology;
// without one it is decoration, as a preview beside its own name is.
func (a *App) activityIndicator(c *ui.Context, name, label string, color ui.Color) ui.Element {
	slot := ui.Box(c).Size(activityGlyphSize, activityGlyphSize).Shrink(0).Center()
	slot.Children(func() {
		if name == "" {
			a.activityDots(c)
			return
		}
		for _, s := range activityIndicators {
			if s.Name == name {
				e := s.New(c, loading.Options{Size: activityGlyphSize, Color: color})
				if label != "" {
					e.Label(label)
				}
				return
			}
		}
		a.activityDots(c)
	})
	return slot
}

// Native boxes preserve the original 3x3 activity glyph and its source pulse;
// this is display-only geometry, not a replacement input or focus widget.
const (
	activityGlyphDotSize = float32(2.5)
	activityGlyphGap     = float32(1.25)
	activityDotsSize     = 3*activityGlyphDotSize + 2*activityGlyphGap
)

func (a *App) activityDots(c *ui.Context) {
	phase := float64(c.Now().UnixNano()%int64(750*time.Millisecond)) / float64(750*time.Millisecond)
	reduced := a.reduceMotion(c)
	ui.Column(c).Gap(activityGlyphGap).Shrink(0).Children(func() {
		colors := [3]ui.Color{ui.Hex("#B6D3EF"), ui.Hex("#EDB185"), ui.Hex("#F888A0")}
		for row := 0; row < 3; row++ {
			ui.Row(c).Gap(activityGlyphGap).Children(func() {
				for col := 0; col < 3; col++ {
					opacity := float32(.6)
					if !reduced {
						t := phase + (2-float64(row)+math.Abs(float64(col)-1))/4
						t -= math.Floor(t)
						switch {
						case t < .45:
							opacity = 1 - .9*float32(t/.45)
						case t < .92:
							opacity = .1
						default:
							opacity = .1 + .9*float32((t-.92)/.08)
						}
					}
					ui.Box(c).Size(activityGlyphDotSize, activityGlyphDotSize).
						Radius(activityGlyphDotSize / 2).Background(colors[row]).Opacity(opacity)
				}
			})
		}
	})
	if !reduced {
		c.After(time.Second / 15)
	}
}
