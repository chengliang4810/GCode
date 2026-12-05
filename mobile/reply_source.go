package main

import (
	"fmt"
	"strings"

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

func (a *app) replyFooter(c *ui.Context, k tokens, row transcriptRow, copyState *replyCopyState) {
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(k.GapSmall).Children(func() {
		ui.Row(c).Shrink(0).Children(func() {
			replyFooterIcon(c.Key("copy-reply"), k, "copy", a.t("Copy message"), func() {
				copyState.write(c, row.Text)
			})
			replyFooterIcon(c.Key("select-reply"), k, "document", a.t("Select text"), func() {
				a.replySource = replySourcePanel{
					open: true, owner: a.link, sessionID: a.openSession, messageID: row.ID, text: row.Text,
				}
				a.repaint()
			})
		})
		if row.DurationMS > 0 {
			reading := i18n.Duration(a.language, row.DurationMS)
			replyDuration(c, k, a.t("Time taken")+" "+reading, reading)
		}
		if speed, known := row.Totals.TokensPerSecond(); known {
			replyReading(c, k, a.t("%s Token/s", strings.TrimSuffix(fmt.Sprintf("%.1f", speed), ".0")))
		}
		count, known := row.tokenUsage()
		if known {
			replyReading(c, k, a.t("%s Token", i18n.CompactTokens(count)))
		}
	})
}

func (a *app) replySourceSheet(c *ui.Context, k tokens) {
	panel := &a.replySource
	if panel.owner != a.link || panel.sessionID != a.openSession || a.screen != screenTranscript {
		*panel = replySourcePanel{}
	}
	title := a.t("Select text")
	_, height := c.Size()
	safeTop, _, safeBottom, _ := c.SafeArea()
	ui.DialogBase(c.Key("reply-source-dialog"), &panel.open, func(backdrop, dialog ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.33))
		dialog.Label(title).Absolute().Left(k.GapMid).Right(k.GapMid).
			Bottom(safeBottom + k.GapMid).Height(max(0, height-safeTop-safeBottom-2*k.GapMid)).
			Background(k.Card).Radius(k.ComposerHeight / 2).Clip()
		header := k
		header.Page = k.Card
		phoneBar(c, header, barOptions{Title: title, Trailing: func() {
			barIcon(c.Key("close-reply-source"), k, "close", a.t("Close"), false, func() { panel.open = false })
		}})
		ui.Scroll(c.Key(panel.messageID)).Fill().Children(func() {
			replySourceText(c, k, panel.text)
		})
		ui.Column(c).FillWidth().Padding(k.PagePadding).Gap(k.GapSmall).Children(func() {
			a.replyCopyFeedback(c, k, &panel.copy, false)
			actionButton(c.Key("copy-reply-source"), k, actionOptions{
				Label: a.t("Copy all"), OnClick: func() { panel.copy.write(c, panel.text) },
			}).FillWidth()
		})
	})
	if !panel.open && panel.owner != nil {
		*panel = replySourcePanel{}
	}
}
