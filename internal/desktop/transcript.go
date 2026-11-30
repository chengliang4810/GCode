package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/linktarget"
	"gcode/internal/workbench"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	activityHeaderHeight = float32(26)
	activityHeaderInset  = float32(22)
	// The group keeps its existing title inset; the tree is rooted below the
	// activity glyph, independent of the disclosure at the end of the title.
	activityLeadingInset = float32(10)
	activityRowHeight    = float32(32)
	activityTextGap      = float32(8)
	activityTrunkX       = activityHeaderInset + activityGlyphSize/2
	activityBend         = float32(6)
	activityIconLeft     = activityTrunkX + 19.5
	activityBranchEnd    = activityIconLeft - 4
	activityIconSize     = float32(16)
	activityGutter       = activityIconLeft + activityIconSize
	activityDetailLines  = 24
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
}

// transcriptRowView renders one row of a transcript list: a user message, one
// projected block of an assistant entry, or an assistant entry that projected
// no rows. The list builds only the rows in view, so a row carries everything
// it shows: its share of the message, the message's footer when it is the
// entry's last row, and the pane's working trailer on the last row of all.
func (a *App) transcriptRowView(c *ui.Context, pane transcriptPane, entries []contracts.Message, rows []conversationRow, index int, layout transcriptRowLayout) {
	row := rows[index]
	workingGroup := workingActivityGroup(entries, rows)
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
	wrapper := ui.Row(c.Key("row:" + row.Key)).FillWidth().Justify(ui.Center)
	if row.User {
		pane.cache.bindMessageRailRow(wrapper, index)
	}
	// The framework polls for the pointer: the row under it claims the hover,
	// and the row that had it gives it up.
	if wrapper.Hovered() {
		a.hoverTranscriptRow(pane.scope, row.Key, true)
	} else if a.transcriptHover[pane.scope] == row.Key {
		a.hoverTranscriptRow(pane.scope, row.Key, false)
	}
	wrapper.Children(func() {
		column := ui.Column(c).FillWidth()
		if layout.width > 0 {
			column.MaxWidth(layout.width)
		}
		column.Padding(0, layout.padding).Children(func() {
			if row.TopGap > 0 {
				ui.Box(c).Height(row.TopGap).Shrink(0)
			}
			switch {
			case row.User:
				a.userMessage(c, message)
			case row.Message < 0:
				// The pane's working row holds only the trailer below.
			case row.Bare:
				// An assistant entry with no rows holds only its footer.
			default:
				block := a.transcriptRowAt(pane.cache, message, row.Block)
				if len(block.Activity) > 0 {
					statusSession := ""
					if index == workingGroup {
						statusSession = pane.session
					}
					a.activityGroup(c, block, message, statusSession)
					a.workflowActivityCards(c, pane.session, block.Activity, layout.width)
				} else if block.Block != nil {
					c.Key(block.ID)
					body := message
					body.Streaming = message.Streaming && block.Block.ID == pane.cache.streamingText
					previous := a.transcriptTableLayout
					a.transcriptTableLayout = layout
					a.transcriptBlock(c, body, *block.Block)
					a.transcriptTableLayout = previous
				}
			}
			if row.Last && !row.User && row.Message >= 0 {
				if !message.Streaming {
					a.transcriptFooter(c, message, a.transcriptEntryHovered(pane.scope, message.ID))
				}
				if workflowLaunchBlock(message.Blocks) == "" {
					a.workflowCompletionCards(c, message.ID, layout.width)
					a.workflowRunCards(c, message.ID, layout.width)
				}
			}
			if index == len(rows)-1 && workingGroup < 0 {
				a.workingTrailer(c, pane.session)
			}
		})
	})
}

// The newest group owns the active reply's status, including while text is
// arriving after it. Earlier groups keep their completed summaries.
func workingActivityGroup(entries []contracts.Message, rows []conversationRow) int {
	last := len(entries) - 1
	if last < 0 || !entries[last].Streaming || entries[last].Role != "assistant" {
		return -1
	}
	for i := len(rows) - 1; i >= 0 && rows[i].Message == last; i-- {
		if rows[i].Activity {
			return i
		}
	}
	return -1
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
	if a.transcriptHover == nil {
		a.transcriptHover = map[string]string{}
	}
	switch {
	case over:
		a.transcriptHover[pane] = key
	case a.transcriptHover[pane] == key:
		delete(a.transcriptHover, pane)
	}
}

