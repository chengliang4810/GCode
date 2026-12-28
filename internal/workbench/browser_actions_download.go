package workbench

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/storage"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BrowserSaves reserves in-flight destinations across the window's tabs and panes.
type BrowserSaves struct {
	mu    sync.Mutex
	paths map[string]bool
}

func (s *BrowserSaves) reserve(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	path = filepath.Clean(path)
	for prior := range s.paths {
		if sameHostPath(prior, path) {
			return false
		}
	}
	if s.paths == nil {
		s.paths = make(map[string]bool)
	}
	s.paths[path] = true
	return true
}

func (s *BrowserSaves) release(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.paths, filepath.Clean(path))
}

type browserDownload struct {
	path     string
	control  *mygo.DownloadControl
	off      func()
	progress *ui.Signal[string]
	done     *ui.Signal[bool]
}

func browserDownloadName(name string) string {
	name = strings.TrimSpace(name)
	if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\:") ||
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return "download"
	}
	return name
}

func (s *State) browserSavePath(b *browser, name, extension string) string {
	a, view := b.actionState(), b.view
	if a.picking || view == nil || s.win == nil || !s.localBrowserActive(b) || b.shared || b.mounted == 0 {
		return ""
	}
	a.picking = true
	defer func() { a.picking = false }()
	opts := mygo.SaveDialogOptions{Parent: s.win, Title: s.t("Save as file"), DefaultPath: name}
	if extension != "" {
		opts.Filters = []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}
	}
	path, err := mygo.Dialog.Save(opts)
	// The native picker pumps events. The tab can close or change owners meanwhile.
	if !s.localBrowserActive(b) || b.view != view || b.shared || b.mounted == 0 {
		return ""
	}
	if err != nil {
		s.win.Update(func() { s.reportLinkError(err) })
		return ""
	}
	if !filepath.IsAbs(path) {
		return ""
	}
	if s.BrowserSaves == nil {
		s.BrowserSaves = &BrowserSaves{}
	}
	if !s.BrowserSaves.reserve(path) {
		s.win.Update(func() { s.reportLinkError(errors.New(s.t("This file is already being saved."))) })
		return ""
	}
	return path
}

func (s *State) exportBrowserPage(b *browser, extension string) {
	view := b.view
	path := s.browserSavePath(b, "page."+extension, extension)
	if path == "" {
		return
	}
	a := b.actionState()
	d := &browserDownload{path: path, done: ui.NewSignal(false)}
	a.addDownload(d)
	go func() {
		defer s.BrowserSaves.release(path)
		var data []byte
		var err error
		if extension == "pdf" {
			data, err = view.Page().PrintToPDF(mygo.PDFOptions{PageSize: mygo.PageA4, Background: true})
		} else {
			data, err = view.CapturePage()
		}
		if err == nil {
			err = saveBrowserExport(path, data)
		}
		s.win.Update(func() {
			if s.closed.Load() || b.view != view || b.automated || b.remote {
				return
			}
			if err != nil {
				a.removeDownload(d)
				s.reportLinkError(err)
				return
			}
			d.done.Set(true)
		})
	}()
}

func saveBrowserExport(path string, data []byte) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	return storage.WriteBytesRoot(root, filepath.Base(path), data)
}

func (s *State) chooseBrowserDownload(b *browser, view *mygo.WebView, e *mygo.DownloadEvent) {
	// MyGo pre-fills Path even on Untrusted pages once a listener exists.
	e.Path = ""
	if !e.DefaultPrevented() && b.view == view && s.localBrowserActive(b) && !b.shared {
		e.Path = s.browserSavePath(b, browserDownloadName(e.SuggestedName), "")
	}
	if e.Path == "" {
		e.PreventDefault()
	}
}

