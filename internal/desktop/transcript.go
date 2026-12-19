package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/transcript"
	"gcode/internal/workbench"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	activityHeaderHeight = float32(26)
	activityRowHeight    = float32(32)
	activityTextGap      = float32(8)
	activityBend         = float32(6)
	activityIconSize     = float32(16)
	activityDetailLines  = 24
)

// Activity rows are compact at the normal 14px UI size, but the system text
// scale and the in-app font preference can both make their labels taller. Keep
// the tree geometry in sync with the text instead of clipping the label inside
// the historical fixed heights.
func activityHeaderHeightFor() float32 {
	return max(activityHeaderHeight, design.TextSize(design.TextBase)*1.5+4)
}

func activityRowHeightFor() float32 {
	return max(activityRowHeight, design.TextSize(design.TextBase)*1.5+8)
}

// The trunk, the branch and the icons of a group hang off the center of the
// indicator slot in its title, so they follow the shared indicator size.
var (
	activityTrunkX    = activityGlyphSize / 2
	activityIconLeft  = activityTrunkX + 19.5
	activityBranchEnd = activityIconLeft - 4
	activityGutter    = activityIconLeft + activityIconSize
)

// transcriptRowLayout is how one pane frames its rows: the main conversation
// centers them in the transcript width, a side pane fills its column.
type transcriptRowLayout struct {
	width    float32 // the centered width; 0 fills the pane
	padding  float32 // horizontal padding inside the row
	nested   bool    // renders inside another pane's tab
	viewport float32 // current content viewport, when known
}

// transcriptPane is where a transcript is shown: the projection cache its rows
// came from, the scope its selection and hover belong to, and the session the
// working trailer speaks for.
type transcriptPane struct {
	cache   *transcriptCache
	scope   string
	session string
	// scroll is the list the pane renders into: a group header reads its
	// viewport to tell whether it is held at the top or still inside it.
	scroll *transcriptScroll
}

// transcriptRowView renders one row of a transcript list: a user message, one
// projected block of an assistant entry, or an assistant entry that projected
// no rows. The list builds only the rows in view, so a row carries everything
// it shows: its share of the message, the message's footer when it is the
// entry's last row, and the pane's working trailer when there is no active group.
func (a *App) transcriptRowView(pane transcriptPane, entries []contracts.Message, rows []conversationRow, index int, layout transcriptRowLayout) {
	row := rows[index]
	workingGroup := row.Working
	var message contracts.Message
	if row.Message >= 0 {
		message = entries[row.Message]
	}
	previousSelection, previousSource := a.linkSelection, a.linkSource
	if selection := a.transcriptSelections[pane.scope]; selection != nil {
		a.linkSelection = selection
	}
	if message.SessionID != "" {
		a.linkSource = message.SessionID
	}
	// A row shows a block of a side pane's tab inside the pane that opened it.
	nested := a.nestedMarkdownTable
	a.nestedMarkdownTable = layout.nested
	defer func() {
		a.linkSelection, a.linkSource = previousSelection, previousSource
		a.nestedMarkdownTable = nested
	}()
	// The row keeps its identity by the list row's key, so hover and its
	// callbacks outlive a rebuild of the row's content.
	wrapper := ui.Row().Key("row:"+row.Key).Style(style.Width(style.Fill), style.Justify(style.Center))
	if row.User {
		pane.cache.bindMessageRailRow(wrapper, index)
	}
	wrapper.OnHover(func(over bool) { a.hoverTranscriptRow(pane.scope, row.Key, over) })
	ui.OnCleanup(func() { a.hoverTranscriptRow(pane.scope, row.Key, false) })
	wrapper.Children(func() {
		column := ui.Column().Style(style.Width(style.Fill))
		if layout.width > 0 {
			column.Style(style.MaxWidth(layout.width))
		}
		column.Style(style.Padding(0, layout.padding)).Children(func() {
			if row.TopGap > 0 {
				ui.Box().Style(style.Height(row.TopGap), style.NoShrink(true))
			}
			var liveActivity transcriptRow
			switch {
			case row.User:
				a.userMessage(message)
			case row.Message < 0:
				// The pane's working row holds only the trailer below.
			case row.Bare:
				// An assistant entry with no rows holds only its footer.
			default:
				block := a.transcriptRowAt(pane.cache, message, row.Block)
				if len(block.Activity) > 0 {
					if workingGroup {
						liveActivity = block
					} else {
						a.activityGroup(block, message, "", pane.scroll)
					}
				} else if block.Block != nil {
					body := message
					body.Streaming = message.Streaming && block.Block.ID == pane.cache.streamingText
					previous := a.transcriptTableLayout
					a.transcriptTableLayout = layout
					ui.Column().Key(block.ID).Style(style.Width(style.Fill)).Children(func() { a.transcriptBlock(body, *block.Block) })
					a.transcriptTableLayout = previous
				}
			}
			if row.Last && !row.User && row.Message >= 0 {
				if !message.Streaming {
					a.replyFileSummary(message)
					a.transcriptFooter(message, func() bool { return a.transcriptEntryHovered(pane.scope, message.ID) })
				}
			}
			if workingGroup {
				a.activityGroup(liveActivity, message, pane.session, pane.scroll)
			} else if row.Trailer {
				a.workingTrailer(pane.session, row.User)
			}
		})
	})
}