// transcriptEntryHovered reports whether the pointer is over any row of the
// entry: a row's key is the entry's, or the entry's and its block's.
func (a *App) transcriptEntryHovered(pane, entryID string) bool {
	key := a.transcriptHover[pane]
	return key != "" && (key == entryID || strings.HasPrefix(key, entryID+":"))
}

// Native CollapsibleBase supplies pointer/keyboard toggling, focus, expanded
// accessibility state and reduced-motion handling. Only the source-specific
// geometry, typography and connector rail are painted by the application.
func (a *App) activityGroup(c *ui.Context, row transcriptRow, message contracts.Message, statusSession string) {
	root := ui.Column(c.Key(row.ID)).FillWidth().Margin(0, 0, 0, -activityLeadingInset)
	open := ui.Local(root, "open", func() bool { return false })
	openKey := "activity-open:" + row.ID
	liveKey := "activity-opened-live:" + row.ID
	manualOpen, manual := a.expanded[openKey]
	// Keep this marker outside the virtual row so an offscreen group also
	// closes when it is next rendered after the reply finishes.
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
	*open = manualOpen || !manual && autoExpand && !row.Compact && row.LiveTail
	summary := a.activitySummary(row.Summary)
	status, working := a.workingDisplayFor(c, statusSession)
	title := summary
	if row.Compact && !message.Streaming {
		duration := message.DurationMS
		if duration > 0 {
			title = a.workedFor(duration)
		}
	}
	// Rows streamed into the group that is still receiving the message's
	// latest work arrive with the reveal; history and settled work render
	// whole. The sweep starts with the group and keeps the summary legible
	// while its work runs. A frame with animations disabled (restoring
	// state, fixtures) renders every row settled and marks it seen.
	reduce := a.reduceMotion(c)
	still := reduce || c.Instant()
	now := c.Now()
	streaming := message.Streaming && len(row.Activity) > 0 && len(message.Blocks) > 0 &&
		row.Activity[len(row.Activity)-1].ID == message.Blocks[len(message.Blocks)-1].ID
	var headerStart time.Time
	var starts []time.Time
	if message.Streaming {
		headerStart, starts = a.activityRevealStarts(row.ID, row.Activity, streaming, streaming && !still, now)
	}
	headerProgress := activityRevealProgress(headerStart, now, still, activityRowRevealDuration, activityRowRevealEase)
	shimmerPhase := float32(-1)
	if streaming && !still && title != "" && !working {
		shimmerStart := ui.Local(root, "shimmer-start", func() time.Time { return now })
		shimmerPhase = activityShimmerPhase(*shimmerStart, now)
		c.After(activityShimmerFrame)
	}
	var motions []activityRowMotion
	if message.Streaming {
		motions = make([]activityRowMotion, len(row.Activity))
	}
	animating := headerProgress < 1
	for i := range motions {
		progress := activityRevealProgress(starts[i], now, still, activityRowRevealDuration, activityRowRevealEase)
		connector := activityRevealProgress(starts[i], now, still, activityConnectorDuration, activityConnectorEase)
		incoming, branch := activityConnectorParts(connector, i > 0)
		next := float32(0)
		if i+1 < len(starts) {
			next = activityRevealProgress(starts[i+1], now, reduce, activityConnectorDuration, activityConnectorEase)
		}
		motions[i] = activityRowMotion{
			progress: progress, content: branch, incoming: incoming,
			continuation: activityContinuation(next),
			settled:      progress >= 1 && connector >= 1,
		}
		animating = animating || !motions[i].settled
	}
	if animating && !still {
		c.After(activityMotionFrame)
	}
	root.Children(func() {
		parts := ui.CollapsibleBaseWithAnimation(c.Key("activity-toggle:"+row.ID), open, activityFoldAnimation)
		trigger := parts.Trigger.FillWidth().Justify(ui.Start).Label(tr(c, "Activity: ") + summary)
		if working {
			trigger.Label(a.activityStatusLabel(c, statusSession) + ": " + status.caption)
		}
		if headerProgress < 1 {
			trigger.Height(activityHeaderHeight * headerProgress).ClipY().AlignItems(ui.Start)
		} else {
			trigger.Height(activityHeaderHeight).AlignItems(ui.Center)
		}
		trigger.OnClick(a.manualActivityFold(c, row.ID, open, ""))
		trigger.Children(func() {
			ui.Box(c).Size(activityHeaderInset, activityHeaderHeight).Shrink(0).Draw(func(p *ui.Painter, bounds ui.Rect) {
				if *open && working && !status.retry {
					a.activityStem(p, bounds.X+activityTrunkX, bounds.Y+activityHeaderHeight/2+6, activityHeaderHeight/2-6)
				}
			})
			color := a.palette.Muted
			if trigger.Hovered() || trigger.FocusVisible() {
				color = a.palette.Text
			}
			titleRow := ui.Row(c).MinWidth(0).Shrink(1).Height(activityHeaderHeight).AlignItems(ui.Center).Gap(8)
			titleRow.Children(func() {
				if working {
					a.workingDisplayContent(c, statusSession, status)
					return
				}
				text := ui.Text(c, title).FontSize(design.TextSize(c, design.TextBase)).TextColor(color).MinWidth(0).Shrink(1).SingleLine()
				// Compact mode shows the worked duration instead of the
				// counts. Anchor the tip to the visible label so it points at
				// that text rather than the middle of the full-width row, and
				// omit it where the header already shows the same summary.
				if title != summary {
					text = text.Tooltip(summary)
				}
			})
			if shimmerPhase >= 0 && !working {
				a.activityShimmerTitle(c, titleRow, title, shimmerPhase)
			}
			a.activityDisclosure(c.Key("activity-chevron:"+row.ID), parts.Progress(), color, 14)
		})
		parts.Panel(func() {
			// Source top pad continues the trunk instead of leaving a 2px gap.
			ui.Box(c).FillWidth().Height(2).Draw(func(p *ui.Painter, r ui.Rect) {
				a.activityStem(p, r.X+activityTrunkX, r.Y, r.H)
			})
			for i, block := range row.Activity {
				live := message.Streaming && i == len(row.Activity)-1 && block.ID == message.Blocks[len(message.Blocks)-1].ID
				if block.Subagent != nil {
					ui.Column(c).FillWidth().Height(38).Padding(4, 0).Children(func() { a.transcriptSubagent(c, *block.Subagent) })
				} else {
					motion := activityRowMotion{progress: 1, content: 1, incoming: 1, settled: true}
					if i+1 < len(row.Activity) {
						motion.continuation = 1
					}
					if len(motions) > 0 {
						motion = motions[i]
					}
					a.activityItem(c, row.ID+":"+block.ID, block, i+1 < len(row.Activity), live, motion)
				}
			}
		})
	})
}

