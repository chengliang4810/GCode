package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
)

type replySourcePanel struct {
	owner     *link
	sessionID string
	messageID string
	text      string
	copy      replyCopyState
}

func (a *app) replyFooter(k tokens, row transcriptRow, copyState *replyCopyState) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
		ui.Row().Style(s.NoShrink(true)).Children(func() {
			replyFooterIcon(k, "copy", a.t("Copy message"), func() {
				copyState.write(row.Text)
			})
			replyFooterIcon(k, "document", a.t("Select text"), func() {
				a.replySource = replySourcePanel{
					owner: a.link, sessionID: a.openSession, messageID: row.ID, text: row.Text,
				}
				a.replySourceOpen.Set(true)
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
	ui.Watch(a.replySourceOpen.Get, func(open, _ bool) {
		if !open {
			*panel = replySourcePanel{}
		}
	})
	title := a.t("Select text")
	ui.DialogBase(a.replySourceOpen, func(backdrop, dialog ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.33)))
		dialog.Label(title).Style(s.Position(s.Absolute), s.Left(k.GapMid), s.Right(k.GapMid),
			s.Bottom(func() float32 { return c.SafeArea().Get().Bottom + k.GapMid }),
			s.Height(func() float32 {
				safe := c.SafeArea().Get()
				return max(0, c.Size().Get().Height-safe.Top-safe.Bottom-2*k.GapMid)
			}), s.Background(k.Card), s.Radius(k.ComposerHeight/2), s.Overflow(s.Clip))
		header := k
		header.Page = k.Card
		phoneBar(header, barOptions{Title: title, Trailing: func() {
			barIcon(k, "close", a.t("Close"), false, func() { a.replySourceOpen.Set(false) })
		}})
		ui.ScrollView().Key(panel.messageID).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			replySourceText(k, panel.text)
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
			a.replyCopyFeedback(k, &panel.copy, false)
			actionButton(k, actionOptions{
				Label: a.t("Copy all"), OnClick: func() { panel.copy.write(panel.text) },
			}).Style(s.Width(s.Fill))
		})
	})
}