// transcriptRowAt returns the projected row the list row shows. The projection
// is the one the list was built from; an entry the cache no longer holds is
// projected again, which keeps a row from rendering nothing.
func (a *App) transcriptRowAt(cache *transcriptCache, message contracts.Message, index int) transcriptRow {
	rows := cache.rowsOf(message.ID)
	if index < 0 || index >= len(rows) {
		rows = cache.rowsFor(message, a.state.Settings.General.CompactMode)
	}
	if index < 0 || index >= len(rows) {
		return transcriptRow{}
	}
	return rows[index]
}

// hoverTranscriptRow records the row the pointer is in. A message's rows are
// separate list items, so its footer reads back whether any of them holds the
// pointer, rather than one message element answering for all of them.
func (a *App) hoverTranscriptRow(pane, key string, over bool) {
	if !over {
		if hovered := a.transcriptHover[pane]; hovered != nil && hovered.Peek() == key {
			hovered.Set("")
		}
		return
	}
	a.transcriptHoveredRow(pane).Set(key)
}

func (a *App) transcriptHoveredRow(pane string) *ui.Signal[string] {
	if a.transcriptHover == nil {
		a.transcriptHover = map[string]*ui.Signal[string]{}
	}
	hovered := a.transcriptHover[pane]
	if hovered == nil {
		hovered = ui.NewSignal("")
		a.transcriptHover[pane] = hovered
	}
	return hovered
}

// A row key is the entry's ID, or the entry's ID followed by its block ID.
func (a *App) transcriptEntryHovered(pane, entryID string) bool {
	key := a.transcriptHoveredRow(pane).Get()
	return key != "" && (key == entryID || strings.HasPrefix(key, entryID+":"))
}