func (a *App) activityDisclosure(c *ui.Context, progress float32, color ui.Color, size float32) {
	ui.Box(c).Size(18, 18).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		activityChevron(p, r.X+(r.W-size)/2, r.Y+(r.H-size)/2, size, progress, color)
	})
}

func (a *App) rememberActivityFold(id string, open bool) {
	a.expanded["activity-open:"+id] = open
}

// activityRevealStarts returns the group header's and each activity row's
// reveal start time. Rows streamed into a live group animate in with a
// stagger; history and settled work render whole. A streaming group read
// with animations disabled (animate false) marks its rows seen without
// starting them, so a snapshot restored mid-stream never replays.
func (a *App) activityRevealStarts(rowID string, blocks []contracts.Block, streaming, animate bool, now time.Time) (time.Time, []time.Time) {
	if a.activityReveals == nil {
		a.activityReveals = map[string]time.Time{}
	}
	starts := make([]time.Time, len(blocks))
	headerStart := a.activityReveals[rowID]
	hadAny := !headerStart.IsZero()
	if !hadAny {
		for _, block := range blocks {
			if _, ok := a.activityReveals[rowID+":"+block.ID]; ok {
				hadAny = true
				break
			}
		}
	}
	if !streaming {
		// Keep a reveal that is still running alive, and drop the entries
		// once it settles so replayed history and old sessions accumulate
		// nothing.
		for i, block := range blocks {
			key := rowID + ":" + block.ID
			if start, ok := a.activityReveals[key]; ok {
				starts[i] = start
				if now.Sub(start) > activityRevealSettleBuffer {
					delete(a.activityReveals, key)
					delete(a.activityRevealOwners, key)
				}
			}
		}
		if !headerStart.IsZero() && now.Sub(headerStart) > activityRevealSettleBuffer {
			delete(a.activityReveals, rowID)
			delete(a.activityRevealOwners, rowID)
			headerStart = time.Time{}
		}
		return headerStart, starts
	}
	if !hadAny && animate {
		headerStart = now
		a.storeActivityReveal(rowID, headerStart)
	}
	delay := activityFirstRowDelay
	if hadAny {
		delay = 0
	}
	arrival := 0
	for i, block := range blocks {
		key := rowID + ":" + block.ID
		if start, ok := a.activityReveals[key]; ok {
			starts[i] = start
			continue
		}
		if !animate {
			// Mark the row seen without animating it: it reached the view
			// in a frame that renders changes settled.
			a.storeActivityReveal(key, now.Add(-activityRevealSettleBuffer))
			continue
		}
		start := now.Add(delay + time.Duration(arrival)*activityRowStagger)
		a.storeActivityReveal(key, start)
		starts[i] = start
		arrival++
	}
	return headerStart, starts
}

