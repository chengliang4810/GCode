package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/transcript"

	"github.com/egoist/mygo/plugins/loading"
	s "github.com/egoist/mygo/style"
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
func phaseText(key string) string {
	c := ui.Current()
	if c == nil {
		return key
	}
	return tr(key)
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

// phaseLabel names the step the session's latest run is on.
func (a *App) phaseLabel(session contracts.Session) string {
	run, _ := a.latestRun(session.ID)
	root := session.CWD
	if root == "" {
		for _, project := range a.state.Projects {
			if project.ID == session.ProjectID {
				root = project.Path
				break
			}
		}
	}
	return transcript.PhaseCaption(run, a.state.Messages[session.ID], root, func(key string) string {
		return phaseText(key)
	})
}

func toolPhaseLabel(tool *contracts.ToolCall, turn []contracts.Block, root string) string {
	return transcript.ToolPhaseCaption(tool, turn, root, func(key string) string {
		return phaseText(key)
	})
}

// workingState reports the session's activity for callers without a frame, in
// the source language, so the trailer is their only localized reader.
func (a *App) workingState(sessionID string) (word, elapsed string, visible bool) {
	// TODO(mygo 1.0): workingStateFor reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	return a.workingStateFor(sessionID)
}

func (a *App) workingStateFor(sessionID string) (word, elapsed string, visible bool) {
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
	word = a.phaseLabel(session)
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
func (a *App) activityStatusLabel(sessionID string) string {
	label := tr("Activity status")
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
func (a *App) workingDisplayFor(sessionID string) (workingDisplay, bool) {
	if sessionID == "" {
		return workingDisplay{}, false
	}
	word, elapsed, visible := a.workingStateFor(sessionID)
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
		caption := fmt.Sprintf(tr("Reconnecting... %d/%d"), retry.Attempt, retry.MaxRetries)
		if waiting {
			caption = tr("Waiting for network")
		}
		var tooltip string
		if retry.HTTPStatus > 0 {
			tooltip = fmt.Sprintf("%s, HTTP %d", caption, retry.HTTPStatus)
		}
		return workingDisplay{caption: caption, tooltip: tooltip, retry: true}, true
	}
	caption := tr(word)
	if strings.HasSuffix(word, "…") {
		caption = tr(strings.TrimSuffix(word, "…")) + "…"
	}
	return workingDisplay{caption: caption, elapsed: elapsed}, true
}

func (a *App) workingTrailer(sessionID string) {
	status, visible := a.workingDisplayFor(sessionID)
	if !visible {
		return
	}
	ui.Row().Label(a.activityStatusLabel(sessionID)).Style(s.Width(s.Fill), s.Padding(8, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
		a.workingDisplayContent(sessionID, status, false)
	})
}

func (a *App) workingDisplayContent(sessionID string, status workingDisplay, grouped bool) {
	c := ui.Current()
	if status.retry {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		label := ui.Text(status.caption).Key("model-retry:"+sessionID).
			Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500), s.TextColor(a.palette.Muted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		if status.tooltip != "" {
			label.Tooltip(status.tooltip)
		} else {
			// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
			ui.TooltipWhenTruncated(label, label, status.caption)
		}
		a.workingCaptionShimmer(label, a.palette.Text)
		return
	}
	a.activityIndicator(a.state.Settings.Appearance.ActivityIndicator, tr("Working"), a.palette.Muted)
	text := ui.Row().Key("activity-text:"+sessionID).Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0), s.Shrink(1))
	text.Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(status.caption).Key("activity-caption:"+sessionID).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		if status.elapsed != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(status.elapsed).Key("activity-elapsed:"+sessionID).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.Margin(1, 0, 0, 0), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
		}
	})
	if grouped {
		a.workingCaptionShimmer(text, a.palette.Text)
	}
	// Elapsed time is meaningful state even when animation is disabled.
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(time.Second)
}

func (a *App) workingCaptionShimmer(label ui.Element, peak s.Color) {
	c := ui.Current()
	if a.reduceMotion() || c.Instant() {
		return
	}
	designsystem.ActivityShimmer(label, peak)
}

// activityGlyphSize is the square slot of the indicator in front of a working
// row. It is the shared control size, so the settings preview draws the same
// indicators at it, and the trunk under a running group starts at its center
// whichever indicator is chosen.
var activityGlyphSize = design.Controls().IndicatorSize

// activityIndicators are the loading plugin's indicators, by name, as the
// appearance setting names them.
var activityIndicators = loading.All()

func activityIndicatorOptions() []settingOption {
	defaultName := contracts.DefaultActivityIndicator
	options := []settingOption{{defaultName, defaultName}}
	for _, spinner := range activityIndicators {
		if spinner.Name != defaultName {
			options = append(options, settingOption{spinner.Name, spinner.Name})
		}
	}
	return options
}

func activitySpinner(name string) loading.Spinner {
	for _, spinner := range activityIndicators {
		if spinner.Name == name {
			return spinner
		}
	}
	return loading.Spinner{Name: contracts.DefaultActivityIndicator, New: loading.Slide}
}

// activityIndicator centers each animation in the same slot, including
// indicators wider than they are tall.
func (a *App) activityIndicator(name, label string, color s.Color) ui.Element {
	c := ui.Current()
	slot := ui.Box().Style(s.Width(activityGlyphSize), s.Height(activityGlyphSize), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	slot.Children(func() {
		spinner := activitySpinner(name)
		element := spinner.New(loading.Options{
			Size: activityGlyphSize, Color: color, Paused: a.reduceMotion() || c.Instant(),
		})
		if label == "" {
			element.AccessHidden(true)
		} else {
			element.Label(label)
		}
	})
	return slot
}
