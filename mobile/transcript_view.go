package main

import (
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
	copied := &replyCopyState{}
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
				func() { copied.write(row.Text) })
		}
		if pos.block < 0 {
			if mine {
				// Files and pictures read above what the user typed.
				for _, item := range row.Layout {
					if item.Block != nil && item.Block.Kind != "text" {
						a.standaloneTranscriptBlock(k, *item.Block, working.since)
					}
				}
				if row.Text != "" {
					body(row.Text, false)
				}
			} else {
				if row.Text != "" {
					body(row.Text, false)
				}
				for _, item := range row.Layout {
					if item.Block != nil && item.Block.Kind != "text" {
						a.standaloneTranscriptBlock(k, *item.Block, working.since)
					}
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
				a.standaloneTranscriptBlock(k, *item.Block, working.since)
			}
		}
		if pos.last {
			for _, prompt := range row.Prompts {
				a.stepRow(k, prompt, stepStandalone, working.since)
			}
			if row.hasReplyFooter() {
				a.replyFooter(k, row, copied)
			}
		}
		a.replyCopyFeedback(k, copied, mine)
	})
}

func (a *app) standaloneTranscriptBlock(k tokens, block contracts.Block, start time.Time) {
	if item := block.Attachment; item != nil && item.AssetRef != "" && attachmentIsImage(item.MIME) {
		a.transcriptImageAttachment(k, *item)
		return
	}
	if step, ok := transcript.RowOf(block, false); ok {
		a.stepRow(k, step, stepStandalone, start)
	}
}

func (a *app) transcriptActivity(k tokens, message contracts.Message, row transcript.LayoutRow, working mobileWorkingDisplay, revealGroup func()) {
	root := ui.Column().Key("activity").Style(s.Width(s.Fill))
	open := ui.NewSignal(transcript.LiveThinking(message, row.Activity, a.thinkingDisplay()))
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
		parts := ui.CollapsibleBase(open)
		trigger := parts.Trigger.Key("fold").Label(spoken).Style(
			s.Width(s.Fill), s.MinHeight(k.TapTarget), s.Justify(s.Start), s.Gap(k.GapSmall), s.Align(s.Center),
			s.Position(s.Sticky), s.Top(0), s.Background(k.ConversationPage), s.Pressed(s.Background(k.Hit)))
		ui.Watch(open.Get, func(expanded, wasExpanded bool) {
			if wasExpanded && !expanded && trigger.Bounds().Y > root.Bounds().Y {
				revealGroup()
			}
		})
		trigger.Children(func() {
			if working.caption != "" {
				drawWorkingContent(k, working, true)
			} else {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(title).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.FontFeatures("tnum"), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
			}
			ui.Text(func() string {
				if open.Get() {
					return "⌄"
				}
				return "›"
			}).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
		})
		parts.Panel(func(_ ui.Element) {
			for i, block := range row.Activity {
				rail := stepRailContinues
				if i == len(row.Activity)-1 {
					rail = stepRailEnds
				}
				live := message.Streaming && rail == stepRailEnds &&
					len(message.Blocks) > 0 && block.ID == message.Blocks[len(message.Blocks)-1].ID
				if step, ok := transcript.RowOf(block, live); ok {
					a.stepRow(k, step, rail, working.since)
				}
			}
		})
	})
}

type mobileWorkingDisplay struct {
	caption string
	// since anchors the loading indicator's phase to the run it stands for.
	since   time.Time
	elapsed *ui.Signal[string]
	retry   bool
}

func (a *app) workingDisplay(status conversationStatus) mobileWorkingDisplay {
	c := ui.Current()
	display := mobileWorkingDisplay{caption: status.Phase, since: status.Since, retry: status.Retrying}
	if display.caption == "" || display.retry || status.Since.IsZero() {
		return display
	}
	elapsed := func() string {
		milliseconds := max(0, c.Now().Sub(status.Since).Milliseconds(), status.activeRun.DurationMS)
		return i18n.Duration(a.language, milliseconds)
	}
	display.elapsed = ui.NewSignal(elapsed())
	var tick func()
	var cancel func()
	tick = func() {
		display.elapsed.Set(elapsed())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return display
}

func (a *app) thinkingDisplay() string {
	if a.link == nil {
		return "hidden"
	}
	a.link.mu.Lock()
	defer a.link.mu.Unlock()
	return a.link.mirror.state.Settings.Appearance.ThinkingDisplay
}