func (a *App) storeActivityReveal(key string, start time.Time) {
	a.activityReveals[key] = start
	if a.activityRevealOwners == nil {
		a.activityRevealOwners = make(map[string]string)
	}
	a.activityRevealOwners[key] = firstNonempty(a.linkSource, a.sessionID)
}

// activityShimmerTitle sweeps a light band across a live group's summary by
// repainting the shaped line through narrow moving clips, one strip at a
// time, so the label stays one run of text to shaping and to assistive
// technology.
func (a *App) activityShimmerTitle(c *ui.Context, el ui.Element, title string, phase float32) {
	a.activityShimmerInk(c, el, title, phase, 0, a.palette.Muted, a.palette.Text)
}

func (a *App) activityShimmerInk(c *ui.Context, el ui.Element, title string, phase float32, weight int, base, peak ui.Color) {
	family, size := c.Theme().Font, design.TextSize(c, design.TextBase)
	span := ui.Span{Text: title, Font: family, Size: size, Weight: weight}
	advance, _ := c.MeasureText(0, span)
	if advance <= 0 {
		return
	}
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		width := min(advance, r.W)
		_, height := p.MeasureText(0, span)
		y := r.Y + (r.H-height)/2
		for x := float32(0); x < width; x += activityShimmerStrip {
			amount := activityShimmerAmount((x+activityShimmerStrip/2)/max(width, 1), phase)
			if amount <= 0.001 {
				continue
			}
			left, right := r.X+x, min(r.X+x+activityShimmerStrip, r.X+width)
			p.Clip(ui.Rect{X: left, Y: r.Y, W: right - left, H: r.H}, 0, func() {
				ink := span
				ink.Color = base.Mix(peak, amount)
				p.RichText(r.X, y, 0, ink)
			})
		}
	})
}

