package desktop

import (
	"math"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) teamWorkspaceMessages(run contracts.TeamRun, draft *teamWorkspaceDraft) {
	messages := run.Messages
	scroll := draft.messageScroll
	if len(messages) > 0 {
		last := messages[len(messages)-1].ID
		if draft.lastMessageID != last && (draft.lastMessageID == "" || scroll.Y() >= scroll.MaxY()-2) {
			scroll.ScrollTo(0, math.MaxFloat32)
		}
		draft.lastMessageID = last
	}
	language := a.state.Settings.General.Language
	location := a.now().Location()
	ui.ScrollView().Key("team-messages-section:"+run.ID).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(14)).TrackScroll(scroll).Children(func() {
		if len(messages) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No team messages yet")).Style(s.TextColor(a.palette.Muted))
		}
		for start := 0; start < len(messages); {
			first := messages[start]
			at := first.At.In(location)
			if !at.IsZero() && (start == 0 || !sameTeamChatDay(messages[start-1].At.In(location), at)) {
				// TODO(mygo 1.0): teamChatDate no longer takes a context: give the key to the element it makes with .Key
				a.teamChatDate(language, at)
			}
			end := start + 1
			for end < len(messages) && teamChatContinues(first, messages[end], location) {
				end++
			}
			a.teamChatGroup(run, messages[start:end], at)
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

func (a *App) teamChatDate(language string, at time.Time) {
	layout := "Jan 2"
	if at.Year() != a.now().Year() {
		layout = "Jan 2, 2006"
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(a.palette.Border))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(i18n.Date(language, at, layout)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(a.palette.Border))
	})
}

func (a *App) teamChatGroup(run contracts.TeamRun, messages []contracts.TeamMessage, at time.Time) {
	first := messages[0]
	own := first.From == "user"
	from := a.teamParticipantName(run, first.From)
	align := s.Start
	if own {
		align = s.End
	}
	ui.Row().Key("team-message-group:"+first.ID).Style(s.Width(s.Fill), s.Gap(8), s.Justify(align), s.Align(s.Start)).Children(func() {
		if !own {
			avatar := ""
			for _, member := range run.Members {
				if member.ID == first.From {
					avatar = member.Avatar
					break
				}
			}
			controlInitialAvatar(from, avatar)
		}
		ui.Column().Style(s.MinWidth(0), s.MaxWidth(s.Percent(82)), s.Gap(4), s.Align(align)).Children(func() {
			metadata := func() {
				ui.Row().Style(s.MaxWidth(s.Percent(100)), s.Wrap(true), s.Gap(6), s.Justify(align)).Children(func() {
					if !own {
						ui.Text(from).Style(s.MaxWidth(s.Percent(100)), s.FontWeight(600), s.FontSize(design.TextSize(design.TextCaption)))
					}
					to := a.teamParticipantName(run, first.To)
					if to != "" && first.To != "*" {
						if first.To == "user" {
							to = tr("Only to you")
						} else {
							to = "→ " + to
						}
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(to).Style(s.MaxWidth(s.Percent(100)), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					}
					if !at.IsZero() {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(at.Format("15:04")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					}
				})
			}
			if !own {
				metadata()
			}
			for _, message := range messages {
				// TODO(mygo 1.0): controlTeamMessageBubble no longer takes a context: give the key to the element it makes with .Key
				controlTeamMessageBubble(own, message.Text)
			}
			if own {
				metadata()
			}
		})
	})
}

func (a *App) teamWorkspaceCommand(run contracts.TeamRun, draft *teamWorkspaceDraft) {
	if !teamCanMutate(run) {
		return
	}
	ui.Box().Key("team-command-section:"+run.ID).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 16, 12, 16)).Children(func() {
		controlTeamComposer().Children(func() {
			recipient := func() string {
				label := a.teamParticipantName(run, draft.directTo.Get())
				if label == "" {
					return tr("All members")
				}
				return label
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 8), s.Gap(4), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Send to")).Style(s.TextColor(a.palette.Muted), s.SingleLine(true))
				// TODO(mygo 1.0): controlTeamRecipient no longer takes a context: give the key to the element it makes with .Key
				controlTeamRecipient(recipient).Style(s.MaxWidth(s.Percent(72)), s.MinWidth(0)).PopoverMenuButton(func(menu *ui.Menu) {
					// TODO(mygo 1.0): this handler changes draft.directTo, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					menu.Item(tr("All members")).Checked(draft.directTo.Peek() == "").OnClick(func() {
						draft.directTo.Set("")
					})
					menu.Item(tr("Team lead")).Checked(draft.directTo.Peek() == "lead").OnClick(func() {
						draft.directTo.Set("lead")
					})
					for _, member := range run.Members {
						menu.Item(member.Name).ID(member.ID).Checked(draft.directTo.Peek() == member.ID).OnClick(func() {
							draft.directTo.Set(member.ID)
						})
					}
				})
			})
			// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(a.palette.Border))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, 8, 6, 0), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				input := designsystem.ComposerTextAreaSignal(draft.messageDraft).Placeholder(tr("Write a message"))
				input.Element.Key("team-direct-message").Style(s.Grow(1), s.MinWidth(0), s.Height(48)).Label(tr("Write a message"))
				// TODO(mygo 1.0): controlIconButtonVariant no longer takes a context: give the key to the element it makes with .Key
				controlIconButtonVariant(tr("Send"), designsystem.ButtonPrimary).
					Disabled(func() bool { return strings.TrimSpace(draft.messageDraft.Get()) == "" }).OnClick(func() { a.sendTeamMessage(run, draft) }).
					Children(func() { icon("queue-send", design.Controls().IconSize) })
			})
		})
	})
}
