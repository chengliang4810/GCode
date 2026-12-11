package main

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type loopbackPreviewPanel struct {
	open      *ui.Signal[bool]
	owner     *link
	sessionID string
	url       string
	loading   *ui.Signal[bool]
	problem   string
	text      string
	cancel    context.CancelFunc
}

func (a *app) openLoopbackPreview(raw string) {
	if previous := a.loopback.Peek(); previous != nil {
		previous.cancel()
	}
	owner := a.link
	owner.mu.Lock()
	client, parent := owner.client, owner.conn
	owner.mu.Unlock()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	panel := &loopbackPreviewPanel{open: ui.NewSignal(true), owner: owner, sessionID: a.openSession, url: raw, loading: ui.NewSignal(client != nil), cancel: cancel}
	if client == nil {
		cancel()
		panel.problem = a.t("Not connected to a host.")
		a.loopback.Set(panel)
		return
	}
	a.loopback.Set(panel)
	read := func() {
		defer cancel()
		result, err := client.PreviewLoopback(ctx, raw)
		a.update(func() {
			if a.loopback.Peek() != panel || !panel.open.Get() || !a.ownsLoopbackPreview(panel) {
				return
			}
			defer panel.loading.Set(false)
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
	ui.DynamicOn(a.loopback.Get, func(panel *loopbackPreviewPanel) {
		if panel == nil {
			return
		}
		if !a.ownsLoopbackPreview(panel) {
			panel.cancel()
			a.loopback.Set(nil)
			return
		}
		ui.Watch(panel.open.Get, func(open, _ bool) {
			if !open && a.loopback.Peek() == panel {
				panel.cancel()
				a.loopback.Set(nil)
			}
		})
		a.showLoopbackPreview(k, panel)
	})
}

func (a *app) showLoopbackPreview(k tokens, panel *loopbackPreviewPanel) {
	title := a.t("Page preview")
	phoneBottomSheet(k, panel.open, title, func() {
		phoneBar(k, barOptions{Title: title, Trailing: func() {
			// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
			barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() { panel.open.Set(false) }})
		}})
		filePathHeading(k, panel.url)
		ui.DynamicOn(panel.loading.Get, func(loading bool) {
			switch {
			case loading:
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
	})
}