// A read is a record of which file the agent opened, not something to inspect:
// the row stays flat, states what it did in the same label word the other rows
// use, and the file name opens the file itself. No disclosure key, chevron or
// detail viewport belongs to it.
func (a *App) activityReadItem(c *ui.Context, id string, block contracts.Block, continues bool, motion activityRowMotion) {
	tool := block.Tool
	color := a.palette.Muted
	if tool.Failed() {
		color = a.palette.Danger
	}
	root := ui.Column(c.Key(id)).FillWidth()
	root.Draw(func(p *ui.Painter, r ui.Rect) { a.activityRail(p, r, continues, motion) })
	root.Children(func() {
		row := ui.Row(c).FillWidth().Justify(ui.Start).Label(tr(c, "Read") + ": " + tool.Path)
		if motion.settled {
			row.Height(activityRowHeight).AlignItems(ui.Center)
		} else {
			row.Height(activityRowHeight*motion.progress).ClipY().AlignItems(ui.Start).
				Opacity(motion.content).Margin(activityRevealLift*(1-motion.content), 0, 0, 0)
		}
		row.Children(func() {
			a.activityRowIcon(c, "document", color)
			ui.Row(c).Grow(1).MinWidth(0).Height(30).Margin(0, 0, 0, activityTextGap).AlignItems(ui.Center).Gap(8).TextColor(color).Children(func() {
				ui.Text(c, tr(c, "Read")).FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(color).SingleLine().Shrink(0)
				a.activityFileBadge(c, "activity-file:"+id, tool.Path, color)
				if summary := activityReadSummary(c, *tool); summary != "" {
					ui.Text(c, summary).MinWidth(0).Shrink(1).FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(color).SingleLine()
				}
			})
		})
	})
}

// activityRail fills one activity row's share of the tree, settled or growing.
func (a *App) activityRail(p *ui.Painter, r ui.Rect, continues bool, motion activityRowMotion) {
	if motion.settled {
		p.FillPath(activityRailPath(r.X, r.Y, r.H, continues), a.activityInk(.12))
		return
	}
	p.FillPath(activityRailRevealPath(r.X, r.Y, r.H, continues, motion.incoming, motion.content, motion.continuation), a.activityInk(.12))
}

// activityRowIcon places a row's icon in the shared tree gutter.
func (a *App) activityRowIcon(c *ui.Context, glyph string, color ui.Color) {
	ui.Box(c).Width(activityGutter).Height(activityRowHeight).Shrink(0).Children(func() {
		ui.Row(c).Absolute().Left(activityIconLeft).Top(8).Size(activityIconSize, activityIconSize).TextColor(color).Children(func() { icon(c, glyph, activityIconSize) })
	})
}

