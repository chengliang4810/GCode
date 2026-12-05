package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type loopbackPreviewPanel struct {
	open      bool
	owner     *link
	sessionID string
	url       string
	loading   bool
	problem   string
	text      string
	cancel    context.CancelFunc
}

func (a *app) openLoopbackPreview(raw string) {
	if a.loopback != nil {
		a.loopback.cancel()
	}
	owner := a.link
	owner.mu.Lock()
	client, parent := owner.client, owner.conn
	owner.mu.Unlock()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	panel := &loopbackPreviewPanel{open: true, owner: owner, sessionID: a.openSession, url: raw, loading: client != nil, cancel: cancel}
	a.loopback = panel
	a.repaint()
	if client == nil {
		cancel()
		panel.problem = a.t("Not connected to a host.")
		return
	}
	read := func() {
		defer cancel()
		result, err := client.PreviewLoopback(ctx, raw)
		a.update(func() {
			if a.loopback != panel || !panel.open || !a.ownsLoopbackPreview(panel) {
				return
			}
			panel.loading = false
			if err != nil {
				panel.problem = a.t("The host could not preview this page. Check that the port is enabled on the host.")
				return
			}
			panel.text = result.Text
		})
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}

func (a *app) ownsLoopbackPreview(panel *loopbackPreviewPanel) bool {
	return a.screen == screenTranscript && !a.drafting && panel.owner == a.link && panel.sessionID == a.openSession
}

func (a *app) loopbackPreviewSheet(c *ui.Context, k tokens) {
	panel := a.loopback
	if panel == nil {
		return
	}
	if !a.ownsLoopbackPreview(panel) {
		panel.cancel()
		a.loopback = nil
		return
	}
	title := a.t("Page preview")
	phoneBottomSheet(c.Key("loopback-preview"), k, &panel.open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Trailing: func() {
			barEntry(c.Key("loopback-preview-done"), k, barEntryOptions{Label: a.t("Done"), OnClick: func() { panel.open = false }})
		}})
		filePathHeading(c, k, panel.url)
		switch {
		case panel.loading:
			emptyState(c, k, emptyOptions{Heading: a.t("Loading page…")})
		case panel.problem != "":
			emptyState(c, k, emptyOptions{Heading: panel.problem})
		case panel.text == "":
			emptyState(c, k, emptyOptions{Heading: a.t("This page has no text to preview.")})
		default:
			ui.Scroll(c.Key("loopback-preview-content")).Fill().Children(func() {
				replySourceText(c, k, panel.text)
			})
		}
	})
	if !panel.open {
		panel.cancel()
		a.loopback = nil
	}
}