// Native CollapsibleBase supplies pointer/keyboard toggling, focus, expanded
// accessibility state and reduced-motion handling. Only the source-specific
// geometry, typography and connector rail are painted by the application.
func (a *App) activityGroup(row transcriptRow, message contracts.Message, statusSession string, scroll *transcriptScroll) {
	c := ui.Current()
	headerHeight := activityHeaderHeightFor()
	root := ui.Column().Key(row.ID).Style(style.Width(style.Fill))
	openKey := "activity-open:" + row.ID
	liveKey := "activity-opened-live:" + row.ID
	manualOpen, manual := a.expanded[openKey]
	// Keep this marker outside the virtual row so an offscreen group also
	// closes when it is next rendered after the reply finishes.
	liveThinking := transcript.LiveThinking(message, row.Activity, a.state.Settings.Appearance.ThinkingDisplay)
	autoExpand := a.state.Settings.General.AutoExpandToolGroups
	if autoExpand {
		delete(a.expanded, liveKey)
	} else if message.Streaming {
		if manualOpen {
			a.expanded[liveKey] = true
		}
	} else if a.expanded[liveKey] {
		delete(a.expanded, liveKey)
		delete(a.expanded, openKey)
		manualOpen = false
	}
	open := ui.NewSignal(manualOpen || !manual && (liveThinking || autoExpand && !row.Compact && row.LiveTail))
	summary := a.activitySummary(row.Summary)
	readStatus := a.workingDisplayReader(statusSession)
	title := summary
	if row.Compact && !message.Streaming {
		duration := message.DurationMS
		if duration > 0 {
			title = a.workedFor(duration)
		}
	}
	// A group first seen or reopened already has its activity. Reveal only
	// additions to a live group that was open in the previous build.
	reduce := a.reduceMotion()
	still := reduce || c.Instant()
	now := c.Now()
	streaming := message.Streaming && len(row.Activity) > 0 && len(message.Blocks) > 0 &&
		row.Activity[len(row.Activity)-1].ID == message.Blocks[len(message.Blocks)-1].ID
	var starts []time.Time
	if message.Streaming && len(row.Activity) > 0 {
		_, seen := a.activityReveals[row.ID+":"+row.Activity[0].ID]
		starts = a.activityRevealStarts(row.ID, row.Activity, streaming, seen && open.Peek() && !still, now)
	}
	clock := ui.NewSignal(now)
	if !still {
		var deadline time.Time
		for _, start := range starts {
			if !start.IsZero() {
				end := start.Add(max(activityRowRevealDuration, activityConnectorDuration))
				if end.After(deadline) {
					deadline = end
				}
			}
		}
		if now.Before(deadline) {
			ui.OnFrame(func(frame ui.Frame) bool {
				clock.Set(frame.Now)
				return frame.Now.Before(deadline)
			})
		}
	}
	motion := a.activityMotion
	source, selection := a.linkSource, a.linkSelection
	root.Children(func() {
		parts := ui.CollapsibleBase(open)
		trigger := parts.Trigger.Key("activity-toggle:"+row.ID).
			Style(style.Width(style.Fill), style.Justify(style.Start), style.Position(style.Sticky),
				style.Top(0), style.Height(headerHeight), style.Align(style.Center)).
			Label(tr("Activity: ") + summary)
		if scroll != nil {
			// Scrolling moves the held header between the two states, and a
			// reused painting would keep whichever backdrop it was made with.
			ui.Watch(func() ui.Rect { return scroll.viewport().bounds }, func(_, _ ui.Rect) { trigger.Repaint() })
		}
		trigger.Material(activityStickyBackdrop{a: a, root: root, scroll: scroll, vibrant: c.Vibrancy()})
		if statusSession != "" {
			activityLabel, groupLabel := a.activityStatusLabel(statusSession), tr("Activity: ")+summary
			trigger.Label(func() string {
				if status := readStatus(); status.visible {
					return activityLabel + ": " + status.caption
				}
				return groupLabel
			})
		}
		fold := a.manualActivityFold(row.ID, open.Peek, "")
		trigger.OnChange(func() {
			fold()
			if message.Streaming && !autoExpand && open.Peek() {
				a.expanded[liveKey] = true
			}
			if !open.Peek() && motion != nil && trigger.Bounds().Y > root.Bounds().Y {
				motion.alignTop()
			}
		})
		hovered := ui.NewSignal(false)
		trigger.OnHover(func(over bool) { hovered.Set(over) })
		color := func() style.Color {
			if hovered.Get() || trigger.FocusVisible() {
				return a.palette.Text
			}
			return a.palette.Muted
		}
		trigger.Children(func() {
			titleRow := ui.Row().Style(style.MinWidth(0), style.Shrink(1), style.Height(headerHeight), style.Align(style.Center), style.Gap(8))
			if statusSession != "" {
				showStem := func() bool {
					status := readStatus()
					return status.visible && !status.retry && open.Get()
				}
				ui.Watch(showStem, func(_, _ bool) { titleRow.Repaint() })
				titleRow.Draw(func(p *ui.Painter, bounds ui.Rect) {
					if ui.Untrack(showStem) {
						a.activityStem(p, bounds.X+activityTrunkX, bounds.Y+headerHeight/2+6, headerHeight/2-6)
					}
				})
			}
			titleRow.Children(func() {
				renderTitle := func(status workingDisplay) {
					if status.visible {
						a.workingDisplayContent(statusSession, status, true)
						return
					}
					text := ui.Text(title).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(color), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
					// Compact mode shows the worked duration instead of the
					// counts. Anchor the tip to the visible label so it points at
					// that text rather than the middle of the full-width row, and
					// omit it where the header already shows the same summary.
					if title != summary {
						text = text.Tooltip(summary)
					}
					if streaming && !still {
						designsystem.ActivityShimmer(text, a.palette.Text)
					}
				}
				if statusSession == "" {
					renderTitle(workingDisplay{})
				} else {
					ui.DynamicOn(readStatus, renderTitle)
				}
			})
			a.activityDisclosure(open, color, 14)
		})
		parts.Panel(func(panel ui.Element) {
			previousMotion, previousSource, previousSelection := a.activityMotion, a.linkSource, a.linkSelection
			a.activityMotion, a.linkSource, a.linkSelection = motion, source, selection
			defer func() {
				a.activityMotion, a.linkSource, a.linkSelection = previousMotion, previousSource, previousSelection
			}()
			styleActivityFold(panel)
			// Source top pad continues the trunk instead of leaving a 2px gap.
			ui.Box().Style(style.Width(style.Fill), style.Height(2)).Draw(func(p *ui.Painter, r ui.Rect) {
				a.activityStem(p, r.X+activityTrunkX, r.Y, r.H)
			})
			for i, block := range row.Activity {
				live := message.Streaming && i == len(row.Activity)-1 && block.ID == message.Blocks[len(message.Blocks)-1].ID
				if block.Subagent != nil {
					ui.Column().Style(style.Width(style.Fill), style.Height(38), style.Padding(4, 0)).Children(func() { a.transcriptSubagent(*block.Subagent) })
				} else {
					motion := func() activityRowMotion {
						return activityMotionAt(starts, i, len(row.Activity), clock.Get(), still)
					}
					a.activityItem(row.ID+":"+block.ID, block, i+1 < len(row.Activity), live, motion)
				}
			}
		})
	})
}

// transcriptStickyTolerance is how far below the list top a held header can
// sit and still count as stuck: the list's own top padding and rounding stay
// inside it.
const transcriptStickyTolerance = float32(32)

// groupViewport reports the list viewport a group header sticks in, without
// tying this read to the frame that a scroll notification would follow.
func (a *App) groupViewport(scroll *transcriptScroll) ui.Rect {
	if scroll == nil {
		return ui.Rect{}
	}
	return ui.Untrack(func() ui.Rect { return scroll.viewport().bounds })
}

// heldAtTop reports whether a group header is held at the top of its list,
// where rows scroll underneath and it has to hide them. A header still inside
// the list keeps the page showing through: its own group is above it there, so
// the header covers nothing but itself.
func heldAtTop(header, group, viewport ui.Rect) bool {
	if group.H <= 0 || viewport.H <= 0 {
		return false
	}
	return header.Y > group.Y && header.Y <= viewport.Y+transcriptStickyTolerance
}

// activityStickyBlur is how much the held activity group header blurs the
// rows scrolling under it, in DIPs, where the shell is glass.
const activityStickyBlur = float32(12)

