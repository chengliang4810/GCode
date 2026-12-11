package desktop

import (
	"fmt"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type todoWrite struct {
	ID    string
	Items []contracts.Todo
}

type todoSummary struct {
	done, total, active, next int
}

func summarizeTodos(items []contracts.Todo) todoSummary {
	s := todoSummary{total: len(items), active: -1, next: -1}
	for i, item := range items {
		if item.Status == "completed" {
			s.done++
			continue
		}
		if s.next < 0 || items[s.next].Status == "waiting" && item.Status != "waiting" {
			s.next = i
		}
		if item.Status == "in_progress" && s.active < 0 {
			s.active = i
		}
	}
	return s
}

func (s todoSummary) headline() int {
	if s.active >= 0 {
		return s.active
	}
	return s.next
}

func todoFocusWindow(items []contracts.Todo, summary todoSummary) (int, int) {
	if len(items) <= 6 {
		return 0, len(items)
	}
	focus := summary.headline()
	if focus < 0 {
		focus = len(items) - 1
	}
	start := min(max(focus-1, 0), len(items)-3)
	return start, start + 3
}

func latestTodoWrite(messages []contracts.Message) todoWrite {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != "assistant" {
			continue
		}
		for j := len(messages[i].Blocks) - 1; j >= 0; j-- {
			block := &messages[i].Blocks[j]
			if block.Kind == "todo" || block.Kind == "todos" {
				return todoWrite{ID: messages[i].ID + ":" + block.ID, Items: block.Todos}
			}
		}
	}
	return todoWrite{}
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// Full authoritative transcripts are available in GCode; no replay-window
// watermark or legacy history fallback is needed. Only presentation lives here.
type todoPanelState struct {
	write                    todoWrite
	summary                  todoSummary
	revision                 uint64
	observed                 bool
	expanded, earlier, later bool
	dismissed                bool
	openedAt                 time.Time
	scroll                   *ui.ScrollState
	viewRevision             *ui.Signal[uint64]
}

func (s *todoPanelState) changes() *ui.Signal[uint64] {
	if s.viewRevision == nil {
		s.viewRevision = ui.NewSignal(uint64(0))
	}
	return s.viewRevision
}

func (s *todoPanelState) refresh() {
	s.changes().Update(func(n uint64) uint64 { return n + 1 })
}

func (s *todoPanelState) observe(write todoWrite) {
	before := s.summary
	retired := s.write.ID == "" || len(s.write.Items) == 0 || before.done == before.total
	fresh := retired || s.dismissed && write.ID != s.write.ID
	if write.ID != s.write.ID || fresh {
		s.dismissed = false
	}
	if fresh {
		s.expanded, s.earlier, s.later = false, false, false
		// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
		s.scroll = ui.NewScrollState()
	}
	s.write = write
	after := summarizeTodos(write.Items)
	s.summary = after
	if after.total == 0 || after.done == after.total {
		s.expanded = false
	}
}

func (s *todoPanelState) visible() bool {
	summary := s.summary
	return !s.dismissed && summary.total > 0 && summary.done < summary.total
}

func (a *App) todoPanel(scope, sessionID string) *todoPanelState {
	if a.todoPanels == nil {
		a.todoPanels = make(map[string]*todoPanelState)
	}
	key := scope + ":" + sessionID
	state := a.todoPanels[key]
	if state == nil {
		state = &todoPanelState{}
		a.todoPanels[key] = state
	}
	messages, loaded := a.state.Messages[sessionID]
	if !loaded && a.sessionDetailsLoading[sessionID] {
		state.observed = false
		return state
	}
	if !state.observed || state.revision != a.state.Revision {
		state.observe(latestTodoWrite(messages))
		state.observed, state.revision = true, a.state.Revision
	}
	return state
}

// Each layer has a real clipped lower strip, so translucent surfaces cannot
// reveal the hidden border or accept clicks there.
func (a *App) attachedComposerPanel(key, label string, inset float32, fade bool, content func()) {
	c := ui.Current()
	s := design.AttachedPanels()
	ui.Column().Key(key+":inset").Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(0, inset)).Children(func() {
		clip := ui.Column().Key(key).Label(label).Style(style.Width(style.Fill), style.NoShrink(true), style.Overflow(style.ClipY))
		if fade {
			// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
			a.attachedFade(clip, c.Now())
		}
		clip.Children(func() {
			// TODO(mygo 1.0): .Radius(s.Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(s.Overlap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Margin(-s.Overlap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			panel := ui.Column().Key(key+":surface").Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(0, 2, s.Overlap, 2), style.Margin(0, 0, -s.Overlap, 0), style.Radius(s.Radius, s.Radius, 0, 0))
			panel = a.attachedComposerSurface(panel)
			panel.Children(func() { content() })
		})
	})
}

func (a *App) composerAttachedPanels(session contracts.Session, scope string) {
	if session.ID == "" || session.SubagentType != "" {
		return
	}
	a.todoTray(session, scope)
	a.liveGoalBanner(session.ID)
}

