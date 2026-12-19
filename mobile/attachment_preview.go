package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// attachmentPreview is what the phone knows of an image attachment's
// picture: loading while the host sends it, picture once decoded, failed
// otherwise.
type attachmentPreview struct {
	loading bool
	picture ui.ImageSource
	failed  bool
}

// attachmentPicture returns the preview of ref, asking the host for it the
// first time. The answer is stored and hostRevision wakes the rows showing
// it, so a thumbnail appears where the placeholder was.
func (a *app) attachmentPicture(ref string) attachmentPreview {
	if ref == "" {
		return attachmentPreview{failed: true}
	}
	if preview, ok := a.attachmentPreviews[ref]; ok {
		return preview
	}
	if a.attachmentPreviews == nil {
		a.attachmentPreviews = map[string]attachmentPreview{}
	}
	a.attachmentPreviews[ref] = attachmentPreview{loading: true}
	if a.win == nil {
		picture := a.loadAttachmentPicture(ref)
		return a.storeAttachmentPicture(ref, picture)
	}
	go func() {
		picture := a.loadAttachmentPicture(ref)
		a.update(func() {
			a.storeAttachmentPicture(ref, picture)
			a.hostRevision.Update(func(revision uint64) uint64 { return revision + 1 })
			a.repaint()
		})
	}()
	return attachmentPreview{loading: true}
}

func (a *app) storeAttachmentPicture(ref string, picture ui.ImageSource) attachmentPreview {
	preview := attachmentPreview{picture: picture, failed: picture == nil}
	a.attachmentPreviews[ref] = preview
	return preview
}

func (a *app) loadAttachmentPicture(ref string) ui.ImageSource {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	owner := a.link
	owner.mu.Lock()
	client := owner.client
	owner.mu.Unlock()
	if client == nil {
		return nil
	}
	data, err := client.ReadResource(ctx, ref)
	if err != nil {
		return nil
	}
	return decodeHostFilePicture(data)
}

// attachmentThumbnail is the small picture of an image attachment, sharing
// its size and corners with the icon slot it replaces.
func attachmentThumbnail(k tokens, picture ui.ImageSource) ui.Element {
	return ui.Image(func() ui.ImageSource { return picture }).Fit(ui.Cover).Style(
		s.Width(k.TapTarget), s.Height(k.TapTarget), s.Radius(k.ButtonRadius),
	)
}

// transcriptImageAttachment is a picture the user sent: a thumbnail with its
// name, the whole row opening the full preview. While the picture loads the
// row keeps the image glyph, so its height does not move.
func (a *app) transcriptImageAttachment(k tokens, item contracts.Attachment) {
	preview := a.attachmentPicture(item.AssetRef)
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Align(s.Center), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Gap(k.RowIconGap))
	row.Role(ui.RoleButton).Label(item.Name).Style(s.Pressed(s.Background(k.Hit)))
	row.OnClick(func() { a.openTranscriptAttachment(item) })
	row.Children(func() {
		if preview.picture != nil {
			attachmentThumbnail(k, preview.picture)
		} else {
			ui.Icon(icon("image")).Style(s.Width(k.RowIcon), s.Height(k.RowIcon), s.TextColor(k.Text)).AccessHidden(true)
		}
		ui.Text(item.Name).Style(s.FontSize(k.CardText), s.TextColor(k.Text), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		ui.Text("›").Style(s.FontSize(k.Title), s.TextColor(k.Faint), s.NoShrink(true)).AccessHidden(true)
	})
}

// attachmentThumbnailRef reports whether an attachment's MIME is a picture
// the phone can preview.
func attachmentIsImage(mime string) bool {
	return strings.HasPrefix(mime, "image/")
}