// activityStickyBackdrop is an activity group header's backdrop. In the list
// it paints nothing; held at the top it hides the rows scrolling under it.
// Where the shell is glass over the window material, the page shows through
// a progressive blur fading out down the header, so the band has no colour
// of its own to stand out against the page's glass and artwork. Where the
// shell is opaque the band takes the shell's own fill, the colour the
// window's root paints — not the darker window background.
type activityStickyBackdrop struct {
	a       *App
	root    ui.Element
	scroll  *transcriptScroll
	vibrant ui.Reader[bool]
}

func (m activityStickyBackdrop) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if !heldAtTop(box, m.root.Bounds(), m.a.groupViewport(m.scroll)) {
		return
	}
	surface := m.a.state.Settings.Appearance.Surface
	vibrant := ui.Untrack(m.vibrant.Get)
	if design.Frost(m.a.palette, surface, vibrant) && !p.Preferences().ReduceTransparency {
		(glass.Blur{Radius: activityStickyBlur, Mask: &ui.LinearGradient{
			From: style.RGB(0, 0, 0), To: style.Transparent, Angle: 180,
		}}).PaintMaterial(p, box, radii)
		return
	}
	p.Fill(box, m.a.palette.Shell, 0)
}

func activityMotionAt(starts []time.Time, index, count int, now time.Time, still bool) activityRowMotion {
	if index >= len(starts) {
		return activityRowMotion{progress: 1, content: 1, incoming: 1, continuation: disclosureOpacity(index+1 < count), settled: true}
	}
	progress := activityRevealProgress(starts[index], now, still, activityRowRevealDuration, activityRowRevealEase)
	connector := activityRevealProgress(starts[index], now, still, activityConnectorDuration, activityConnectorEase)
	incoming, branch := activityConnectorParts(connector, index > 0)
	var next float32
	if index+1 < len(starts) {
		next = activityRevealProgress(starts[index+1], now, still, activityConnectorDuration, activityConnectorEase)
	}
	return activityRowMotion{progress: progress, content: branch, incoming: incoming, continuation: activityContinuation(next), settled: progress >= 1 && connector >= 1}
}

func (a *App) activityDisclosure(open *ui.Signal[bool], color func() style.Color, size float32) ui.Element {
	progress := ui.NewAnimated(disclosureOpacity(open.Peek()), activityFoldAnimation)
	ui.Watch(open.Get, func(shown, _ bool) { progress.Set(disclosureOpacity(shown)) })
	chevron := ui.Box().Style(style.Width(18), style.Height(18), style.NoShrink(true))
	ui.Effect(func() { progress.Get(); color(); chevron.Repaint() })
	return chevron.Draw(func(p *ui.Painter, r ui.Rect) {
		activityChevron(p, r.X+(r.W-size)/2, r.Y+(r.H-size)/2, size, progress.Peek(), ui.Untrack(color))
	})
}

func disclosureOpacity(visible bool) float32 {
	if visible {
		return 1
	}
	return 0
}

func (a *App) rememberActivityFold(id string, open bool) {
	a.expanded["activity-open:"+id] = open
}

// activityRevealStarts records the first observation of each row. A zero
// start means the row was already present or arrived while the group was closed.
func (a *App) activityRevealStarts(rowID string, blocks []contracts.Block, streaming, animate bool, now time.Time) []time.Time {
	if a.activityReveals == nil {
		a.activityReveals = map[string]time.Time{}
	}
	starts := make([]time.Time, len(blocks))
	arrival := 0
	for i, block := range blocks {
		key := rowID + ":" + block.ID
		start, seen := a.activityReveals[key]
		switch {
		case !streaming:
			if !animate || now.Sub(start) > activityRevealSettleBuffer {
				delete(a.activityReveals, key)
				delete(a.activityRevealOwners, key)
				start = time.Time{}
			}
		case !animate:
			if !seen || !start.IsZero() {
				a.storeActivityReveal(key, time.Time{})
			}
			start = time.Time{}
		case !seen:
			start = now.Add(time.Duration(min(arrival, activityStaggerSteps)) * activityRowStagger)
			a.storeActivityReveal(key, start)
			arrival++
		case !start.IsZero() && now.Sub(start) >= max(activityRowRevealDuration, activityConnectorDuration):
			start = time.Time{}
			a.storeActivityReveal(key, start)
		}
		starts[i] = start
	}
	return starts
}

func (a *App) storeActivityReveal(key string, start time.Time) {
	a.activityReveals[key] = start
	if a.activityRevealOwners == nil {
		a.activityRevealOwners = make(map[string]string)
	}
	a.activityRevealOwners[key] = firstNonempty(a.linkSource, a.sessionID)
}