// activityReadSummary states how much of the file the read returned. The core
// reports that window for text reads; a failed read shows why instead.
func activityReadSummary(c *ui.Context, tool contracts.ToolCall) string {
	if tool.Failed() {
		return firstLine(tool.Output)
	}
	if tool.ReadLines > 0 {
		return fmt.Sprintf(tr(c, "%d lines"), tool.ReadLines)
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

func (a *App) activityItem(c *ui.Context, id string, block contracts.Block, continues, live bool, motion activityRowMotion) {
	if block.Tool != nil && block.Tool.Category() == contracts.ToolReadFile {
		a.activityReadItem(c, id, block, continues, motion)
		return
	}
	root := ui.Column(c.Key(id)).FillWidth()
	open := ui.Local(root, "open", func() bool { return false })
	*open = a.expanded["activity-open:"+id]
	label, detail, glyph := activityTitle(block)
	if block.Kind == "reasoning" && !*open {
		detail = reasoningPreview(block.Text, live)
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
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if motion.settled {
			p.FillPath(activityRailPath(r.X, r.Y, r.H, continues), a.activityInk(.12))
			return
		}
		p.FillPath(activityRailRevealPath(r.X, r.Y, r.H, continues, motion.incoming, motion.content, motion.continuation), a.activityInk(.12))
	})
	root.Children(func() {
		parts := ui.CollapsibleBaseWithAnimation(c.Key("activity-item-toggle:"+id), open, activityFoldAnimation)
		// 行名由动作词和可读描述拼成，描述缺省时只留动作词：块编号是数据
		// 标识，读屏念出来对用户没有意义。
		accessibleDetail := detail
		if block.Kind == "reasoning" {
			// A reasoning row that is still streaming is named by its first
			// settled paragraph: the preview line changes with every token, and
			// a label that churns is worse than one that names only the action.
			// Once it settles, the name is its first line, whether the row is
			// open or shut: a row's name must not change as it expands.
			if live {
				accessibleDetail = reasoningLead(block.Text)
			} else {
				accessibleDetail = reasoningPreview(block.Text, false)
			}
		}
		accessibleLabel := tr(c, label)
		if accessibleDetail != "" {
			if accessibleLabel != "" {
				accessibleLabel += ": "
			}
			accessibleLabel += accessibleDetail
		}
		if block.Hook != nil {
			accessibleLabel += ", " + string(block.Hook.Event) + ", " + tr(c, hookStatusLabel(block.Hook.Status))
		}
		if change != nil {
			accessibleLabel += fmt.Sprintf(" +%d -%d", change.Additions, change.Deletions)
		}
		trigger := parts.Trigger.FillWidth().Justify(ui.Start).Label(accessibleLabel)
		if motion.settled {
			trigger.Height(activityRowHeight).AlignItems(ui.Center)
		} else {
			// The row grows in while its content fades and lifts with the
			// branch leg of the slower connector draw.
			trigger.Height(activityRowHeight*motion.progress).ClipY().AlignItems(ui.Start).
				Opacity(motion.content).Margin(activityRevealLift*(1-motion.content), 0, 0, 0)
		}
		trigger.OnClick(a.manualActivityFold(c, id, open, strings.TrimSuffix(id, ":"+block.ID)))
		trigger.Children(func() {
			ui.Box(c).Width(activityGutter).Height(activityRowHeight).Shrink(0).Children(func() {
				ui.Row(c).Absolute().Left(activityIconLeft).Top(8).Size(activityIconSize, activityIconSize).TextColor(color).Children(func() { icon(c, glyph, activityIconSize) })
			})
			ui.Row(c).Grow(1).MinWidth(0).Height(30).Margin(0, 0, 0, activityTextGap).AlignItems(ui.Center).Gap(8).TextColor(color).Children(func() {
				text := color
				if trigger.Hovered() && (block.Tool == nil || !block.Tool.Failed()) &&
					(block.Hook == nil || block.Hook.Status != "failed" && block.Hook.Status != "blocked") {
					text = a.palette.Text
				}
				if label != "" {
					ui.Text(c, tr(c, label)).FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(text).SingleLine().Shrink(0)
				}
				if activityFile(block) {
					a.activityFileBadge(c, "activity-file:"+id, block.Tool.Path, color)
				} else if detail != "" {
					ui.Text(c, detail).MinWidth(0).Shrink(1).FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(text).SingleLine()
				}
				if change != nil {
					controlDiffStats(c.Key("activity-diff-stats:"+id), change.Additions, change.Deletions)
				}
				if block.Hook != nil {
					ui.Text(c, string(block.Hook.Event)).Shrink(0).
						FontSize(design.TextSize(c, design.TextBase)).TextColor(color)
					ui.Text(c, tr(c, hookStatusLabel(block.Hook.Status))).Shrink(0).
						FontSize(design.TextSize(c, design.TextBase)).TextColor(color)
				}
				if tool := block.Tool; tool != nil && tool.Status == "interrupted" {
					// A cancelled call keeps the row's own ink; the label alone
					// says it stopped early instead of finishing.
					ui.Text(c.Key("activity-interrupted:"+id), tr(c, "Interrupted")).Shrink(0).
						FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
				}
				a.activityDisclosure(c.Key("activity-chevron:"+id), parts.Progress(), color, 12)
			})
		})
		parts.Panel(func() {
			ui.Column(c).FillWidth().Padding(0, 0, 1, activityGutter+activityTextGap).Gap(0).Children(func() {
				detail := block
				detail.ID = id
				a.activityDetail(c, detail, live)
			})
		})
	})
}

func (a *App) activityFileBadge(c *ui.Context, key, path string, color ui.Color) {
	file, open := a.activityFileContext(path)
	badge := ui.ButtonBase(c).Height(max(22, design.TextSize(c, design.TextBase)*1.5)).MinWidth(0).Shrink(1).Padding(0, 6, 0, 1).Gap(2).Radius(5).Background(a.activityInk(.06)).TextColor(color).AlignItems(ui.Center).Justify(ui.Start).Tooltip(path).Label(tr(c, "Open file: ") + path)
	if key != "" {
		badge.Key(key)
	}
	badge.OnClick(open)
	badge.Children(func() {
		ui.Row(c).Size(20, 20).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() { ui.Icon(c, workbench.FileIcon(file, a.palette.Dark)).Size(14, 14) })
		ui.Text(c, activityBasename(path)).MinWidth(0).Shrink(1).SingleLine().FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(color)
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
	for _, candidate := range []string{path, activityRelativePath(path, projectPath)} {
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
		if err := a.workspace.OpenLink(sessionID, path); err != nil {
			a.errorText = err.Error()
		}
	}
}

// activityRelativePath turns an absolute tool path into the project-relative
// path the file index uses. Paths already relative, or outside the project,
// yield no candidate; the caller then falls back to a linked open.
func activityRelativePath(path, projectPath string) string {
	if projectPath == "" {
		return ""
	}
	_, relative, inside, err := linktarget.ResolveFile(path, projectPath)
	if err != nil || !inside {
		return ""
	}
	return relative
}

func (a *App) activityDetail(c *ui.Context, block contracts.Block, live bool) {
	if block.Subagent != nil {
		ui.Text(c, block.Subagent.Task).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		ui.Text(c, block.Subagent.Summary).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		return
	}
	if block.Tool != nil && block.Tool.Diff != nil {
		tool := *block.Tool
		tool.ID = block.ID
		a.activityDiff(c, tool)
		return
	}
	a.activityTextDetail(c, block, live)
}

func (a *App) activityDiff(c *ui.Context, tool contracts.ToolCall) {
	change := *tool.Diff
	lineHeight := float32(a.state.Settings.Appearance.CodeFontSize) * 1.5
	container := ui.Scroll(c.Key("activity-diff-viewport:"+tool.ID)).FillWidth().
		MaxHeight(activityDetailLines*lineHeight+12).Padding(6, 0).Label(tr(c, "Activity diff"))
	cache := ui.Local(container, "diff", func() activityDiffCache {
		return activityDiffCache{old: change.OldContent, current: change.NewContent, state: editor.DiffState{Old: editor.NewBuffer(change.OldContent), New: editor.NewBuffer(change.NewContent), Layout: editor.DiffUnified, FitContent: true, Wrap: false, NoLineNumbers: true, NoSeparators: true}}
	})
	if cache.old != change.OldContent {
		cache.old = change.OldContent
		cache.state.Old.Reset(change.OldContent)
	}
	if cache.current != change.NewContent {
		cache.current = change.NewContent
		cache.state.New.Reset(change.NewContent)
	}
	state := &cache.state
	state.Font = ui.Font{Family: design.MonoFont(a.state.Settings.Appearance.CodeFont), Size: float32(a.state.Settings.Appearance.CodeFontSize)}
	state.LineHeight = 1.5
	state.Theme = &editor.Theme{Text: a.palette.Muted, Background: ui.Color{}, Added: a.palette.Success, Deleted: a.palette.Danger}
	container.Children(func() {
		editor.DiffView(c, state).FillWidth().Label(tr(c, "Change details"))
	})
}

type activityDiffCache struct {
	old, current string
	state        editor.DiffState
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

type messageCopyFeedback struct {
	result   string
	until    time.Time
	announce bool
}

func transcriptCopyButton(c *ui.Context, message contracts.Message) bool {
	button := ui.ButtonBase(c.Key("copy-message:"+message.ID)).Size(16, 16).AlignItems(ui.Center).Justify(ui.Start)
	state := ui.Local(button, "feedback", func() messageCopyFeedback { return messageCopyFeedback{} })
	label, glyph := "Copy message", "copy"
	if state.announce {
		state.announce = false
		state.until = c.Now().Add(1500 * time.Millisecond)
		c.Announce(tr(c, state.result))
	}
	active := c.Now().Before(state.until)
	if active {
		label, glyph = state.result, "check"
		if label != "Copied" {
			glyph = "close"
			button.TextColor(c.Theme().Danger)
		}
		c.After(state.until.Sub(c.Now()))
	}
	button.Label(tr(c, label)).Tooltip(tr(c, label)).Children(func() { icon(c, glyph, 12) })
	if button.Clicked() {
		var text []string
		for _, block := range message.Blocks {
			if block.Kind == "text" && block.Text != "" {
				text = append(text, block.Text)
			}
		}
		c.WriteClipboardThen(strings.Join(text, "\n\n"), func(err error) {
			state.result = "Copied"
			if err != nil {
				state.result = "Copy failed. Try again."
			}
			state.announce = true
		})
	}
	return active || button.Focused()
}

func (a *App) transcriptFooter(c *ui.Context, message contracts.Message, hovered bool) {
	ui.Row(c).FillWidth().MinHeight(max(16, design.TextSize(c, design.TextSmall)*1.5)).Margin(8, 0, 0, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		row := ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center)
		metricsOpen, copyVisible := false, false
		row.Children(func() {
			copyVisible = transcriptCopyButton(c, message)
			metricsOpen = a.replyMetricsView(c, message)
			if a.replyRetryable(message) {
				// A reply whose own turn failed or was interrupted can be asked
				// for again; the engine reuses the tool results it already has.
				iconButton(c.Key("retry-message:"+message.ID), "refresh", tr(c, "Retry response")).Disabled(a.sessionRunInFlight(message.SessionID)).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "message.retry", SessionID: message.SessionID})
				})
			}
			ui.Text(c.Key("message-date:"+message.ID), date(c, message.CreatedAt.Local(), "Jan 2, 3:04 PM")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
		})
		if !hovered && !metricsOpen && !copyVisible {
			row.Opacity(0)
		}
	})
}

