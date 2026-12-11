package desktop

import (
	"context"
	"path"

	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/linktarget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// A mounted image keeps the small preview, while the full image is loaded by
// the attachment viewer only when opened. Never fetch web URLs from message text.
type transcriptImagePreview struct {
	ref      string
	thumb    media
	finished bool
}

func (a *App) transcriptImageBlock(sessionID string, document *parser.Document, index int) bool {
	if document.Block(index).Kind != parser.Paragraph {
		return false
	}
	inlines := document.Inlines(index)
	hasImage := false
	for i := 0; i < len(inlines); i = inlines[i].Next {
		switch in := inlines[i]; in.Kind {
		case parser.Image:
			hasImage = true
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(in.Text) != "" {
				return false
			}
		default:
			return false
		}
	}
	if !hasImage {
		return false
	}
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
		for i := 0; i < len(inlines); i = inlines[i].Next {
			in := inlines[i]
			if in.Kind == parser.Image {
				label := parser.PlainText(inlines[i+1 : in.Next])
				// TODO(mygo 1.0): transcriptImage no longer takes a context: give the key to the element it makes with .Key
				a.transcriptImage(sessionID, in, label)
			}
		}
	})
	return true
}

func (a *App) transcriptImage(sessionID string, in parser.Inline, label string) {
	target, err := linktarget.Parse(in.Dest)
	if label == "" {
		label = tr("Open image")
		if err == nil && target.Kind == linktarget.File {
			label = path.Base(target.Path)
		}
	}
	if in.Pending {
		ui.Text(label).Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	root, _ := a.workspace.LinkRoot(sessionID)
	file := ""
	if err == nil {
		file = transcriptImagePath(target, root)
	}
	slot := ui.Column().Style(s.Align(s.Start), s.MinWidth(0))
	preview := ui.NewSignal[*transcriptImagePreview](nil)
	if file != "" && !a.closed {
		c := ui.Current()
		var cancel func()
		var start func()
		start = func() {
			if a.closed {
				return
			}
			if a.transcriptImageLoads >= 4 {
				cancel = c.After(80*time.Millisecond, start)
				return
			}
			a.loadTranscriptImage(contracts.LinkedFileRequest{SessionID: sessionID, Path: file}, preview)
		}
		cancel = c.After(time.Millisecond, start)
		ui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
	}
	slot.Children(func() {
		ui.Dynamic(func() {
			switch image := preview.Get(); {
			case image != nil && image.ref != "":
				w, h := image.thumb.size()
				imageThumbnail(image.thumb, w, h, tr("Open ")+label, func() { a.openImage(image.ref) })
			case file != "" && (image == nil || !image.finished):
				ui.Text(tr("Loading file…")).Style(s.TextColor(s.Palette.TextMuted))
			default:
				textButton(label).Label(label).Tooltip(tr("Preview unavailable")).OnClick(func() {
					a.openTranscriptLink(sessionID, in.Dest)
				})
			}
		})
	})
}

func transcriptImagePath(target linktarget.Target, root string) string {
	if target.Kind != linktarget.File || target.Line != 0 || root == "" {
		return ""
	}
	switch strings.ToLower(path.Ext(target.Path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
	default:
		return ""
	}
	// Send the relative path, even for a Markdown absolute path. The core
	// uses a rooted open for relative reads, including its symlink checks.
	_, relative, inside, err := linktarget.ResolveFile(target.Path, root)
	if err != nil || !inside {
		return ""
	}
	return relative
}

func (a *App) loadTranscriptImage(request contracts.LinkedFileRequest, preview *ui.Signal[*transcriptImagePreview]) {
	files, fileOK := a.service.(contracts.LinkedFileService)
	resources, resourceOK := a.service.(contracts.ResourceService)
	if !fileOK || !resourceOK {
		preview.Set(&transcriptImagePreview{finished: true})
		return
	}
	a.transcriptImageLoads++
	ctx := a.ctx
	a.backgroundTask(func() func() {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		result := readTranscriptImage(ctx, files, resources, request)
		return func() {
			a.transcriptImageLoads--
			preview.Set(&result)
		}
	})
}

func readTranscriptImage(ctx context.Context, files contracts.LinkedFileService, resources contracts.ResourceService, request contracts.LinkedFileRequest) transcriptImagePreview {
	preview := transcriptImagePreview{finished: true}
	result, err := files.ReadLinkedFile(ctx, request)
	if err != nil || result.File.Kind != "image" || result.File.AssetRef == "" {
		return preview
	}
	data, err := resources.ReadResource(ctx, result.File.AssetRef)
	if err != nil {
		return preview
	}
	if strings.EqualFold(path.Ext(result.File.Name), ".svg") {
		preview.thumb.svg, _ = ui.ParseSVG(data)
	} else {
		preview.thumb.bitmap, _ = ui.DecodeBitmapScaled(data, 540)
	}
	if preview.thumb.source() != nil {
		preview.ref = result.File.AssetRef
	}
	return preview
}