// A read is a record of which file the agent opened, not something to inspect:
// the row stays flat, states what it did in the same label word the other rows
// use, and the file name opens the file itself. No disclosure key, chevron or
// detail viewport belongs to it.
func (a *App) activityReadItem(id string, block contracts.Block, continues bool, motion func() activityRowMotion) {
	rowHeight := activityRowHeightFor()
	tool := block.Tool
	color := a.palette.Muted
	if tool.Failed() {
		color = a.palette.Danger
	}
	root := ui.Column().Key(id).Style(style.Width(style.Fill))
	root.Draw(func(p *ui.Painter, r ui.Rect) { a.activityRail(p, r, continues, motion(), rowHeight) })
	ui.Effect(func() { motion(); root.Repaint() })
	root.Children(func() {
		row := ui.Row().Style(style.Width(style.Fill), style.Justify(style.Start)).Label(tr("Read") + ": " + tool.Path)
		row.Style(activityRowStyle(motion, rowHeight))
		row.Children(func() {
			a.activityRowIcon("document", color, rowHeight)
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(rowHeight), style.Margin(0, 0, 0, activityTextGap), style.Align(style.Center), style.Gap(8), style.TextColor(color)).Children(func() {
				ui.Text(tr("Read")).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(color), style.SingleLine(true), style.NoShrink(true))
				a.activityFileBadge("activity-file:"+id, tool.Path, color)
				if summary := activityReadSummary(*tool); summary != "" {
					ui.Text(summary).Style(style.MinWidth(0), style.Shrink(1), style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(color), style.SingleLine(true))
				}
			})
		})
	})
}

func activityRowStyle(motion func() activityRowMotion, height float32) style.Attr {
	return style.Dynamic(func() style.Attr {
		frame := motion()
		if frame.settled {
			return style.Of(style.Height(height), style.Align(style.Center))
		}
		return style.Of(style.Height(height*frame.progress), style.Overflow(style.ClipY), style.Align(style.Start),
			style.Opacity(frame.content), style.Margin(activityRevealLift*(1-frame.content), 0, 0, 0))
	})
}

// activityRail fills one activity row's share of the tree, settled or growing.
func (a *App) activityRail(p *ui.Painter, r ui.Rect, continues bool, motion activityRowMotion, rowHeight float32) {
	if motion.settled {
		p.FillPath(activityRailPath(r.X, r.Y, r.H, continues, rowHeight), a.activityInk(.12))
		return
	}
	p.FillPath(activityRailRevealPath(r.X, r.Y, r.H, continues, motion.incoming, motion.content, motion.continuation, rowHeight), a.activityInk(.12))
}

// activityRowIcon places a row's icon in the shared tree gutter.
func (a *App) activityRowIcon(glyph string, color style.Color, rowHeight float32) {
	ui.Box().Style(style.Width(activityGutter), style.Height(rowHeight), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Position(style.Absolute), style.Left(activityIconLeft), style.Top(max(0, (rowHeight-activityIconSize)/2)), style.Width(activityIconSize), style.Height(activityIconSize), style.TextColor(color)).Children(func() { icon(glyph, activityIconSize) })
	})
}

// activityReadSummary states how much of the file the read returned. The core
// reports that window for text reads; a failed read shows why instead.
func activityReadSummary(tool contracts.ToolCall) string {
	if tool.Failed() {
		return firstLine(tool.Output)
	}
	if tool.ReadLines > 0 {
		return fmt.Sprintf(tr("%d lines"), tool.ReadLines)
	}
	return ""
}