func (a *App) activityInk(opacity float32) ui.Color {
	if a.palette.Dark {
		return ui.Hex("#ffffff").Alpha(opacity)
	}
	return ui.Hex("#000000").Alpha(opacity)
}

// Use the same ribbon rasterization as the row rail, including when the glyph
// center falls between pixel centers, so joined segments keep the same tint.
func (a *App) activityStem(p *ui.Painter, x, y, height float32) {
	x = float32(math.Floor(float64(x))) + .5
	var path ui.Path
	activityRibbon(&path, [][2]float32{{x, y}, {x, y + height}})
	p.FillPath(&path, a.activityInk(.12))
}

func activityChevron(p *ui.Painter, x, y, size, progress float32, color ui.Color) {
	angle := float64(progress) * math.Pi / 2
	s, co := float32(math.Sin(angle)), float32(math.Cos(angle))
	point := func(dx, dy float32) (float32, float32) { return x + size/2 + dx*co - dy*s, y + size/2 + dx*s + dy*co }
	var path ui.Path
	path.MoveTo(point(-size/8, -size/4)).LineTo(point(size/8, 0)).LineTo(point(-size/8, size/4))
	p.StrokePath(&path, 1.3, color)
}

// The source unions clockwise 1px ribbons to avoid double-alpha intersections.
// FillPath's nonzero contour fill gives the same single contribution at forks.
func activityRailPath(x, y, height float32, continues bool) *ui.Path {
	return activityRailRevealPath(x, y, height, continues, 1, 1, 1)
}

// activityRailRevealPath draws the trunk, bend and branch ribbons
// progressively: incoming grows the trunk to the bend, continuation extends
// it toward the next arrival, and branch reveals the elbow and tip by
// distance along their path, so a changing branch length never speeds up.
func activityRailRevealPath(x, y, height float32, continues bool, incoming, branch, continuation float32) *ui.Path {
	var path ui.Path
	trunk := float32(math.Floor(float64(x+activityTrunkX))) + .5
	bendY := y + activityRowHeight/2 - activityBend
	if incoming > 0 {
		bottom := y + (activityRowHeight/2-activityBend)*incoming
		if incoming >= 1 && continues && continuation > 0 {
			bottom = bendY + max(height-(activityRowHeight/2-activityBend), 0)*continuation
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