func (a *App) todoTray(session contracts.Session, scope string) {
	state := a.todoPanel(scope, session.ID)
	type todoView struct {
		live, nested bool
		write        todoWrite
	}
	input := ui.NewMemoFunc(func() todoView {
		a.transcriptUpdates().Get()
		current := session
		for _, candidate := range a.state.Sessions {
			if candidate.ID == session.ID {
				current = candidate
				break
			}
		}
		write := latestTodoWrite(a.state.Messages[session.ID])
		return todoView{live: current.Status == contracts.Working || current.Status == contracts.AwaitingInput, nested: current.Goal != nil, write: write}
	}, func(a, b todoView) bool {
		return a.live == b.live && a.nested == b.nested && a.write.ID == b.write.ID && slices.Equal(a.write.Items, b.write.Items)
	})
	ui.WatchFunc(input.Get, func(view, _ todoView) {
		if state.write.ID != view.write.ID || !slices.Equal(state.write.Items, view.write.Items) {
			state.observe(view.write)
		}
	}, func(a, b todoView) bool {
		return a.write.ID == b.write.ID && slices.Equal(a.write.Items, b.write.Items)
	})
	ui.Dynamic(func() {
		view := input.Get()
		state.changes().Get()
		a.todoTrayView(session.ID, scope, state, view.live, view.nested)
	})
}

func (a *App) todoTrayView(sessionID, scope string, state *todoPanelState, live, nested bool) {
	if !state.visible() {
		return
	}
	s := design.AttachedPanels()
	inset := s.Inset
	if nested {
		inset *= 2
	}
	key := "todo-panel:" + scope + ":" + sessionID
	summary := state.summary
	a.attachedComposerPanel(key, tr("Todo list"), inset, true, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			label, glyph := "Expand todos", "alt-arrow-up"
			if state.expanded {
				label, glyph = "Collapse todos", "alt-arrow-down"
			}
			// TODO(mygo 1.0): controlAttachedToggle no longer takes a context: give the key to the element it makes with .Key
			controlAttachedToggle(tr(label)).Value(fmt.Sprintf("%d/%d", summary.done, summary.total)).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				icon("checklist", s.GlyphSize)
				ui.Text(tr("Todo")).Style(style.SingleLine(true), style.FontWeight(500))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Textf("%d/%d", summary.done, summary.total).Key(key+":count").Style(style.SingleLine(true), style.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if i := summary.headline(); !state.expanded && i >= 0 {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(state.write.Items[i].Text).Key(key+":headline").Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(a.palette.Muted))
				} else {
					ui.Spacer().Style(style.Grow(1))
				}
				icon(glyph, 13)
			}).OnClick(func() { state.expanded = !state.expanded; state.openedAt = ui.Current().Now(); state.refresh() })
			if !live {
				// TODO(mygo 1.0): inlineIconButton no longer takes a context: give the key to the element it makes with .Key
				inlineIconButton("close", tr("Dismiss todos")).OnClick(func() {
					state.dismissed, state.expanded = true, false
					state.refresh()
				})
			}
		})
		if !state.expanded {
			return
		}
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		viewport := ui.Current().Size()
		rows := ui.Column().Key(key+":rows").Label(tr("Todo list")).Style(style.Width(style.Fill), style.Margin(2, 0, 6, 0))
		a.attachedFade(rows, state.openedAt)
		rows.Children(func() {
			// TODO(mygo 1.0): controlTodoScroll no longer takes a context: give the key to the element it makes with .Key
			controlTodoScroll(state.scroll, func() float32 { return viewport.Get().Height * .3 }).Children(func() {
				start, end := todoFocusWindow(state.write.Items, state.summary)
				fold := func(earlier bool, count int) {
					side, noun, open := "later", "%d later", &state.later
					if earlier {
						side, noun, open = "earlier", "%d earlier", &state.earlier
					}
					action, glyph := "Show %d "+side+" todos", "alt-arrow-down"
					if earlier {
						glyph = "alt-arrow-up"
					}
					if *open {
						action = "Hide %d " + side + " todos"
						if earlier {
							glyph = "alt-arrow-down"
						} else {
							glyph = "alt-arrow-up"
						}
					}
					// TODO(mygo 1.0): controlAttachedToggle no longer takes a context: give the key to the element it makes with .Key
					controlAttachedToggle(fmt.Sprintf(tr(action), count)).Style(style.Width(style.Fill)).Children(func() {
						icon(glyph, 12)
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf(tr(noun), count).Style(style.TextColor(a.palette.Muted))
					}).OnClick(func() { *open = !*open; state.refresh() })
				}
				if start > 0 {
					fold(true, start)
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, item := range state.write.Items {
					if i < start && !state.earlier || i >= end && !state.later {
						continue
					}
					// TODO(mygo 1.0): controlTodoRow no longer takes a context: give the key to the element it makes with .Key
					row := controlTodoRow(item.Status)
					if item.WaitReason != "" {
						row.Tooltip(item.WaitReason)
					}
					row.Children(func() {
						controlTodoGlyph(item.Status, live, live && !a.reduceMotion() && !ui.Current().Instant(), a.palette.Glyph)
						ui.Text(item.Text).Key(fmt.Sprintf("%s:text:%d", key, i)).Style(style.Grow(1), style.MinWidth(0))
					})
				}
				if end < len(state.write.Items) {
					fold(false, len(state.write.Items)-end)
				}
			})
		})
	})
}

func (a *App) attachedFade(element ui.Element, started time.Time) {
	c := ui.Current()
	if a.reduceMotion() || c.Instant() || started.IsZero() {
		return
	}
	progress := func(now time.Time) float32 {
		return min(max(float32(now.Sub(started))/float32(150*time.Millisecond), 0), 1)
	}
	value := ui.NewSignal(progress(c.Now()))
	element.Style(ui.LiveOpacity(func() float32 { return panelEase(value.Get()) }))
	if value.Peek() < 1 {
		ui.OnFrame(func(frame ui.Frame) bool {
			next := progress(frame.Now)
			value.Set(next)
			return next < 1
		})
	}
}
