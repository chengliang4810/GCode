package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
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

func (a *app) loopbackPreviewSheet(k tokens) {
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
	// TODO(mygo 1.0): phoneBottomSheet no longer takes a context: give the key to the element it makes with .Key
	phoneBottomSheet(k, &panel.open, title, func() {
		phoneBar(k, barOptions{Title: title, Trailing: func() {
			// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
			barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() { panel.open = false }})
		}})
		filePathHeading(k, panel.url)
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case panel.loading:
			emptyState(k, emptyOptions{Heading: a.t("Loading page…")})
		case panel.problem != "":
			emptyState(k, emptyOptions{Heading: panel.problem})
		case panel.text == "":
			emptyState(k, emptyOptions{Heading: a.t("This page has no text to preview.")})
		default:
			ui.ScrollView().Key("loopback-preview-content").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				replySourceText(k, panel.text)
			})
		}
	})
	if !panel.open {
		panel.cancel()
		a.loopback = nil
	}
}
