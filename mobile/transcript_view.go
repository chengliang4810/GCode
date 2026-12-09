package main

import (
	"strings"
	"time"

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

func (a *app) drawTranscriptRow(c *ui.Context, k tokens, row transcriptRow, pos transcriptPosition, streamingText string, working mobileWorkingDisplay, revealGroup func()) {
	key := row.ID
	if pos.block >= 0 {
		key = row.Layout[pos.block].ID
	}
	wrapper := ui.Column(c.Key(key)).FillWidth().Gap(k.GapSmall)
	author := a.t(authorLabel(row.Role))
	wrapper.Role(ui.RoleGroup).Label(author)
	copied := ui.Local(wrapper, "copied", func() replyCopyState { return replyCopyState{} })
	wrapper.Children(func() {
		mine := row.Role == "user"
		if row.Role != "user" && row.Role != "assistant" && pos.block <= 0 {
			ui.Text(c, author).FontSize(k.Caption).TextColor(k.Muted)
		}
		body := func(text string, partial bool) {
			var content ui.Element
			if mine {
				content = messageBubble(c.Key("body"), k, text)
			} else {
				content = assistantMessage(c.Key("body"), k, text, partial, a.openLoopbackPreview, a.openTranscriptHostFile, a.transcriptImageLoader())
			}
			messageCopyMenu(c, k, content, author+" "+a.t("Message"), a.t("Copy message"),
				&copied.open, func() { copied.write(c, row.Text) })
		}
		if pos.block < 0 {
			if row.Text != "" {
				body(row.Text, false)
			}
			for _, item := range row.Layout {
				if item.Block != nil && item.Block.Kind != "text" {
					a.standaloneTranscriptBlock(c, k, *item.Block)
				}
			}
		} else {
			item := row.Layout[pos.block]
			switch {
			case len(item.Activity) > 0:
				a.transcriptActivity(c, k, row.Message, item, working, revealGroup)
			case item.Block.Kind == "text":
				body(item.Block.Text, row.Streaming && item.Block.ID == streamingText)
			default:
				a.standaloneTranscriptBlock(c, k, *item.Block)
			}
		}
		if pos.last {
			for _, prompt := range row.Prompts {
				a.stepRow(c, k, prompt, stepStandalone)
			}
			if row.hasReplyFooter() {
				a.replyFooter(c, k, row, copied)
			}
		}
		a.replyCopyFeedback(c, k, copied, mine)
	})
}

func (a *app) standaloneTranscriptBlock(c *ui.Context, k tokens, block contracts.Block) {
	if item := block.Attachment; item != nil && item.AssetRef != "" && strings.HasPrefix(item.MIME, "image/") {
		cardRow(c.Key("preview-attachment:"+block.ID), k, cardRowOptions{
			Label: item.Name, Glyph: icon("image"), Chevron: true,
			OnClick: func() { a.openTranscriptAttachment(*item) },
		})
		return
	}
	if step, ok := transcript.RowOf(block, false); ok {
		a.stepRow(c, k, step, stepStandalone)
	}
}

type transcriptActivityFold struct {
	open, openedLive bool
}

func (a *app) transcriptActivity(c *ui.Context, k tokens, message contracts.Message, row transcript.LayoutRow, working mobileWorkingDisplay, revealGroup func()) {
	root := ui.Column(c.Key("activity")).FillWidth()
	groupBounds := ui.Local(root, "group-bounds", func() ui.Handle { return ui.Handle{} })
	headerBounds := ui.Local(root, "header-bounds", func() ui.Handle { return ui.Handle{} })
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
		parts := ui.CollapsibleBase(c.Key("fold"), &fold.open)
		trigger := parts.Trigger.FillWidth().MinHeight(k.TapTarget).Justify(ui.Start).Gap(k.GapSmall).
			AlignItems(ui.Center).Label(spoken).Sticky().Top(0).Background(k.ConversationPage).Bind(headerBounds)
		trigger.OnClick(func() {
			fold.openedLive = fold.open && live
			if !fold.open && headerBounds.Bounds(c).Y > groupBounds.Bounds(c).Y {
				revealGroup()
			}
		})
		if trigger.Pressed() {
			trigger.Background(k.Hit)
		}
		trigger.Children(func() {
			if working.caption != "" {
				drawWorkingContent(c, k, working, true)
			} else {
				ui.Text(c, title).FontSize(k.Body).TextColor(k.Muted).FontFeatures("tnum").MinWidth(0).Shrink(1).SingleLine()
			}
			arrow := "›"
			if fold.open {
				arrow = "⌄"
			}
			ui.Text(c, arrow).FontSize(k.Body).TextColor(k.Muted).Shrink(0).AccessHidden(true)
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
					a.stepRow(c, k, step, rail)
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

func (a *app) workingDisplay(c *ui.Context, status conversationStatus) mobileWorkingDisplay {
	display := mobileWorkingDisplay{caption: status.Phase, retry: status.Retrying}
	if display.caption == "" || display.retry || status.Since.IsZero() {
		return display
	}
	c.After(time.Second)
	milliseconds := max(0, c.Now().Sub(status.Since).Milliseconds(), status.activeRun.DurationMS)
	display.elapsed = i18n.Duration(a.language, milliseconds)
	return display
}