func (s *State) bindBrowserDownloads(b *browser) {
	view := b.view
	if view == nil {
		return
	}
	page := view.Page()
	if !b.personalEnvironment() {
		// Untrusted pages deny downloads by default. Do not opt into a listener.
		return
	}
	a := b.actionState()
	active := make(map[string]*browserDownload)
	b.off = append(b.off, page.OnWillDownload(func(e *mygo.DownloadEvent) {
		s.chooseBrowserDownload(b, view, e)
		if e.DefaultPrevented() {
			return
		}
		path := e.Path
		d := &browserDownload{
			path: path, control: mygo.ControlDownload(e),
			progress: ui.NewSignal(""), done: ui.NewSignal(false),
		}
		active[path] = d
		d.off = d.control.OnProgress(func(received, total int64) {
			s.win.Update(func() {
				if b.view == view && active[path] == d {
					d.progress.Set(browserDownloadProgress(received, total))
				}
			})
		})
		s.win.Update(func() {
			if b.view == view && !s.closed.Load() {
				a.addDownload(d)
			}
		})
	}), page.OnDownloadDone(func(result *mygo.Download) {
		d := active[result.Path]
		if d == nil {
			return
		}
		delete(active, d.path)
		s.BrowserSaves.release(d.path)
		d.off()
		s.win.Update(func() {
			if b.view != view || s.closed.Load() {
				return
			}
			if result.Err != nil {
				a.removeDownload(d)
				if !errors.Is(result.Err, mygo.ErrDownloadCanceled) {
					s.reportLinkError(result.Err)
				}
				return
			}
			d.done.Set(true)
			d.control, d.off = nil, nil
		})
	}), func() {
		for _, d := range active {
			d.off()
			d.control.Cancel()
			s.BrowserSaves.release(d.path)
		}
		clear(active)
		a.downloads.Set(nil)
	})
}

func browserDownloadProgress(received, total int64) string {
	if total <= 0 {
		return fmt.Sprintf("%.1f KiB", float64(received)/1024)
	}
	return fmt.Sprintf("%d%%", min(100, int(float64(received)/float64(total)*100)))
}

func (a *browserActions) addDownload(d *browserDownload) {
	items := []*browserDownload{d}
	for _, prior := range a.downloads.Peek() {
		if !prior.done.Peek() || !sameHostPath(prior.path, d.path) {
			items = append(items, prior)
		}
	}
	a.downloads.Set(items)
}

func (a *browserActions) removeDownload(d *browserDownload) {
	a.downloads.Set(slices.DeleteFunc(slices.Clone(a.downloads.Peek()), func(item *browserDownload) bool { return item == d }))
}

func (s *State) browserDownloadRows(b *browser) {
	a := b.actionState()
	ui.Show(func() bool { return len(a.downloads.Get()) > 0 }, func() {
		ui.ScrollView().Key("browser-downloads:"+b.data.ID).Style(style.Width(style.Fill), style.MaxHeight(96)).Children(func() {
			ui.For(a.downloads.Get, func(d *browserDownload) *browserDownload { return d }, func(d *browserDownload) {
				ui.Row().Style(designsystem.RowExit(), style.Width(style.Fill), style.Padding(0, 8), style.Align(style.Center), style.Gap(4)).Children(func() {
					ui.Text(filepath.Base(d.path)).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).
						TruncateMiddle().Tooltip(d.path)
					ui.Show(d.done.Get, func() {
						size := design.Controls().IconSize
						ui.Box().Label(tr("File saved")).Children(func() { designsystem.SuccessMark(size, s.palette().Success) })
						browserActionButton(b, "reveal:"+d.path, "folder", "Show in folder").OnClick(func() {
							if s.localBrowserActive(b) {
								mygo.Shell.ShowItemInFolder(d.path)
							}
						})
						browserActionButton(b, "dismiss:"+d.path, "close", "Close").OnClick(func() { a.removeDownload(d) })
					}, func() {
						if d.control == nil {
							ui.Text(tr("Saving…"))
							return
						}
						designsystem.Counter(func() string {
							if progress := d.progress.Get(); progress != "" {
								return progress
							}
							return tr("Downloading…")
						})
						browserActionButton(b, "cancel:"+d.path, "close", "Cancel download").OnClick(d.control.Cancel)
					})
				})
			})
		})
	})
}
