package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/transcript"
	"github.com/egoist/mygo/plugins/loading"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

type projectAction struct {
	glyph  string
	start  time.Time
	paused bool
}

func (a *App) projectActionFor(id string) projectAction {
	i := a.state.SessionIndex(id)
	if i < 0 {
		return projectAction{glyph: "more-horizontal"}
	}
	session := a.state.Sessions[i]
	run, _ := a.latestRun(id)
	switch {
	case run.Status == contracts.RunStatusStopping:
		return projectAction{glyph: "stop", paused: true}
	case session.WaitingForStorage:
		return projectAction{glyph: "danger-triangle", paused: true}
	case session.ModelRetry != nil:
		return projectAction{glyph: "refresh", paused: true}
	case run.Compacting:
		return projectAction{glyph: "collapse-arrows", start: run.StartedAt}
	}
	glyph := session.ActivityGlyph
	if a.sessionScopeContains(id) && run.Status == contracts.RunStatusRunning {
		glyph = transcript.ActionGlyph(transcript.CurrentAction(a.state.Messages[id], run.ID))
	}
	return projectAction{glyph: firstNonempty(glyph, "more-horizontal"), start: run.StartedAt}
}

func (a *App) controlProjectActionRing(id string) {
	c := ui.Current()
	size := design.Sidebar().ConversationLeadingWidth
	color := a.palette.Accent
	ui.DynamicOn(func() projectAction {
		a.transcriptUpdates().Get()
		return a.projectActionFor(id)
	}, func(action projectAction) {
		ui.Box().Key("project-action:"+id).AccessHidden(true).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.TextColor(color)).Children(func() {
			loading.Ring(loading.Options{Size: size, Color: color, Start: action.start, Paused: func() bool { return action.paused || a.reduceMotion() || c.Instant() }})
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon(action.glyph, size*0.56) })
		})
	})
}
