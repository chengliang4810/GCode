package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"
)

type transcriptPosition struct {
	entry, block  int
	last, working bool
}

func transcriptPositions(rows []transcriptRow, activeTurn string) (positions []transcriptPosition, streamingText string) {
	entries := make([]contracts.Message, len(rows))
	for index, row := range rows {
		entries[index] = row.Message
		if row.Role == "assistant" {
			streamingText = ""
			if row.Streaming && len(row.Blocks) > 0 {
				block := row.Blocks[len(row.Blocks)-1]
				if block.Kind == "text" {
					streamingText = block.ID
				}
			}
		}
		if row.Role == "user" || len(row.Layout) == 0 {
			if row.Text != "" || len(row.Prompts) > 0 || len(row.Layout) > 0 {
				positions = append(positions, transcriptPosition{entry: index, block: -1, last: true})
			}
			continue
		}
		for block := range row.Layout {
			positions = append(positions, transcriptPosition{entry: index, block: block, last: block == len(row.Layout)-1})
		}
	}
	activityPosition := func(index int) (int, bool) {
		pos := positions[index]
		return pos.entry, pos.block >= 0 && len(rows[pos.entry].Layout[pos.block].Activity) != 0
	}
	working := -1
	if activeTurn == "" {
		working = transcript.WorkingGroup(entries, len(positions), activityPosition)
	} else {
		// Run updates and message updates arrive separately. A group can still
		// describe the current run after the newest message stops streaming.
		for i := len(positions) - 1; i >= 0; i-- {
			entry, activity := activityPosition(i)
			if activity && entries[entry].TurnID == activeTurn {
				working = i
				break
			}
		}
	}
	if working >= 0 {
		pos := positions[working]
		pos.working = true
		// Keep the running header at the end of its reply without moving it
		// past later messages, such as a user steering the current turn.
		end := working
		for end+1 < len(positions) && positions[end+1].entry == pos.entry {
			end++
		}
		pos.last = positions[end].last
		positions[end].last = false
		copy(positions[working:end], positions[working+1:end+1])
		positions[end] = pos
	}
	return positions, streamingText
}

func (a *app) drawTranscriptRow(k tokens, row transcriptRow, pos transcriptPosition, streamingText string, working mobileWorkingDisplay, revealGroup func()) {
	key := row.ID
	if pos.block >= 0 {
		key = row.Layout[pos.block].ID
	}
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	wrapper := ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(k.GapSmall))
	author := a.t(authorLabel(row.Role))
	wrapper.Role(ui.RoleGroup).Label(author)
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	copied := ui.Local(wrapper, "copied", func() replyCopyState { return replyCopyState{} })
	wrapper.Children(func() {
		mine := row.Role == "user"
		if row.Role != "user" && row.Role != "assistant" && pos.block <= 0 {
			// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(author).Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
		}
		body := func(text string, partial bool) {
			var content ui.Element
			if mine {
				// TODO(mygo 1.0): messageBubble no longer takes a context: give the key to the element it makes with .Key
				content = messageBubble(k, text)
			} else {
				// TODO(mygo 1.0): assistantMessage no longer takes a context: give the key to the element it makes with .Key
				content = assistantMessage(k, text, partial, a.openLoopbackPreview, a.openTranscriptHostFile, a.transcriptImageLoader())
			}
			messageCopyMenu(k, content, author+" "+a.t("Message"), a.t("Copy message"),
				&copied.open, func() { copied.write(row.Text) })
		}
		if pos.block < 0 {
			if row.Text != "" {
				body(row.Text, false)
			}
			for _, item := range row.Layout {
				if item.Block != nil && item.Block.Kind != "text" {
					a.standaloneTranscriptBlock(k, *item.Block)
				}
			}
		} else {
			item := row.Layout[pos.block]
			switch {
			case len(item.Activity) > 0:
				a.transcriptActivity(k, row.Message, item, working, revealGroup)
			case item.Block.Kind == "text":
				body(item.Block.Text, row.Streaming && item.Block.ID == streamingText)
			default:
				a.standaloneTranscriptBlock(k, *item.Block)
			}
		}
		if pos.last {
			for _, prompt := range row.Prompts {
				a.stepRow(k, prompt, stepStandalone)
			}
			if row.hasReplyFooter() {
				a.replyFooter(k, row, copied)
			}
		}
		a.replyCopyFeedback(k, copied, mine)
	})
}

