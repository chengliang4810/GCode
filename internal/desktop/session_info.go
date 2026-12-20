package desktop

import (
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type sessionInfoProjection struct {
	revision             uint64
	session              string
	ready                bool
	agents               []contracts.Session
	additions, deletions int
}

const sessionCardWidth float32 = 272

func sessionCardReserve(main, transcript float32) (float32, bool) {
	left := main - sessionCardWidth - 12
	reserve := max(main+transcript-2*(left-24), 0)
	return reserve, main-reserve-96 >= transcript-.5
}
func (a *App) infoVisibility() (float32, bool) {
	if a.sessionID == "" || a.route != "chat" || a.rightExpanded {
		return 0, false
	}
	// The card floats over the whole conversation column: in a split region
	// it would cover a leaf whose own reserve knows nothing of it, so it stays
	// hidden until the column is a lone conversation again (section 10).
	if a.panes != nil && len(worklayout.Leaves(a.panes.tree)) > 1 {
		return 0, false
	}
	width := float32(a.state.Settings.Appearance.TranscriptWidth)
	if width <= 0 {
		width = 736
	}
	reserve, docked := sessionCardReserve(a.chatWidth, width)
	visible := docked
	if a.expanded["session-info-user"] {
		visible = a.expanded["session-info"]
	}
	if !visible {
		return 0, false
	}
	if !docked {
		reserve = 0
	}
	return reserve, true
}

// paneReserve is the room the session information card takes inside one leaf.
// The card docks beside the conversation, so only a leaf wide enough for it
// reserves any: a split leaf is narrower than the column it sits in, and the
// card is a window-level surface rather than a leaf's own content.
func (a *App) paneReserve(width float32) float32 {
	if width <= 0 {
		return 0
	}
	if _, visible := a.infoVisibility(); !visible {
		return 0
	}
	reserve, docked := sessionCardReserve(width, a.composerTranscriptWidth())
	if !docked {
		return 0
	}
	return reserve
}

func (a *App) toggleInfo() {
	_, visible := a.infoVisibility()
	a.expanded["session-info-user"] = true
	a.expanded["session-info"] = !visible
	a.refreshSessionInfo()
}

func (a *App) refreshSessionInfo() {
	if changed := a.sessionInfoChanged; changed != nil {
		changed.Set(changed.Peek() + 1)
	}
}

func (a *App) sessionInfoVisible() bool {
	a.sessionInfoChanged.Get()
	if a.routeSignal().Get() != "chat" || a.workspaceExpansion().Get() {
		return false
	}
	_, visible := a.infoVisibility()
	return visible
}

func (a *App) sessionInfo() {
	ui.Show(a.sessionInfoVisible, func() {
		ui.DynamicOn(a.sessionInfoChanged.Get, func(uint64) { a.sessionInfoCard() })
	})
}

func (a *App) sessionInfoCard() {
	left := a.chatWidth - sessionCardWidth - 12
	if a.fit.Sidebar {
		left += a.visibleSidebarWidth
	}
	s := a.currentSession()
	// This persistent card belongs to the page, below every popup and modal.
	// TODO(mygo 1.0): .Left(max(12, left)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Overlay.Alpha(.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("session-info-card").Style(style.Position(style.Absolute), style.Left(max(12, left)), style.Top(50), style.Width(sessionCardWidth), style.Radius(10), style.Background(a.palette.Overlay.Alpha(.85)), style.BorderWidth(1), style.BorderColor(a.palette.Border)).Children(func() {
		a.infoRow("monitor", a.deviceNameFor(s.DeviceID))
		a.infoRow("project-default", a.projectNameFor(s.ProjectID))
		if s.WorktreeMissing {
			a.infoRow("worktree", "Worktree removed")
		}
		agents := a.sessionAgents(s.ID)
		adds, dels := a.sessionInfoProjection.additions, a.sessionInfoProjection.deletions
		label, glyph, action := s.Branch, "git-branch", "Branch changes"
		if label == "" {
			label, glyph, action = tr("Changes"), "document", "Changes"
		}
		ui.ButtonBase().Key("session-info-branch-changes").Style(style.Width(style.Fill), style.Padding(6, 9), style.Gap(8), style.Justify(style.Start)).Label(tr(action)).OnClick(func() { a.setPanel(1, true); a.workspace.OpenSurface("changes") }).Children(func() {
			icon(glyph, 16)
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.SingleLine(true), style.Grow(1))
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Success)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf(tr("+%d"), adds).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Success)))
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf(tr("−%d"), dels).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Danger)))
		})
		a.sessionBackgroundTasks(s.ID)
		if len(agents) == 0 {
			return
		}
		a.sessionActivitySection("Agents", func() {
			ended := 0
			for _, child := range agents {
				if sessionAgentActive(child) {
					a.sessionAgentRow(child)
				} else {
					ended++
				}
			}
			if ended > 0 {
				key := "session-agents-ended:" + s.ID
				// TODO(mygo 1.0): controlSessionActivityGroup no longer takes a context: give the key to the element it makes with .Key
				a.controlSessionActivityGroup("Ended", ended).Key(key).
					OnClick(func() { a.workspace.OpenSessionAgents(s.ID) })
			}
		})
	})
}

