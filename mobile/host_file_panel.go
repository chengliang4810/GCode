package main

import (
	"bytes"
	"context"
	"image"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type hostFilePanel struct {
	owner         *link
	session, file string
	open, loading bool
	problem       string
	version       hostFileVersion
	picture       ui.ImageSource
	cancel        context.CancelFunc
}

func (a *app) openTranscriptHostFile(file string) {
	if a.hostFile != nil {
		a.hostFile.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	panel := &hostFilePanel{owner: a.link, session: a.openSession, file: file, open: true, loading: true, cancel: cancel}
	a.hostFile = panel
	session, ok := panel.owner.session(panel.session)
	if !ok || session.ProjectID == "" {
		panel.loading = false
		panel.problem = a.t("The host could not preview the file.")
		cancel()
		a.repaint()
		return
	}
	host := a.deviceAddress
	if binding, ok := a.bindings.get(host); ok && binding.ID != "" {
		host = binding.ID
	}
	a.repaint()
	read := func() {
		defer cancel()
		var cachePath string
		if dir, err := appPath(userDataPath); err == nil && host != "" {
			cachePath = hostFileCachePath(filepath.Join(dir, "host-files"), host, session.ID, file)
		}
		version, err := panel.owner.cachedProjectFile(ctx, cachePath, contracts.ProjectPathRequest{ProjectID: session.ProjectID, Path: file})
		var picture ui.ImageSource
		if err == nil && strings.HasPrefix(http.DetectContentType(version.Body), "image/") {
			cfg, _, decodeErr := image.DecodeConfig(bytes.NewReader(version.Body))
			if decodeErr == nil && cfg.Width > 0 && cfg.Height > 0 && int64(cfg.Width)*int64(cfg.Height) <= 16_000_000 {
				picture, _ = ui.DecodeImage(version.Body)
			}
		}
		a.update(func() {
			if a.hostFile != panel || !panel.open || a.link != panel.owner || a.openSession != panel.session {
				return
			}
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

func (a *app) hostFileSheet(c *ui.Context, k tokens) {
	p := a.hostFile
	if p == nil {
		return
	}
	if a.screen != screenTranscript || a.link != p.owner || a.openSession != p.session || !p.open {
		p.cancel()
		a.hostFile = nil
		return
	}
	name := path.Base(strings.ReplaceAll(p.file, "\\", "/"))
	phoneBottomSheet(c.Key("host-file"), k, &p.open, name, func() {
		phoneBar(c, k, barOptions{Title: name, Trailing: func() {
			barEntry(c.Key("host-file-done"), k, barEntryOptions{Label: a.t("Done"), OnClick: func() { p.open = false }})
		}})
		switch {
		case p.loading:
			emptyState(c, k, emptyOptions{Heading: a.t("Loading file…")})
		case p.problem != "":
			emptyState(c, k, emptyOptions{Heading: p.problem})
		default:
			cardRow(c.Key("save-host-file"), k, cardRowOptions{Label: a.t("Download"), OnClick: func() {
				go a.saveHostFile(p, name)
			}})
			body := p.version.Body
			if p.picture != nil {
				ui.Image(c.Key("host-file-picture"), p.picture).FillWidth().Grow(1).MinHeight(0)
			} else if len(body) <= 128<<10 && utf8.Valid(body) && strings.HasPrefix(http.DetectContentType(body), "text/plain") {
				ui.Scroll(c.Key("host-file-text")).Fill().Children(func() { replySourceText(c, k, string(body)) })
			}
		}
	})
}

func (a *app) saveHostFile(p *hostFilePanel, name string) {
	f, err := os.CreateTemp("", "gcode-host-file-*")
	if err == nil {
		defer os.Remove(f.Name())
		_, err = f.Write(p.version.Body)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			_, err = mygo.Dialog.SaveCopy(f.Name(), name)
		}
	}
	if err != nil {
		a.update(func() {
			if a.hostFile == p {
				p.problem = a.describe(err)
			}
		})
	}
}