// firstLine keeps a failure visible on the flat row instead of a disclosure.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func (a *App) activityItem(id string, block contracts.Block, continues, live bool, motion func() activityRowMotion) {
	rowHeight := activityRowHeightFor()
	if block.Tool != nil && block.Tool.Category() == contracts.ToolReadFile {
		a.activityReadItem(id, block, continues, motion)
		return
	}
	root := ui.Column().Key(id).Style(style.Width(style.Fill))
	expanded, manual := a.expanded["activity-open:"+id]
	thinking := block.Kind == "reasoning"
	mode := a.state.Settings.Appearance.ThinkingDisplay
	hidden := thinking && mode != "auto" && mode != "collapsed"
	open := ui.NewSignal(expanded || !manual && thinking && mode == "auto" && live && block.FinishedAt.IsZero())
	label, detail, glyph := activityTitle(block)
	var duration func() string
	if thinking {
		duration = a.sessionActivityDuration(block.StartedAt, block.FinishedAt)
	}
	color := a.palette.Muted
	var change *contracts.Change
	if block.Tool != nil && block.Tool.Failed() {
		color = a.palette.Danger
	}
	if block.Hook != nil && (block.Hook.Status == "failed" || block.Hook.Status == "blocked") {
		color = a.palette.Danger
	}
	if tool := block.Tool; tool != nil && tool.Status == "completed" && !tool.Failed() {
		change = tool.Diff
	}
	root.Draw(func(p *ui.Painter, r ui.Rect) { a.activityRail(p, r, continues, motion(), rowHeight) })
	ui.Effect(func() { motion(); root.Repaint() })
	root.Children(func() {
		if hidden {
			ui.Row().Style(style.Width(style.Fill), activityRowStyle(motion, rowHeight)).Children(func() {
				a.activityRowIcon(glyph, color, rowHeight)
				ui.Row().Style(style.Margin(0, 0, 0, activityTextGap), style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(color))
					ui.Text(duration).Style(style.FontFeatures("tnum"), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(color))
				})
			})
			return
		}
		parts := ui.CollapsibleBase(open)
		accessibleDetail := detail
		accessibleLabel := tr(label)
		if accessibleDetail != "" {
			if accessibleLabel != "" {
				accessibleLabel += ": "
			}
			accessibleLabel += accessibleDetail
		}
		if block.Hook != nil {
			accessibleLabel += ", " + string(block.Hook.Event) + ", " + tr(hookStatusLabel(block.Hook.Status))
		}
		if change != nil {
			accessibleLabel += fmt.Sprintf(" +%d -%d", change.Additions, change.Deletions)
		}
		trigger := parts.Trigger.Key("activity-item-toggle:"+id).
			Style(style.Width(style.Fill), style.Justify(style.Start), activityRowStyle(motion, rowHeight)).Label(accessibleLabel)
		trigger.OnChange(a.manualActivityFold(id, open.Peek, strings.TrimSuffix(id, ":"+block.ID)))
		hovered := ui.NewSignal(false)
		trigger.OnHover(func(over bool) { hovered.Set(over) })
		trigger.Children(func() {
			a.activityRowIcon(glyph, color, rowHeight)
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(rowHeight), style.Margin(0, 0, 0, activityTextGap), style.Align(style.Center), style.Gap(8), style.TextColor(color)).Children(func() {
				text := func() style.Color {
					if hovered.Get() && (block.Tool == nil || !block.Tool.Failed()) &&
						(block.Hook == nil || block.Hook.Status != "failed" && block.Hook.Status != "blocked") {
						return a.palette.Text
					}
					return color
				}
				if label != "" {
					ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(text), style.SingleLine(true), style.NoShrink(true))
				}
				if thinking {
					ui.Text(duration).Style(style.FontFeatures("tnum"), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(text))
				} else if activityFile(block) {
					a.activityFileBadge("activity-file:"+id, block.Tool.Path, color)
				} else if detail != "" {
					ui.Text(detail).Style(style.MinWidth(0), style.Shrink(1), style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(text), style.SingleLine(true))
				}
				if change != nil {
					controlDiffStats(change.Additions, change.Deletions)
				}
				if block.Hook != nil {
					ui.Text(string(block.Hook.Event)).Style(style.NoShrink(true), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(color))
					ui.Text(tr(hookStatusLabel(block.Hook.Status))).Style(style.NoShrink(true), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(color))
				}
				if tool := block.Tool; tool != nil && tool.Status == "interrupted" {
					// A cancelled call keeps the row's own ink; the label alone
					// says it stopped early instead of finishing.
					ui.Text(tr("Interrupted")).Key("activity-interrupted:"+id).Style(style.NoShrink(true), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
				}
				a.activityDisclosure(open, text, 12).
					Style(style.Opacity(func() float32 { return disclosureOpacity(hovered.Get() || trigger.FocusVisible()) }))
			})
		})
		parts.Panel(func(panel ui.Element) {
			styleActivityFold(panel)
			ui.Column().Style(style.Width(style.Fill), style.Padding(0, 0, 1, activityGutter+activityTextGap), style.Gap(0)).Children(func() {
				detail := block
				detail.ID = id
				a.activityDetail(detail, live)
			})
		})
	})
}

func (a *App) activityFileBadge(key, path string, color style.Color) {
	file, open := a.activityFileContext(path)
	badge := ui.ButtonBase().Style(style.Height(max(22, design.TextSize(design.TextBase)*1.5)), style.MinWidth(0), style.Shrink(1), style.Padding(0, 6, 0, 1), style.Gap(2), style.Radius(5), style.Background(a.activityInk(.06)), style.TextColor(color), style.Align(style.Center), style.Justify(style.Start)).Label(tr("Open file: ") + path)
	if key != "" {
		badge.Key(key)
	}
	name := activityBasename(path)
	if path != name {
		badge.Tooltip(path)
	}
	badge.OnClick(open)
	badge.Children(func() {
		ui.Row().Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Icon(workbench.FileIcon(file, a.palette.Dark)).Style(style.Width(14), style.Height(14)) })
		title := ui.Text(name).Style(style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(color))
		if path == name {
			title.TooltipTruncated()
		}
	})
}

// activityFileContext resolves a tool path against the file index of the
// project that rendered this row, and returns the action that opens it. The
// engine reports absolute tool paths while the index holds project-relative
// ones, so the lookup also tries the path relative to the source conversation.
func (a *App) activityFileContext(path string) (contracts.File, func()) {
	file := contracts.File{Path: path, Name: activityBasename(path), Kind: "file"}
	projectID, projectPath := a.projectID, ""
	sourceProject := contracts.Project{ID: projectID}
	for _, project := range a.state.Projects {
		if project.ID == projectID {
			projectPath = project.Path
			sourceProject = project
			break
		}
	}
	lookup := func(candidate string) (contracts.File, bool) {
		file, ok := a.transcriptFiles(sourceProject).files[activityFileKey(candidate)]
		return file, ok
	}
	for _, candidate := range []string{path, transcript.RelativeActivityPath(path, projectPath)} {
		if candidate == "" {
			continue
		}
		if found, ok := lookup(candidate); ok {
			file = found
			break
		}
	}
	sessionID := firstNonempty(a.linkSource, a.sessionID)
	if file.ID != "" {
		id := file.ID
		return file, func() { a.workspace.OpenFile(id) }
	}
	return file, func() {
		a.showLinkError(a.workspace.OpenLink(sessionID, path))
	}
}