func (a *app) standaloneTranscriptBlock(k tokens, block contracts.Block) {
	if item := block.Attachment; item != nil && item.AssetRef != "" && strings.HasPrefix(item.MIME, "image/") {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: item.Name, Glyph: icon("image"), Chevron: true,
			OnClick: func() { a.openTranscriptAttachment(*item) },
		})
		return
	}
	if step, ok := transcript.RowOf(block, false); ok {
		a.stepRow(k, step, stepStandalone)
	}
}

type transcriptActivityFold struct {
	open, openedLive bool
}

func (a *app) transcriptActivity(k tokens, message contracts.Message, row transcript.LayoutRow, working mobileWorkingDisplay, revealGroup func()) {
	root := ui.Column().Key("activity").Style(s.Width(s.Fill))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
	groupBounds := ui.Local(root, "group-bounds", func() ui.Handle { return ui.Handle{} })
	headerBounds := ui.Local(root, "header-bounds", func() ui.Handle { return ui.Handle{} })
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	root.Bind(groupBounds)
	fold := ui.Local(root, "fold", func() transcriptActivityFold { return transcriptActivityFold{} })
	live := message.Streaming || working.caption != ""
	if !live && fold.openedLive {
		*fold = transcriptActivityFold{}
	}
	summary := transcript.SummaryLabel(a.language, row.Summary)
	title := summary
	if row.Compact && !message.Streaming && message.DurationMS > 0 {
		title = a.t("Worked for ") + i18n.Duration(a.language, message.DurationMS)
	}
	spoken := a.t("Activity: ") + summary
	if working.caption != "" {
		spoken = a.t("Activity status") + ": " + working.caption
	}
	root.Children(func() {
		// TODO(mygo 1.0): ui.CollapsibleBase takes a signal in 1.0, not a pointer: keep fold.open in a *ui.Signal and pass it
		parts := ui.CollapsibleBase(&fold.open).Key("fold")
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Sticky is an attribute now: put s.Position(s.Sticky) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		trigger := parts.Trigger.FillWidth().MinHeight(k.TapTarget).Justify(s.Start).Gap(k.GapSmall).
			AlignItems(s.Center).Label(spoken).Sticky().Top(0).Background(k.ConversationPage).Bind(headerBounds)
		trigger.OnClick(func() {
			fold.openedLive = fold.open && live
			if !fold.open && headerBounds.Bounds().Y > groupBounds.Bounds().Y {
				revealGroup()
			}
		})
		if trigger.Pressed() {
			trigger.Background(k.Hit)
		}
		trigger.Children(func() {
			if working.caption != "" {
				drawWorkingContent(k, working, true)
			} else {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(title).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
			}
			arrow := "›"
			if fold.open {
				arrow = "⌄"
			}
			// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(arrow).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
		})
		parts.Panel(func() {
			for i, block := range row.Activity {
				rail := stepRailContinues
				if i == len(row.Activity)-1 {
					rail = stepRailEnds
				}
				live := message.Streaming && rail == stepRailEnds &&
					len(message.Blocks) > 0 && block.ID == message.Blocks[len(message.Blocks)-1].ID
				if step, ok := transcript.RowOf(block, live); ok {
					a.stepRow(k, step, rail)
				}
			}
		})
	})
}

type mobileWorkingDisplay struct {
	caption string
	elapsed string
	retry   bool
}

func (a *app) workingDisplay(status conversationStatus) mobileWorkingDisplay {
	c := ui.Current()
	display := mobileWorkingDisplay{caption: status.Phase, retry: status.Retrying}
	if display.caption == "" || display.retry || status.Since.IsZero() {
		return display
	}
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(time.Second)
	milliseconds := max(0, c.Now().Sub(status.Since).Milliseconds(), status.activeRun.DurationMS)
	display.elapsed = i18n.Duration(a.language, milliseconds)
	return display
}
