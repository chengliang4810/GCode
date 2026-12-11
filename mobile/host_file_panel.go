package main

import (
	"bytes"
	"context"
	"image"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"
)

type hostFilePanel struct {
	owner         *link
	session, file string
	open          *ui.Signal[bool]
	revision      *ui.Signal[uint64]
	loading       bool
	problem       string
	version       hostFileVersion
	picture       ui.ImageSource
	request       contracts.ProjectPathRequest
	downloading   bool
	downloadError string
	downloadStop  context.CancelFunc
	cancel        context.CancelFunc
}

func (a *app) beginHostFile(file string) (context.Context, *hostFilePanel) {
	if previous := a.hostFile.Peek(); previous != nil {
		previous.stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	panel := &hostFilePanel{owner: a.link, session: a.openSession, file: file, open: ui.NewSignal(true), revision: ui.NewSignal(uint64(0)), loading: true, cancel: cancel}
	a.hostFile.Set(panel)
	return ctx, panel
}

func (a *app) openTranscriptHostFile(file string) {
	ctx, panel := a.beginHostFile(file)
	session, ok := panel.owner.session(panel.session)
	if !ok || session.ProjectID == "" {
		defer panel.changed()
		panel.loading = false
		panel.problem = a.t("The host could not preview the file.")
		panel.cancel()
		a.repaint()
		return
	}
	requestPath := file
	for _, project := range panel.owner.fileProjects() {
		if project.ID == session.ProjectID {
			if _, relative, inside, err := linktarget.ResolveFile(file, project.Path); err == nil && inside {
				requestPath = relative
			}
			break
		}
	}
	panel.request = contracts.ProjectPathRequest{ProjectID: session.ProjectID, Path: requestPath}
	host := a.deviceAddress
	if binding, ok := a.bindings.get(host); ok && binding.ID != "" {
		host = binding.ID
	}
	a.repaint()
	read := func() {
		defer panel.cancel()
		var cachePath string
		if dir, err := appPath(userDataPath); err == nil && host != "" {
			cachePath = hostFileCachePath(filepath.Join(dir, "host-files"), host, session.ID, file)
		}
		version, err := panel.owner.cachedProjectFile(ctx, cachePath, contracts.ProjectPathRequest{ProjectID: session.ProjectID, Path: requestPath})
		var picture ui.ImageSource
		if err == nil && strings.HasPrefix(http.DetectContentType(version.Body), "image/") {
			picture = decodeHostFilePicture(version.Body)
		}
		a.update(func() {
			if a.hostFile.Peek() != panel || !panel.open.Get() || a.link != panel.owner || a.openSession != panel.session {
				return
			}
			defer panel.changed()
			panel.loading = false
			if err != nil {
				panel.problem = a.describe(err)
				return
			}
			panel.version = version
			panel.picture = picture
		})
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}

func decodeHostFilePicture(data []byte) ui.ImageSource {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16_000_000/cfg.Height {
		return nil
	}
	picture, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return picture
}

func (a *app) openTranscriptAttachment(item contracts.Attachment) {
	ctx, panel := a.beginHostFile(item.Name)
	a.repaint()
	read := func() {
		defer panel.cancel()
		panel.owner.mu.Lock()
		client := panel.owner.client
		panel.owner.mu.Unlock()
		var data []byte
		var err error
		if client != nil {
			data, err = client.ReadResource(ctx, item.AssetRef)
		}
		var picture ui.ImageSource
		if err == nil {
			picture = decodeHostFilePicture(data)
		}
		a.update(func() {
			if a.hostFile.Peek() != panel || !panel.open.Get() || a.link != panel.owner || a.openSession != panel.session {
				return
			}
			defer panel.changed()
			panel.loading = false
			if picture == nil {
				panel.problem = a.t("The host could not preview the file.")
				return
			}
			panel.version.Body = data
			panel.picture = picture
		})
	}
	if a.win == nil {
		read()
		return
	}
	go read()
}

func (p *hostFilePanel) changed() {
	p.revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (a *app) ownsHostFile(p *hostFilePanel) bool {
	return a.screen == screenTranscript && a.link == p.owner && a.openSession == p.session
}

func (a *app) hostFileSheet(k tokens) {
	ui.DynamicOn(a.hostFile.Get, func(p *hostFilePanel) {
		if p == nil || !a.ownsHostFile(p) {
			return
		}
		ui.Watch(p.open.Get, func(open, _ bool) {
			if !open && a.hostFile.Peek() == p {
				p.stop()
				a.hostFile.Set(nil)
			}
		})
		a.showHostFile(k, p)
	})
}

func (a *app) showHostFile(k tokens, p *hostFilePanel) {
	name := path.Base(strings.ReplaceAll(p.file, "\\", "/"))
	phoneBottomSheet(k, p.open, name, func() {
		phoneBar(k, barOptions{Title: name, Trailing: func() {
			// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
			barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() { p.open.Set(false) }})
		}})
		ui.DynamicOn(p.revision.Get, func(_ uint64) {
			if !p.loading && (p.request.ProjectID != "" || p.version.Body != nil) {
				label := a.t("Download")
				if p.downloading {
					label = a.t("Downloading…")
				}
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{Label: label, Disabled: p.downloading, OnClick: func() {
					a.saveHostFile(p, name)
				}})
			}
			if p.downloadError != "" {
				filePathHeading(k, p.downloadError)
			}
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case p.loading:
				emptyState(k, emptyOptions{Heading: a.t("Loading file…")})
			case p.problem != "":
				emptyState(k, emptyOptions{Heading: p.problem})
			default:
				body := p.version.Body
				if p.picture != nil {
					ui.Image(func() ui.ImageSource { return p.picture }).Key("host-file-picture").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
				} else if len(body) <= 128<<10 && utf8.Valid(body) && strings.HasPrefix(http.DetectContentType(body), "text/plain") {
					ui.ScrollView().Key("host-file-text").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { replySourceText(k, string(body)) })
				}
			}
		})
	})
}

func (p *hostFilePanel) stop() {
	p.cancel()
	if p.downloadStop != nil {
		p.downloadStop()
	}
}

func (a *app) saveHostFile(p *hostFilePanel, name string) {
	if p.downloading {
		return
	}
	ctx, cancel := fileRequestContext(0)
	p.downloading, p.downloadStop, p.downloadError = true, cancel, ""
	p.changed()
	request, body := p.request, p.version.Body
	a.repaint()
	go func() {
		defer cancel()
		err := saveMobileFile(ctx, name, func(dst io.Writer) error {
			if request.ProjectID != "" && body == nil {
				return p.owner.copyWorkspaceFile(ctx, request.ProjectID, "", request.Path, dst)
			}
			_, err := dst.Write(body)
			return err
		})
		a.update(func() {
			if a.hostFile.Peek() != p || !p.open.Get() || a.link != p.owner || a.openSession != p.session {
				return
			}
			defer p.changed()
			p.downloading, p.downloadStop = false, nil
			if err != nil {
				p.downloadError = a.describe(wrap(err, "The file could not be downloaded."))
			}
		})
	}()
}