func (a *App) sessionTaskStopButton(id, title string, stop func()) {
	controlActivityStopButton(tr("Stop task") + ": " + title).Key("session-task-stop:" + id).OnClick(stop)
}

func sessionAgentActive(child contracts.Session) bool {
	return child.Status == contracts.Working || child.Status == contracts.AwaitingInput
}

func (a *App) infoRow(glyph, label string) {
	ui.Row().Style(style.Padding(6, 9), style.Gap(8), style.Align(style.Center)).Children(func() {
		icon(glyph, 16)
		ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.SingleLine(true))
	})
}

func (a *App) sessionAgentRow(child contracts.Session) {
	status := sessionAgentStatus(child)
	var stop func()
	if sessionAgentActive(child) {
		stop = func() { a.stopSideMessage(child.ID) }
	}
	a.sessionActivityRow("session-agent:"+child.ID, child.ID, child.Title, status, a.sessionAgentElapsed(child),
		func() { a.workspace.OpenSession(child.ID) }, stop)
}

func (a *App) sessionAgentDirectoryView(sessionID string) {
	ui.ScrollView().Key("session-agent-directory:"+sessionID).Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16), style.Gap(8)).Children(func() {
		ui.Text(tr("Agents")).Style(style.FontSize(design.TextSize(design.TextLarge)), style.FontWeight(600))
		ui.DynamicOn(a.paneSessionUpdates().Get, func(uint64) {
			var running, ended []contracts.Session
			for _, child := range a.sessionAgents(sessionID) {
				if sessionAgentActive(child) {
					running = append(running, child)
				} else {
					ended = append(ended, child)
				}
			}
			a.sessionAgentDirectoryGroup("Running", running)
			a.sessionAgentDirectoryGroup("Ended", ended)
		})
	})
}

func (a *App) sessionAgentDirectoryGroup(heading string, agents []contracts.Session) {
	if len(agents) == 0 {
		return
	}
	ui.Text(tr(heading)).Style(style.FontWeight(600))
	for _, child := range agents {
		// TODO(mygo 1.0): controlSessionActivity no longer takes a context: give the key to the element it makes with .Key
		a.controlSessionActivity(child.Title,
			sessionAgentStatus(child), a.sessionAgentElapsed(child)).
			OnClick(func() { a.workspace.OpenSession(child.ID) })
	}
}

func sessionAgentStatus(session contracts.Session) string {
	switch session.Status {
	case contracts.Working:
		return "Running"
	case contracts.AwaitingInput:
		return "Awaiting input"
	case contracts.Errored:
		return "Failed"
	}
	switch session.LastOutcome {
	case "completed":
		return "Completed"
	case "failed":
		return "Failed"
	case "interrupted", "cancelled":
		return "Stopped"
	}
	if session.Archived {
		return "Ended"
	}
	return "Pending"
}

// Use this agent's run intervals, excluding idle gaps and delegated agents.
// A missing run is unknown, rather than elapsed time since session creation.
func (a *App) sessionAgentDuration(sessionID string) (time.Duration, bool) {
	metrics := a.state.Metrics[sessionID].Own
	now := time.Time{}
	if !metrics.RunningSince.IsZero() {
		now = a.metricsNow()
	}
	return metrics.Elapsed(now)
}

// sessionAgents aggregates the delegation tree, including finished and archived
// agents.
func (a *App) sessionAgents(parentID string) []contracts.Session {
	cached := &a.sessionInfoProjection
	if cached.ready && cached.revision == a.state.Revision && cached.session == parentID {
		return cached.agents
	}

	scope := map[string]bool{parentID: true}
	for changed := true; changed; {
		changed = false
		for _, session := range a.state.Sessions {
			if session.SubagentType != "" && scope[session.ParentSessionID] && !scope[session.ID] {
				scope[session.ID] = true
				changed = true
			}
		}
	}
	var agents []contracts.Session
	for _, session := range a.state.Sessions {
		if session.ID != parentID && scope[session.ID] {
			agents = append(agents, session)
		}
	}
	*cached = sessionInfoProjection{revision: a.state.Revision, session: parentID, ready: true, agents: agents}
	for _, session := range a.state.Sessions {
		if session.ID != parentID {
			continue
		}
		for _, change := range a.state.Changes {
			if (session.ProjectID != "" && change.ProjectID == session.ProjectID) ||
				(session.ProjectID == "" && change.SessionID == session.ID) {
				cached.additions += change.Additions
				cached.deletions += change.Deletions
			}
		}
		break
	}
	return agents
}

func (a *App) sessionAgentElapsed(child contracts.Session) func() string {
	return liveDuration(sessionAgentActive(child), func() string {
		duration, known := a.sessionAgentDuration(child.ID)
		return metricDuration(duration, known)
	})
}
