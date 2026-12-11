package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
)

type replySourcePanel struct {
	open      bool
	owner     *link
	sessionID string
	messageID string
	text      string
	copy      replyCopyState
}

func (a *app) replyFooter(k tokens, row transcriptRow, copyState *replyCopyState) {
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
		ui.Row().Style(s.NoShrink(true)).Children(func() {
			// TODO(mygo 1.0): replyFooterIcon no longer takes a context: give the key to the element it makes with .Key
			replyFooterIcon(k, "copy", a.t("Copy message"), func() {
				copyState.write(row.Text)
			})
			// TODO(mygo 1.0): replyFooterIcon no longer takes a context: give the key to the element it makes with .Key
			replyFooterIcon(k, "document", a.t("Select text"), func() {
				a.replySource = replySourcePanel{
					open: true, owner: a.link, sessionID: a.openSession, messageID: row.ID, text: row.Text,
				}
				a.repaint()
			})
		})
		if row.DurationMS > 0 {
			reading := i18n.Duration(a.language, row.DurationMS)
			replyDuration(k, a.t("Time taken")+" "+reading, reading)
		}
		if speed, known := row.Totals.TokensPerSecond(); known {
			replyReading(k, a.t("%s Token/s", strings.TrimSuffix(fmt.Sprintf("%.1f", speed), ".0")))
		}
		count, known := row.tokenUsage()
		if known {
			replyReading(k, a.t("%s Token", i18n.CompactTokens(count)))
		}
	})
}

func (a *app) replySourceSheet(k tokens) {
	c := ui.Current()
	panel := &a.replySource
	if panel.owner != a.link || panel.sessionID != a.openSession || a.screen != screenTranscript {
		*panel = replySourcePanel{}
	}
	title := a.t("Select text")
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
	safeTop, _, safeBottom, _ := c.SafeArea()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep panel.open in a *ui.Signal and pass it
	ui.DialogBase(&panel.open, func(backdrop, dialog ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, 0.33))
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		dialog.Label(title).Absolute().Left(k.GapMid).Right(k.GapMid).
			Bottom(safeBottom + k.GapMid).Height(max(0, height-safeTop-safeBottom-2*k.GapMid)).
			Background(k.Card).Radius(k.ComposerHeight / 2).Clip()
		header := k
		header.Page = k.Card
		phoneBar(header, barOptions{Title: title, Trailing: func() {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "close", a.t("Close"), false, func() { panel.open = false })
		}})
		ui.ScrollView().Key(panel.messageID).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			replySourceText(k, panel.text)
		})
		// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
			a.replyCopyFeedback(k, &panel.copy, false)
			// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
			actionButton(k, actionOptions{
				Label: a.t("Copy all"), OnClick: func() { panel.copy.write(panel.text) },
			}).Style(s.Width(s.Fill))
		})
	}).Key("reply-source-dialog")

	if !panel.open && panel.owner != nil {
		*panel = replySourcePanel{}
	}
}
