package desktop

import (
	"math"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"

	"github.com/egoist/mygo/ui"
)

func (a *App) teamWorkspaceMessages(c *ui.Context, run contracts.TeamRun, draft *teamWorkspaceDraft) {
	messages := run.Messages
	scroll := &draft.messageScroll
	if len(messages) > 0 {
		last := messages[len(messages)-1].ID
		if draft.lastMessageID != last && (draft.lastMessageID == "" || scroll.Y >= scroll.MaxY-2) {
			scroll.Y = math.MaxFloat32
		}
		draft.lastMessageID = last
	}
	language := a.state.Settings.General.Language
	location := a.now().Location()
	ui.Scroll(c.Key("team-messages-section:" + run.ID)).FillWidth().Grow(1).MinHeight(0).
		TrackScroll(scroll).Padding(16).Gap(14).Children(func() {
		if len(messages) == 0 {
			ui.Text(c, tr(c, "No team messages yet")).TextColor(a.palette.Muted)
		}
		for start := 0; start < len(messages); {
			first := messages[start]
			at := first.At.In(location)
			if !at.IsZero() && (start == 0 || !sameTeamChatDay(messages[start-1].At.In(location), at)) {
				a.teamChatDate(c.Key("team-date:"+first.ID), language, at)
			}
			end := start + 1
			for end < len(messages) && teamChatContinues(first, messages[end], location) {
				end++
			}
			a.teamChatGroup(c, run, messages[start:end], at)
			start = end
		}
	})
}

func sameTeamChatDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

func teamChatContinues(first, next contracts.TeamMessage, location *time.Location) bool {
	elapsed := next.At.Sub(first.At)
	return first.From == next.From && first.To == next.To &&
		elapsed >= 0 && elapsed <= 5*time.Minute &&
		sameTeamChatDay(first.At.In(location), next.At.In(location))
}

func (a *App) teamChatDate(c *ui.Context, language string, at time.Time) {
	layout := "Jan 2"
	if at.Year() != a.now().Year() {
		layout = "Jan 2, 2006"
	}
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(a.palette.Border)
		ui.Text(c, i18n.Date(language, at, layout)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
		ui.Box(c).Grow(1).Height(1).Background(a.palette.Border)
	})
}

func (a *App) teamChatGroup(c *ui.Context, run contracts.TeamRun, messages []contracts.TeamMessage, at time.Time) {
	first := messages[0]
	own := first.From == "user"
	from := a.teamParticipantName(run, first.From)
	align := ui.Start
	if own {
		align = ui.End
	}
	ui.Row(c.Key("team-message-group:" + first.ID)).FillWidth().Gap(8).Justify(align).AlignItems(ui.Start).Children(func() {
		if !own {
			controlInitialAvatar(c, from)
		}
		ui.Column(c).MinWidth(0).MaxWidthPercent(82).Gap(4).AlignItems(align).Children(func() {
			metadata := func() {
				ui.Row(c).MaxWidthPercent(100).Wrap().Gap(6).Justify(align).Children(func() {
					if !own {
						ui.Text(c, from).MaxWidthPercent(100).Wrap().FontWeight(600).FontSize(design.TextSize(c, design.TextCaption))
					}
					to := a.teamParticipantName(run, first.To)
					if to != "" && first.To != "*" {
						if first.To == "user" {
							to = tr(c, "Only to you")
						} else {
							to = "→ " + to
						}
						ui.Text(c, to).MaxWidthPercent(100).Wrap().FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
					}
					if !at.IsZero() {
						ui.Text(c, at.Format("15:04")).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
					}
				})
			}
			if !own {
				metadata()
			}
			for _, message := range messages {
				controlTeamMessageBubble(c.Key("team-message:"+message.ID), own, message.Text)
			}
			if own {
				metadata()
			}
		})
	})
}

func (a *App) teamWorkspaceCommand(c *ui.Context, run contracts.TeamRun, draft *teamWorkspaceDraft) {
	if !teamCanMutate(run) {
		return
	}
	ui.Box(c.Key("team-command-section:"+run.ID)).FillWidth().Shrink(0).Padding(0, 16, 12, 16).Children(func() {
		controlTeamComposer(c).Children(func() {
			recipient := a.teamParticipantName(run, draft.directTo)
			if recipient == "" {
				recipient = tr(c, "All members")
			}
			ui.Row(c).FillWidth().Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr(c, "Send to")).TextColor(a.palette.Muted).SingleLine()
				controlTeamRecipient(c.Key("team-direct-to"), recipient).MaxWidthPercent(72).MinWidth(0).PopoverMenuButton(func(menu *ui.Menu) {
					if menu.Item(tr(c, "All members")).Checked(draft.directTo == "").Chosen() {
						draft.directTo = ""
					}
					if menu.Item(tr(c, "Team lead")).Checked(draft.directTo == "lead").Chosen() {
						draft.directTo = "lead"
					}
					for _, member := range run.Members {
						if menu.Item(member.Name).ID(member.ID).Checked(draft.directTo == member.ID).Chosen() {
							draft.directTo = member.ID
						}
					}
				})
			})
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(a.palette.Border)
			ui.Row(c).FillWidth().Gap(8).Padding(0, 8, 6, 0).AlignItems(ui.Center).Children(func() {
				designsystem.ComposerTextArea(c.Key("team-direct-message"), &draft.messageDraft).Grow(1).MinWidth(0).
					Label(tr(c, "Write a message")).Placeholder(tr(c, "Write a message")).Height(48)
				controlIconButtonVariant(c.Key("team-direct-send"), tr(c, "Send"), designsystem.ButtonPrimary).
					Disabled(strings.TrimSpace(draft.messageDraft) == "").OnClick(func() { a.sendTeamMessage(run, draft) }).
					Children(func() { icon(c, "queue-send", design.Controls().IconSize) })
			})
		})
	})
}