func (a *App) activityDetail(block contracts.Block, live bool) {
	if block.Subagent != nil {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(block.Subagent.Task).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(block.Subagent.Summary).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		return
	}
	if block.Tool != nil && block.Tool.Diff != nil {
		tool := *block.Tool
		tool.ID = block.ID
		a.activityDiff(tool)
		return
	}
	a.activityTextDetail(block, live)
}

func (a *App) activityDiff(tool contracts.ToolCall) {
	change := *tool.Diff
	lineHeight := float32(a.state.Settings.Appearance.CodeFontSize) * 1.5
	container := ui.ScrollView().Key("activity-diff-viewport:"+tool.ID).Style(style.Width(style.Fill), style.MaxHeight(activityDetailLines*lineHeight+12), style.Padding(6, 0)).Label(tr("Activity diff"))
	state := &editor.DiffState{
		Old: editor.NewBuffer(change.OldContent), New: editor.NewBuffer(change.NewContent),
		Layout: editor.DiffUnified, FitContent: true, Wrap: false, NoLineNumbers: true, ExpandUnchanged: true,
	}
	state.Font = editor.Font{Family: design.MonoFont(a.state.Settings.Appearance.CodeFont), Size: float32(a.state.Settings.Appearance.CodeFontSize)}
	state.LineHeight = 1.5
	state.Theme = &editor.Theme{Text: a.palette.Muted, Background: style.Color{}, Added: a.palette.Success, Deleted: a.palette.Danger}
	container.Children(func() {
		editor.DiffView(state).Style(style.Width(style.Fill)).Label(tr("Change details"))
	})
}

// replyRetryable reports whether the reply's own turn ended failed or
// interrupted, which is when the engine can run that turn again from the tool
// results it already has.
func (a *App) replyRetryable(message contracts.Message) bool {
	if message.Role != "assistant" || message.SessionID == "" {
		return false
	}
	run, ok := a.latestRun(message.SessionID)
	if !ok {
		return false
	}
	// A turn id names the run the reply belongs to; without one the session's
	// recorded outcome is the only evidence that the latest run is that turn.
	if message.TurnID != "" {
		if run.ID != message.TurnID {
			return false
		}
	} else if !slices.ContainsFunc(a.state.Sessions, func(session contracts.Session) bool {
		return session.ID == message.SessionID && (session.LastOutcome == "failed" || session.LastOutcome == "interrupted")
	}) {
		return false
	}
	return run.Status == runStatusFailed || run.Status == runStatusInterrupted
}

func transcriptCopyButton(message contracts.Message) func() bool {
	c := ui.Current()
	var button ui.Element
	if message.Role == "user" {
		button = inlineIconButtonBase(tr("Copy message"))
	} else {
		button = ui.ButtonBase().Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Start))
	}
	feedback := ui.NewSignal("")
	label := func() string {
		if result := feedback.Get(); result != "" {
			return tr(result)
		}
		return tr("Copy message")
	}
	button.Key("copy-message:" + message.ID).Label(label).Tooltip(label).
		Style(style.When(func() bool { return feedback.Get() == "Copy failed. Try again." }, style.TextColor(style.Palette.Danger)))
	button.Children(func() {
		ui.Dynamic(func() {
			glyph := "copy"
			switch feedback.Get() {
			case "Copied":
				glyph = "check"
			case "Copy failed. Try again.":
				glyph = "close"
			}
			if message.Role == "user" {
				userMessageActionIcon(glyph)
			} else {
				icon(glyph, 12)
			}
		})
	})
	var cancel func()
	closed := false
	ui.OnCleanup(func() {
		closed = true
		if cancel != nil {
			cancel()
		}
	})
	button.OnClick(func() {
		c.WriteClipboardThen(contracts.MessageText(message), func(err error) {
			if closed {
				return
			}
			if cancel != nil {
				cancel()
			}
			result := "Copied"
			if err != nil {
				result = "Copy failed. Try again."
			}
			feedback.Set(result)
			c.Announce(tr(result))
			cancel = c.After(1500*time.Millisecond, func() { feedback.Set("") })
		})
	})
	return func() bool { return feedback.Get() != "" || button.Focused() }
}

func (a *App) transcriptFooter(message contracts.Message, hovered func() bool) {
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(max(16, design.TextSize(design.TextSmall)*1.5)), style.Margin(8, 0, 0, 0), style.Gap(6), style.Align(style.Center)).Children(func() {
		row := ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center))
		var metricsOpen, copyVisible func() bool
		row.Children(func() {
			copyVisible = transcriptCopyButton(message)
			metricsOpen = a.replyMetricsView(message)
			if a.replyRetryable(message) {
				// A reply whose own turn failed or was interrupted can be asked
				// for again; the engine reuses the tool results it already has.
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("refresh", tr("Retry response")).Disabled(a.sessionRunInFlight(message.SessionID)).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "message.retry", SessionID: message.SessionID})
				})
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(date(message.CreatedAt.Local(), "Jan 2, 3:04 PM")).Key("message-date:"+message.ID).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
		})
		row.Style(ui.LiveOpacity(func() float32 {
			return disclosureOpacity(hovered() || copyVisible() || metricsOpen())
		}))
	})
}

func (a *App) activityInk(opacity float32) style.Color {
	if a.palette.Dark {
		return style.Hex("#ffffff").Alpha(opacity)
	}
	return style.Hex("#000000").Alpha(opacity)
}

// Use the same ribbon rasterization as the row rail, including when the glyph
// center falls between pixel centers, so joined segments keep the same tint.
func (a *App) activityStem(p *ui.Painter, x, y, height float32) {
	x = float32(math.Floor(float64(x))) + .5
	var path ui.Path
	activityRibbon(&path, [][2]float32{{x, y}, {x, y + height}})
	p.FillPath(&path, a.activityInk(.12))
}

func activityChevron(p *ui.Painter, x, y, size, progress float32, color style.Color) {
	angle := float64(progress) * math.Pi / 2
	s, co := float32(math.Sin(angle)), float32(math.Cos(angle))
	point := func(dx, dy float32) (float32, float32) { return x + size/2 + dx*co - dy*s, y + size/2 + dx*s + dy*co }
	var path ui.Path
	path.MoveTo(point(-size/8, -size/4)).LineTo(point(size/8, 0)).LineTo(point(-size/8, size/4))
	p.StrokePath(&path, 1.3, color)
}

// The source unions clockwise 1px ribbons to avoid double-alpha intersections.
// FillPath's nonzero contour fill gives the same single contribution at forks.
func activityRailPath(x, y, height float32, continues bool, rowHeight float32) *ui.Path {
	return activityRailRevealPath(x, y, height, continues, 1, 1, 1, rowHeight)
}

// activityRailRevealPath draws the trunk, bend and branch ribbons
// progressively: incoming grows the trunk to the bend, continuation extends
// it toward the next arrival, and branch reveals the elbow and tip by
// distance along their path, so a changing branch length never speeds up.
func activityRailRevealPath(x, y, height float32, continues bool, incoming, branch, continuation, rowHeight float32) *ui.Path {
	var path ui.Path
	trunk := float32(math.Floor(float64(x+activityTrunkX))) + .5
	bendY := y + rowHeight/2 - activityBend
	if incoming > 0 {
		bottom := y + (rowHeight/2-activityBend)*incoming
		if incoming >= 1 && continues && continuation > 0 {
			bottom = bendY + max(height-(rowHeight/2-activityBend), 0)*continuation
		}
		activityRibbon(&path, [][2]float32{{trunk, y}, {trunk, bottom}})
	}
	if branch > 0 {
		relative := activityBranchPoints(branch)
		points := make([][2]float32, len(relative))
		for i, point := range relative {
			points[i] = [2]float32{trunk + point[0], bendY + point[1]}
		}
		activityRibbon(&path, points)
	}
	return &path
}

func activityBranchPoints(progress float32) [][2]float32 {
	points := make([][2]float32, 0, 26)
	for i := 0; i <= 24; i++ {
		t := float32(i) / 24
		points = append(points, [2]float32{activityBend * t * t, activityBend * (2*t - t*t)})
	}
	points = append(points, [2]float32{activityBranchEnd - activityTrunkX, activityBend})
	if progress >= 1 {
		return points
	}
	lengths := make([]float32, len(points)-1)
	total := float32(0)
	for i := 1; i < len(points); i++ {
		dx, dy := points[i][0]-points[i-1][0], points[i][1]-points[i-1][1]
		lengths[i-1] = float32(math.Hypot(float64(dx), float64(dy)))
		total += lengths[i-1]
	}
	remaining := total * max(0, min(progress, 1))
	visible := make([][2]float32, 0, len(points))
	visible = append(visible, points[0])
	for i := 1; i < len(points) && remaining > 0; i++ {
		t := min(remaining/lengths[i-1], 1)
		visible = append(visible, [2]float32{
			points[i-1][0] + (points[i][0]-points[i-1][0])*t,
			points[i-1][1] + (points[i][1]-points[i-1][1])*t,
		})
		remaining -= lengths[i-1]
	}
	return visible
}

func activityRibbon(path *ui.Path, points [][2]float32) {
	left, right := make([][2]float32, len(points)), make([][2]float32, len(points))
	for i, point := range points {
		a, b := points[max(0, i-1)], points[min(len(points)-1, i+1)]
		dx, dy := b[0]-a[0], b[1]-a[1]
		length := max(float32(math.Hypot(float64(dx), float64(dy))), .0001)
		nx, ny := -dy/length*.5, dx/length*.5
		left[i], right[i] = [2]float32{point[0] + nx, point[1] + ny}, [2]float32{point[0] - nx, point[1] - ny}
	}
	path.MoveTo(left[0][0], left[0][1])
	for _, point := range left[1:] {
		path.LineTo(point[0], point[1])
	}
	for i := len(right) - 1; i >= 0; i-- {
		path.LineTo(right[i][0], right[i][1])
	}
	path.Close()
}

func activityInvocation(text string) []string {
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		runes := []rune(raw)
		for len(runes) > 80 {
			lines = append(lines, string(runes[:80]))
			runes = runes[80:]
		}
		lines = append(lines, string(runes))
	}
	return lines
}
